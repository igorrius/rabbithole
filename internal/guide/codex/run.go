package codex

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/igorrius/rabbithole/internal/guide"
)

// ErrNotIsolated means that the CLI gives the model more than our tools.
var ErrNotIsolated = errors.New("Codex gives the model more than the tools of rabbithole, so it was stopped") //nolint:staticcheck // begins with a name

// notice is the part of the notices of the CLI that matters here.
type notice struct {
	ThreadID string `json:"threadId"`
	Name     string `json:"name"` // of an MCP server
	Delta    string `json:"delta"`
	Item     struct {
		Type  string `json:"type"`
		Text  string `json:"text"`
		Phase string `json:"phase"`
		// Delivery is set for a message on the side, which also calls itself final.
		Delivery string `json:"delivery"`
		Server   string `json:"server"`
		Tool     string `json:"tool"`
	} `json:"item"`
	TokenUsage struct {
		Total struct {
			Input  int `json:"inputTokens"` // cached ones included
			Output int `json:"outputTokens"`
		} `json:"total"`
	} `json:"tokenUsage"`
	Turn struct {
		Status string     `json:"status"`
		Error  *turnError `json:"error"`
	} `json:"turn"`
}

type turnError struct {
	Message string          `json:"message"`
	Info    json.RawMessage `json:"codexErrorInfo"` // a word, or an object with one key
	More    string          `json:"additionalDetails"`
}

// Run implements guide.Runner.
func (c *Codex) Run(ctx context.Context, a guide.Access, r guide.Request, on func(guide.Event)) (guide.Answer, error) {
	answer, err := c.run(ctx, a, r, on)
	if ctx.Err() != nil {
		return guide.Answer{Usage: answer.Usage}, ctx.Err()
	}
	if err != nil {
		return guide.Answer{Usage: answer.Usage}, fmt.Errorf("ask Codex: %w", err)
	}
	return answer, nil
}

func (c *Codex) run(ctx context.Context, a guide.Access, r guide.Request, on func(guide.Event)) (guide.Answer, error) {
	var answer guide.Answer
	s, err := c.start(ctx, a, r.Tools)
	if err != nil {
		return answer, err
	}
	defer s.close()
	// Whatever goes wrong, nobody waits for the rest of the answer.
	fail := func(err error) (guide.Answer, error) {
		s.kill()
		return answer, err
	}
	if kind, err := s.account(); err != nil {
		return fail(err)
	} else if kind == "" {
		return fail(guide.ErrSignedOut)
	}

	s.notice = func(m message) error { return c.check(m) }
	if err := c.checkSettings(s); err != nil {
		return fail(err)
	}
	thread := map[string]any{
		"cwd": s.box.dir, "ephemeral": true, "approvalPolicy": "never", "sandbox": "read-only",
		"environments": []any{}, // no computer to work on: neither a terminal nor files
	}
	if r.System != "" {
		thread["baseInstructions"] = r.System
	}
	if r.Model != "" {
		thread["model"] = r.Model
	}
	var started struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := s.call("thread/start", thread, &started); err != nil {
		return fail(err)
	}

	done := false
	var final *turnError
	var status string
	s.notice = func(m message) error {
		if err := c.check(m); err != nil {
			return err
		}
		var n notice
		if json.Unmarshal(m.Params, &n) != nil || n.ThreadID != started.Thread.ID {
			return nil
		}
		switch m.Method {
		case "item/agentMessage/delta":
			on(guide.Event{Kind: guide.EventText, Text: n.Delta})
			return nil
		case "item/started":
			if n.Item.Type == "mcpToolCall" {
				on(guide.Event{Kind: guide.EventTool, Tool: n.Item.Tool})
				return nil
			}
		case "item/completed":
			if n.Item.Type == "agentMessage" && n.Item.Phase != "commentary" && n.Item.Delivery == "" {
				answer.Text = n.Item.Text
			}
		case "thread/tokenUsage/updated": // after every answer of the model
			answer.Usage.InputTokens, answer.Usage.OutputTokens = n.TokenUsage.Total.Input, n.TokenUsage.Total.Output
			answer.Usage.Turns++
		case "turn/completed":
			done, final, status = true, n.Turn.Error, n.Turn.Status
		}
		on(guide.Event{Kind: guide.EventAlive})
		return nil
	}
	turn := map[string]any{"threadId": started.Thread.ID, "input": []any{map[string]any{"type": "text", "text": r.Prompt}}, "environments": []any{}}
	if r.Quick {
		turn["effort"] = "low"
	}
	if err := s.call("turn/start", turn, nil); err != nil {
		return fail(err)
	}
	for !done {
		m, err := s.read()
		if err != nil {
			return fail(err)
		}
		if err := s.notice(m); err != nil {
			return fail(err)
		}
	}
	switch {
	case final != nil:
		return answer, explain(*final)
	case status != "completed":
		return answer, fmt.Errorf("the answer was %s", cmp.Or(status, "not finished"))
	case strings.TrimSpace(answer.Text) == "":
		return answer, errors.New("the answer is empty")
	}
	return answer, nil
}

