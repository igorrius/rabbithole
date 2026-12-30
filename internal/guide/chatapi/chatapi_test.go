package chatapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/guidetest"
)

type reply struct {
	status int // 0: 200
	header map[string]string
	body   string
}

// stream is a reply of these chunks.
func stream(chunks ...string) reply {
	return reply{body: ": PROCESSING\n\ndata: " + strings.Join(chunks, "\n\ndata: ") + "\n\ndata: [DONE]\n\n"}
}

func say(text string) string {
	return fmt.Sprintf(`{"choices":[{"delta":{"content":%q},"finish_reason":null}]}`, text)
}

func call(index int, id, name, args string) string {
	return fmt.Sprintf(`{"choices":[{"delta":{"tool_calls":[{"index":%d,"id":%q,"function":{"name":%q,"arguments":%q}}]}}]}`, index, id, name, args)
}

func end(reason string) string {
	return fmt.Sprintf(`{"choices":[{"delta":{"content":""},"finish_reason":%q}],"usage":{"prompt_tokens":10,"completion_tokens":2,"cost":0.25}}`, reason)
}

type message struct {
	Role       string           `json:"role"`
	Content    *string          `json:"content"`
	ToolCallID string           `json:"tool_call_id"`
	ToolCalls  []map[string]any `json:"tool_calls"`
	Reasoning  []map[string]any `json:"reasoning_details"`
	Thoughts   string           `json:"reasoning_content"`
}

type sent struct {
	Model      string    `json:"model"`
	Stream     bool      `json:"stream"`
	Messages   []message `json:"messages"`
	ToolChoice string    `json:"tool_choice"`
	Extra      string    `json:"extra"`
	Tools      []struct {
		Function struct {
			Name        string         `json:"name"`
			Description string         `json:"description"`
			Parameters  map[string]any `json:"parameters"`
		} `json:"function"`
	} `json:"tools"`
}

// api answers with the replies, one after another, the last one again and again.
func api(t *testing.T, replies ...reply) (*Client, *[]sent) {
	t.Helper()
	var got []sent
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer key-secret" {
			t.Errorf("asked %s with %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		var s sent
		if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
			t.Error(err)
		}
		a := replies[min(len(got), len(replies)-1)]
		got = append(got, s)
		w.Header().Set("Content-Type", "text/event-stream")
		for k, v := range a.header {
			w.Header().Set(k, v)
		}
		if a.status != 0 {
			w.WriteHeader(a.status)
		}
		_, _ = io.WriteString(w, a.body)
	}))
	t.Cleanup(srv.Close)
	return &Client{URL: srv.URL + "/v1", Key: "key-secret", backoff: time.Millisecond}, &got
}

func tools(t *testing.T) (*guide.ToolServer, *[]string) {
	var calls []string
	return guidetest.Tools(t, func(tool, args string) string {
		calls = append(calls, tool+args)
		return "result " + fmt.Sprint(len(calls))
	}), &calls
}

func ignore(guide.Event) {}

func TestToolLoop(t *testing.T) {
	c, got := api(t,
		stream(say("Let me look. "), call(0, "a", "symbol", ""), call(0, "", "", `{"symbol":`), call(0, "", "", `"X"}`), call(1, "b", "symbol", `{"symbol":"Y"}`), end("tool_calls")),
		stream(say("It is "), say("X."), end("stop")))
	c.Body = func(r guide.Request) map[string]any { return map[string]any{"extra": r.Model + "!"} }
	srv, calls := tools(t)
	var events []string
	a, err := c.Run(t.Context(), guide.Request{System: "sys", Prompt: "what?", Model: "m", Tools: srv}, func(e guide.Event) {
		if e.Kind != guide.EventAlive {
			events = append(events, string(e.Kind)+":"+e.Text+e.Tool)
		}
	})
	if err != nil || a.Text != "It is X." {
		t.Fatalf("%+v, %v", a, err)
	}
	if want := (guide.Usage{InputTokens: 20, OutputTokens: 4, Turns: 2, Cost: 0.5}); a.Usage != want {
		t.Errorf("usage %+v", a.Usage)
	}
	if s := strings.Join(events, "|"); s != "text:Let me look. |tool:symbol|tool:symbol|text:It is |text:X." {
		t.Errorf("events %s", s)
	}
	if s := strings.Join(*calls, "|"); s != `symbol{"symbol":"X"}|symbol{"symbol":"Y"}` {
		t.Errorf("calls %s", s)
	}
	first, second := (*got)[0], (*got)[1]
	if !first.Stream || first.Model != "m" || first.Extra != "m!" || len(first.Messages) != 2 || first.Messages[0].Role != "system" || *first.Messages[1].Content != "what?" {
		t.Errorf("first request %+v", first)
	}
	for _, r := range *got {
		if len(r.Tools) != 1 || r.Tools[0].Function.Name != "symbol" || r.Tools[0].Function.Description == "" || r.Tools[0].Function.Parameters["type"] != "object" {
			t.Errorf("tools %+v", r.Tools)
		}
	}
	m := second.Messages[2:]
	if _, sentBack := m[0].ToolCalls[1]["index"]; sentBack {
		t.Error("the index of a piece is sent back")
	}
	if len(m) != 3 || m[0].Role != "assistant" || len(m[0].ToolCalls) != 2 || m[1].Role != "tool" || m[1].ToolCallID != "a" || *m[1].Content != "result 1" || m[2].ToolCallID != "b" {
		t.Errorf("second request %+v", m)
	}
}

