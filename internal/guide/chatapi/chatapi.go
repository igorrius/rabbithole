// Package chatapi talks to models over HTTP APIs that look like the chat
// completions of OpenAI. The model gets the tools of rabbithole and nothing else.
package chatapi

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
)

const (
	defaultSteps = 40 // of one question; every step is paid for
	retries      = 2
	longestWait  = 20 * time.Second // before trying again
	maxMessage   = 500              // characters of an error
)

// finish is what a model hears when it has looked things up for too long. An
// answer from what it knows is better than having paid for nothing.
const finish = "You cannot look up anything more. Answer now with what you know, and say what you could not check."

// Client asks one API with one key.
type Client struct {
	URL     string // without a slash at the end, see guide.ParseURL
	Key     string // never log it
	Headers map[string]string
	// Body returns more fields for a request, which differ between APIs.
	Body     func(guide.Request) map[string]any
	MaxSteps int // 0: defaultSteps

	backoff time.Duration // before the first retry; 0: a second
}

type chatMessage struct {
	Role       string           `json:"role"`
	Content    any              `json:"content"`
	ToolCalls  []toolCall       `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
	Reasoning  []map[string]any `json:"reasoning_details,omitempty"`
	Thoughts   string           `json:"reasoning_content,omitempty"`
}

type toolCall struct {
	Index    int    `json:"index,omitempty"` // only in pieces of a stream
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
	// Extra goes back as it came: Gemini signs its calls there.
	Extra json.RawMessage `json:"extra_content,omitempty"`
}

// Run implements guide.Runner.
func (c *Client) Run(ctx context.Context, r guide.Request, on func(guide.Event)) (guide.Answer, error) {
	a, err := c.run(ctx, r, on)
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return guide.Answer{Usage: a.Usage}, err
	}
	return a, nil
}

func (c *Client) run(ctx context.Context, r guide.Request, on func(guide.Event)) (a guide.Answer, err error) {
	body := map[string]any{}
	if c.Body != nil {
		maps.Copy(body, c.Body(r))
	}
	body["model"], body["stream"] = r.Model, true
	var box *toolbox
	if r.Tools != nil {
		if box, err = openToolbox(ctx, *r.Tools); err != nil {
			return a, fmt.Errorf("open the code tools: %w", err)
		}
		defer box.close()
		body["tools"] = box.specs
	}
	messages := []chatMessage{}
	if r.System != "" {
		messages = append(messages, chatMessage{Role: "system", Content: r.System})
	}
	messages = append(messages, chatMessage{Role: "user", Content: r.Prompt})

	steps := cmp.Or(c.MaxSteps, defaultSteps)
	for step := 1; step <= steps; step++ {
		if step == steps && step > 1 {
			messages = append(messages, chatMessage{Role: "user", Content: finish})
			body["tool_choice"] = "none"
		}
		body["messages"] = messages
		t, err := c.turn(ctx, body, on)
		a.Usage.Turns++
		a.Usage.InputTokens += t.usage.Input
		a.Usage.OutputTokens += t.usage.Output
		a.Usage.Cost += t.usage.Cost
		if err != nil {
			return a, err
		}
		if len(t.calls) == 0 {
			a.Text = t.text.String()
			return a, t.problem()
		}
		if box == nil || step == steps {
			break
		}
		results := []chatMessage{}
		for i := range t.calls {
			call := &t.calls[i]
			on(guide.Event{Kind: guide.EventTool, Tool: call.Function.Name})
			text, err := box.run(ctx, call)
			if err != nil {
				return a, fmt.Errorf("use the code tools: %w", err)
			}
			call.Index = 0 // strict servers do not take it back
			results = append(results, chatMessage{Role: "tool", ToolCallID: call.ID, Content: text})
		}
		m := chatMessage{Role: "assistant", ToolCalls: t.calls, Reasoning: t.reasoning, Thoughts: t.thoughts.String()}
		if t.text.Len() > 0 {
			m.Content = t.text.String()
		}
		messages = append(append(messages, m), results...)
	}
	return a, errors.New("the model went on looking things up and gave no answer")
}

// TryTools is guide.ToolTrier: the tool it offers does nothing.
func (c *Client) TryTools(ctx context.Context, model string) (guide.Answer, error) {
	body := map[string]any{}
	if c.Body != nil {
		maps.Copy(body, c.Body(guide.Request{Model: model, Quick: true}))
	}
	body["model"], body["stream"] = model, true
	body["tools"] = []toolSpec{{"function", functionSpec{"answer", "Gives the answer to the user.", map[string]any{
		"type": "object", "properties": map[string]any{"word": map[string]any{"type": "string"}}, "required": []string{"word"},
	}}}}
	body["messages"] = []chatMessage{{Role: "user", Content: `Call the tool "answer" with the word OK. Do not write anything else.`}}
	t, err := c.turn(ctx, body, func(guide.Event) {})
	a := guide.Answer{Usage: guide.Usage{InputTokens: t.usage.Input, OutputTokens: t.usage.Output, Turns: 1, Cost: t.usage.Cost}}
	switch {
	case ctx.Err() != nil:
		return a, ctx.Err()
	case err != nil:
		return a, err
	case len(t.calls) == 0:
		return a, fmt.Errorf("%w: asked to use one, it only wrote text", guide.ErrNoTools)
	}
	return a, nil
}

// turn is one reply of the model.
type turn struct {
	text      strings.Builder
	calls     []toolCall
	reasoning []map[string]any
	thoughts  strings.Builder // the same as plain text, from other servers
	reason    string          // why it ended
	usage     usage
}

type usage struct {
	Input  int     `json:"prompt_tokens"`
	Output int     `json:"completion_tokens"`
	Cost   float64 `json:"cost"`
}

func (t *turn) problem() error {
	switch {
	case t.reason == "length":
		return errors.New("the answer is not complete: the model reached its limit of output")
	case t.reason == "error":
		return errors.New("the answer is not complete: the provider reported an error")
	case strings.Contains(t.reason, "_filter"): // Gemini has several, with a reason behind them
		return errors.New("the answer was stopped by a content filter of the provider")
	case strings.TrimSpace(t.text.String()) == "":
		return errors.New("the answer is empty")
	}
	return nil
}

func (c *Client) turn(ctx context.Context, body map[string]any, on func(guide.Event)) (*turn, error) {
	t := &turn{}
	res, err := c.post(ctx, body)
	if err != nil {
		return t, err
	}
	defer res.Body.Close()
	return t, t.read(res.Body, on, c.explain)
}

// post sends a request, again if the failure is likely to pass.
func (c *Client) post(ctx context.Context, body any) (*http.Response, error) {
	for try := 0; ; try++ {
		res, err := c.send(ctx, http.MethodPost, "/chat/completions", body)
		if err != nil {
			return nil, err
		}
		if res.StatusCode == http.StatusOK && !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
			return res, nil
		}
		wait, again := c.wait(res, try)
		err = c.failure(res)
		res.Body.Close()
		if !again {
			return nil, err
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (c *Client) wait(res *http.Response, try int) (time.Duration, bool) {
	if try >= retries {
		return 0, false
	}
	if s, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && s >= 0 {
		d := time.Duration(s) * time.Second
		return d, d <= longestWait
	}
	down := res.StatusCode == http.StatusBadGateway || res.StatusCode == http.StatusServiceUnavailable || res.StatusCode == http.StatusGatewayTimeout
	return cmp.Or(c.backoff, time.Second) << (2 * try), down
}

// Call sends in as JSON, or nothing if it is nil, and reads the reply into out.
func (c *Client) Call(ctx context.Context, method, path string, in, out any) error {
	res, err := c.send(ctx, method, path, in)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return c.failure(res)
	}
	if err := json.NewDecoder(res.Body).Decode(out); err != nil {
		return fmt.Errorf("read the reply: %w", err)
	}
	return nil
}

// client does not follow redirects: the key and the code belong to one address.
var client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (c *Client) send(ctx context.Context, method, path string, in any) (*http.Response, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, body)
	if err != nil {
		return nil, err
	}
	for k, v := range c.Headers {
		req.Header.Set(k, v)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	return client.Do(req)
}

type apiError struct {
	Message  string `json:"message"`
	Code     any    `json:"code"` // a number, or a word
	Metadata struct {
		LimitSource string `json:"limit_source"`
	} `json:"metadata"`
}

// UnmarshalJSON accepts a bare text too, which some servers send.
func (e *apiError) UnmarshalJSON(b []byte) error {
	if json.Unmarshal(b, &e.Message) == nil {
		return nil
	}
	type plain apiError
	return json.Unmarshal(b, (*plain)(e))
}

func (c *Client) failure(res *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	var body struct {
		Error  apiError `json:"error"`
		Detail any      `json:"detail"` // where others have an error
	}
	b = bytes.TrimSpace(b)
	if bytes.HasPrefix(b, []byte("[")) && bytes.HasSuffix(b, []byte("]")) { // Gemini puts an error into a list
		b = b[1 : len(b)-1]
	}
	_ = json.Unmarshal(b, &body) // a proxy may have answered with a page
	e, status := body.Error, res.StatusCode
	if status == http.StatusOK {
		return c.explain(e)
	}
	e.Code = float64(status)
	if detail, ok := body.Detail.(string); ok {
		e.Message = cmp.Or(e.Message, detail)
	}
	if e.Message == "" {
		e.Message = "the server answered " + res.Status
	}
	return c.explain(e)
}

// explain turns a failure into an error a person can act on.
func (c *Client) explain(e apiError) error {
	text := cmp.Or(e.Message, "the server reported an error without a reason")
	if c.Key != "" {
		text = strings.ReplaceAll(text, c.Key, "…")
	}
	for _, v := range c.Headers { // one may be a key
		text = strings.ReplaceAll(text, v, "…")
	}
	if r := []rune(text); len(r) > maxMessage {
		text = string(r[:maxMessage]) + "…"
	}
	status, _ := e.Code.(float64)
	has := func(part string) bool { return strings.Contains(strings.ToLower(text), part) }
	switch {
	case status == 401 || (status == 400 && has("api key")): // the latter is Gemini
		return fmt.Errorf("%w: %s", guide.ErrSignedOut, text)
	case status == 402 || status == 429 || (status == 403 && e.Metadata.LimitSource != ""):
		return fmt.Errorf("%w: %s", guide.ErrRateLimited, text)
	case (status == 400 || status == 404 || status == 422) && (has("support tool") || has("tools is not supported") || has("tool choice requires")):
		return fmt.Errorf("%w: %s", guide.ErrNoTools, text)
	case status == 404 || (status == 400 && (has("valid model") || has("invalid model"))) || (status == 503 && has("routing requirements")):
		return fmt.Errorf("%w: %s", guide.ErrUnknownModel, text)
	}
	return errors.New(text)
}