// checkSettings makes sure, before anything is asked, that no settings of this
// computer or of a company have added something: those lie outside of the home.
func (c *Codex) checkSettings(s *server) error {
	var r struct {
		Config struct {
			Servers map[string]json.RawMessage `json:"mcp_servers"`
			Hooks   map[string]json.RawMessage `json:"hooks"`
		} `json:"config"`
	}
	if err := s.call("config/read", map[string]any{"cwd": s.box.dir}, &r); err != nil {
		return err
	}
	for name := range r.Config.Servers {
		if name != serverName {
			if err := c.notOurs("the MCP server " + name); err != nil {
				return err
			}
		}
	}
	for event, hooks := range r.Config.Hooks {
		if h := string(hooks); h != "null" && h != "[]" && h != "{}" {
			if err := c.notOurs("a hook for " + event); err != nil {
				return err
			}
		}
	}
	return nil
}

// harmless are the items of an answer that use nothing outside of the model.
var harmless = map[string]bool{
	"userMessage": true, "agentMessage": true, "reasoning": true, "plan": true, "contextCompaction": true, "functionCallOutput": true, "sleep": true,
}

// check fails if a notice shows something the model must not have.
func (c *Codex) check(m message) error {
	var n notice
	_ = json.Unmarshal(m.Params, &n)
	switch {
	case m.Method == "mcpServer/startupStatus/updated" && n.Name != serverName:
		return c.notOurs("the MCP server " + n.Name)
	case strings.HasPrefix(m.Method, "hook/"):
		return c.notOurs("a hook")
	case m.Method != "item/started" && m.Method != "item/completed", harmless[n.Item.Type]:
		return nil
	case n.Item.Type == "mcpToolCall" && n.Item.Server == serverName:
		return nil
	case n.Item.Type == "mcpToolCall":
		return c.notOurs("a call of " + n.Item.Server + "/" + n.Item.Tool)
	}
	return c.notOurs("a call of " + n.Item.Type)
}

// notOurs is the error for something the model must not have.
func (c *Codex) notOurs(what string) error {
	if c.foreign != nil {
		c.foreign(what)
		return nil
	}
	return fmt.Errorf("%w: %s", ErrNotIsolated, what)
}

// explain turns a failed answer into an error a person can act on.
func explain(e turnError) error {
	text := cmp.Or(e.Message, "codex reported an error without a reason")
	if e.More != "" {
		text += ": " + e.More
	}
	var kind string
	var details struct {
		Status int `json:"httpStatusCode"`
	}
	if json.Unmarshal(e.Info, &kind) != nil {
		var object map[string]json.RawMessage
		_ = json.Unmarshal(e.Info, &object)
		for k, v := range object {
			kind = k
			_ = json.Unmarshal(v, &details)
		}
	}
	switch {
	case kind == "unauthorized", details.Status == 401:
		return fmt.Errorf("%w: %s", guide.ErrSignedOut, text)
	case kind == "modelNotFound", strings.Contains(text, "model is not supported"): // the second by a subscription
		return fmt.Errorf("%w: %s", guide.ErrUnknownModel, text)
	case strings.HasSuffix(kind, "LimitExceeded"), details.Status == 429:
		return fmt.Errorf("%w: %s", guide.ErrRateLimited, text)
	}
	return errors.New(text)
}