func TestOnlyOfferedToolsRun(t *testing.T) {
	c, got := api(t, stream(call(0, "a", "not_offered", `{}`), call(1, "b", "symbol", `{"broken`), end("tool_calls")), stream(say("ok"), end("stop")))
	srv, calls := tools(t)
	if _, err := c.Run(t.Context(), guide.Request{Model: "m", Tools: srv}, ignore); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 0 {
		t.Errorf("ran %v", *calls)
	}
	m := (*got)[1].Messages
	for _, r := range m[len(m)-2:] {
		if r.Role != "tool" || !strings.HasPrefix(*r.Content, "Error: ") {
			t.Errorf("the model is told %+v", *r.Content)
		}
	}
	if args := m[len(m)-3].ToolCalls[1]["function"].(map[string]any)["arguments"]; args != "{}" {
		t.Errorf("broken arguments are sent back: %v", args)
	}
}

func TestStepsAreLimited(t *testing.T) {
	again := stream(call(0, "a", "symbol", `{}`), end("tool_calls"))
	c, got := api(t, again, again, stream(say("all I know"), end("stop")))
	c.MaxSteps = 3
	srv, calls := tools(t)
	a, err := c.Run(t.Context(), guide.Request{Model: "m", Tools: srv}, ignore)
	if err != nil || a.Text != "all I know" || len(*calls) != 2 {
		t.Fatalf("%+v, %v after %d calls", a, err, len(*calls))
	}
	if l := (*got)[2]; l.ToolChoice != "none" || l.Messages[len(l.Messages)-1].Role != "user" {
		t.Errorf("the model is not told to finish: %+v", l)
	}

	c, got = api(t, again)
	c.MaxSteps = 3
	if a, err := c.Run(t.Context(), guide.Request{Model: "m", Tools: srv}, ignore); err == nil || len(*got) != 3 || a.Usage.Cost != 0.75 {
		t.Errorf("%+v, %v after %d steps", a, err, len(*got))
	}
}

// Some models refuse to go on when their reasoning does not come back as it was.
func TestReasoningIsSentBack(t *testing.T) {
	think := func(d string) string { return `{"choices":[{"delta":{"reasoning_details":[` + d + `]}}]}` }
	c, got := api(t, stream(
		think(`{"type":"reasoning.text","index":0,"text":"a","format":"f","signature":null}`), think(`{"type":"reasoning.text","index":0,"text":"b"}`), think(`{"type":"reasoning.text","index":0,"signature":"sig"}`),
		think(`{"type":"reasoning.encrypted","index":1,"id":"r1","data":"xyz"}`),
		call(0, "a", "symbol", `{}`), end("tool_calls")), stream(say("ok"), end("stop")))
	srv, _ := tools(t)
	if _, err := c.Run(t.Context(), guide.Request{Model: "m", Tools: srv}, ignore); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal((*got)[1].Messages[1].Reasoning)
	if want := `[{"format":"f","index":0,"signature":"sig","text":"ab","type":"reasoning.text"},{"data":"xyz","id":"r1","index":1,"type":"reasoning.encrypted"}]`; string(b) != want {
		t.Errorf("reasoning %s", b)
	}
}

func TestProblems(t *testing.T) {
	fail := func(status int, message string) reply {
		return reply{status: status, body: fmt.Sprintf(`{"error":{"code":%d,"message":%q}}`, status, message)}
	}
	for name, tt := range map[string]struct {
		reply reply
		is    error
		says  string
	}{
		"key":            {fail(401, "User not found."), guide.ErrSignedOut, "User not found"},
		"credits":        {fail(402, "Insufficient credits"), guide.ErrRateLimited, "Insufficient credits"},
		"budget":         {reply{status: 403, body: `{"error":{"code":403,"message":"Budget spent","metadata":{"limit_source":"key"}}}`}, guide.ErrRateLimited, "Budget spent"},
		"moderation":     {fail(403, "Flagged"), nil, "Flagged"},
		"no model":       {fail(404, "No endpoints found"), guide.ErrUnknownModel, "No endpoints"},
		"not a model":    {fail(400, "x/y is not a valid model ID"), guide.ErrUnknownModel, "x/y"},
		"bad request":    {fail(400, "Too long"), nil, "Too long"},
		"no route":       {fail(503, "no available model provider that meets your routing requirements"), guide.ErrUnknownModel, "routing"},
		"not JSON":       {reply{status: 500, body: "<html>oops"}, nil, "500"},
		"key in message": {fail(400, "bad key-secret"), nil, "bad …"},
		"late":           {stream(say("half"), `{"error":{"code":429,"message":"Slow down"},"choices":[{"delta":{"content":""},"finish_reason":"error"}]}`), guide.ErrRateLimited, "Slow down"},
		"200 with error": {reply{header: map[string]string{"Content-Type": "application/json"}, body: `{"error":{"code":401,"message":"No"}}`}, guide.ErrSignedOut, "No"},
		"plain error":    {reply{status: 500, body: `{"error":"No models loaded"}`}, nil, "No models loaded"},
		"detail":         {reply{status: 403, body: `{"detail":"Not in your plan"}`}, nil, "Not in your plan"},
		"no tools":       {fail(400, "library/gemma does not support tools"), guide.ErrNoTools, "gemma"},
		"no tools here":  {fail(404, "No endpoints found that support tool use"), guide.ErrNoTools, "No endpoints"},
		"cut":            {reply{body: "data: " + say("half") + "\n\n"}, nil, "connection"},
		"too long":       {stream(say("half"), end("length")), nil, "limit"},
		"filtered":       {stream(say("half"), end("content_filter")), nil, "filter"},
		"filtered, more": {stream(say("half"), end("function_call_filter: MALFORMED_FUNCTION_CALL")), nil, "filter"},
		"failed late":    {stream(say("half"), end("error")), nil, "not complete"},
		"empty":          {stream(end("stop")), nil, "empty"},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := api(t, tt.reply)
			_, err := c.Run(t.Context(), guide.Request{Model: "m"}, ignore)
			if err == nil || !strings.Contains(err.Error(), tt.says) || strings.Contains(err.Error(), "key-secret") {
				t.Fatalf("err = %v", err)
			}
			for _, e := range []error{guide.ErrSignedOut, guide.ErrRateLimited, guide.ErrUnknownModel, guide.ErrNoTools} {
				if errors.Is(err, e) != (e == tt.is) {
					t.Errorf("%v: is %v", err, e)
				}
			}
		})
	}
}

func TestPassingFailuresAreTriedAgain(t *testing.T) {
	ok := stream(say("ok"), end("stop"))
	for name, tt := range map[string]struct {
		first reply
		tries int
	}{
		"down":             {reply{status: 502, body: `{}`}, 2},
		"busy for a while": {reply{status: 429, header: map[string]string{"Retry-After": "0"}, body: `{}`}, 2},
		"busy for long":    {reply{status: 429, header: map[string]string{"Retry-After": "3600"}, body: `{}`}, 1},
		"limit":            {reply{status: 429, body: `{}`}, 1},
		"bad request":      {reply{status: 400, body: `{}`}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			c, got := api(t, tt.first, ok)
			_, err := c.Run(t.Context(), guide.Request{Model: "m"}, ignore)
			if len(*got) != tt.tries || (err == nil) != (tt.tries == 2) {
				t.Errorf("%d tries, %v", len(*got), err)
			}
		})
	}
	c, got := api(t, reply{status: 502, body: `{}`})
	if _, err := c.Run(t.Context(), guide.Request{Model: "m"}, ignore); err == nil || len(*got) != 3 {
		t.Errorf("%d tries, %v", len(*got), err)
	}
}

// The key belongs to one address only.
func TestRedirectsAreNotFollowed(t *testing.T) {
	asked := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer other.Close()
	c, _ := api(t, reply{status: 307, header: map[string]string{"Location": other.URL}})
	if _, err := c.Run(t.Context(), guide.Request{Model: "m"}, ignore); err == nil || asked {
		t.Errorf("followed: %v, %v", asked, err)
	}
}

// Some servers give every call the index 0 and tell them apart by ID only.
func TestCallsWithTheSameIndex(t *testing.T) {
	c, _ := api(t, stream(call(0, "a", "symbol", `{"symbol":"X"}`), call(0, "b", "symbol", `{"symbol":`), call(0, "b", "", `"Y"}`), end("tool_calls")), stream(say("ok"), end("stop")))
	srv, calls := tools(t)
	if _, err := c.Run(t.Context(), guide.Request{Model: "m", Tools: srv}, ignore); err != nil {
		t.Fatal(err)
	}
	if s := strings.Join(*calls, "|"); s != `symbol{"symbol":"X"}|symbol{"symbol":"Y"}` {
		t.Errorf("calls %s", s)
	}
}

// Models such as DeepSeek refuse to go on without their thoughts.
func TestThoughtsAreSentBack(t *testing.T) {
	think := func(s string) string { return fmt.Sprintf(`{"choices":[{"delta":{"reasoning_content":%q}}]}`, s) }
	c, got := api(t, stream(think("let "), think("me see"), call(0, "a", "symbol", `{}`), end("tool_calls")), stream(say("ok"), end("stop")))
	srv, _ := tools(t)
	if a, err := c.Run(t.Context(), guide.Request{Model: "m", Tools: srv}, ignore); err != nil || a.Text != "ok" {
		t.Fatalf("%+v, %v", a, err)
	}
	if s := (*got)[1].Messages[1].Thoughts; s != "let me see" {
		t.Errorf("thoughts %q", s)
	}
}

func TestTryTools(t *testing.T) {
	c, got := api(t, stream(call(0, "a", "answer", `{"word":"OK"}`), end("tool_calls")))
	if a, err := c.TryTools(t.Context(), "m"); err != nil || a.Usage.InputTokens != 10 {
		t.Errorf("%+v, %v", a, err)
	}
	if r := (*got)[0]; len(*got) != 1 || r.Model != "m" || len(r.Tools) != 1 {
		t.Errorf("asked %+v", *got)
	}
	for name, r := range map[string]reply{
		"only talks": stream(say("OK"), end("stop")),
		"refuses":    {status: 400, body: `{"error":{"message":"m does not support tools"}}`},
	} {
		c, _ := api(t, r)
		if _, err := c.TryTools(t.Context(), "m"); !errors.Is(err, guide.ErrNoTools) {
			t.Errorf("%s: %v", name, err)
		}
	}
	c, _ = api(t, reply{status: 404, body: `{"error":{"message":"model m not found"}}`})
	if _, err := c.TryTools(t.Context(), "m"); !errors.Is(err, guide.ErrUnknownModel) {
		t.Errorf("unknown: %v", err)
	}
}

// Gemini refuses to go on without the signature it has put on a call.
func TestWhatComesWithACallIsSentBack(t *testing.T) {
	signed := `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","extra_content":{"google":{"thought_signature":"s+/="}},"function":{"name":"symbol","arguments":"{}"}}]}}]}`
	c, got := api(t, stream(signed, call(1, "b", "symbol", `{}`), end("stop")), stream(say("ok"), end("stop")))
	srv, calls := tools(t)
	if a, err := c.Run(t.Context(), guide.Request{Model: "m", Tools: srv}, ignore); err != nil || a.Text != "ok" || len(*calls) != 2 {
		t.Fatalf("%+v, %v, %v", a, err, *calls)
	}
	sent := (*got)[1].Messages[1].ToolCalls
	if b, _ := json.Marshal(sent[0]["extra_content"]); string(b) != `{"google":{"thought_signature":"s+/="}}` {
		t.Errorf("extra content %s", b)
	}
	if _, has := sent[1]["extra_content"]; has {
		t.Error("the other call has got some too")
	}
}

func TestErrorsInAList(t *testing.T) {
	c, _ := api(t, reply{status: 400, header: map[string]string{"Content-Type": "application/json"}, body: `[{"error":{"code":400,"message":"API key not valid. Please pass a valid API key."}}]`})
	if _, err := c.Run(t.Context(), guide.Request{Model: "m"}, ignore); !errors.Is(err, guide.ErrSignedOut) || !strings.Contains(err.Error(), "not valid") {
		t.Error(err)
	}
}
