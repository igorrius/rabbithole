package gemini

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/guidetest"
)

const key = "AQ.secret"

// google is the Gemini API as its documentation describes it.
type google struct {
	scenario guidetest.Scenario
	asked    int
	chats    []map[string]any
}

const models = `{"models":[
 {"name":"models/gemini-3.5-flash-lite","displayName":"Gemini 3.5 Flash-Lite","inputTokenLimit":1048576,"supportedGenerationMethods":["generateContent","countTokens"]},
 {"name":"models/gemini-4-hydrogen","displayName":"","inputTokenLimit":1000000,"supportedGenerationMethods":["generateContent"]},
 {"name":"models/gemini-3-flash-image","displayName":"Painter","supportedGenerationMethods":["generateContent"]},
 {"name":"models/gemini-embedding-2","displayName":"Embedding","supportedGenerationMethods":["embedContent"]},
 {"name":"models/gemma-4","displayName":"Gemma","supportedGenerationMethods":["generateContent"]}]}`

func (g *google) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.asked++
	fail := func(code int, body string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}
	const badKey = `{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT"}}`
	if strings.Contains(r.URL.RawQuery, key) {
		http.Error(w, "the key is in the address", http.StatusTeapot)
		return
	}
	switch r.URL.Path {
	case "/v1beta/models":
		if g.scenario == guidetest.SignedOut || r.Header.Get("x-goog-api-key") != key || r.Header.Get("Authorization") != "" {
			fail(400, badKey)
			return
		}
		_, _ = io.WriteString(w, models)
	case "/v1beta/openai/chat/completions":
		if g.scenario == guidetest.SignedOut || r.Header.Get("Authorization") != "Bearer "+key {
			fail(400, "["+badKey+"]")
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		g.chats = append(g.chats, body)
		switch g.scenario {
		case guidetest.Hangs:
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
		case guidetest.RateLimited:
			fail(429, `[{"error":{"code":429,"message":"You exceeded your current quota","status":"RESOURCE_EXHAUSTED"}}]`)
		case guidetest.UnknownModel:
			fail(404, `[{"error":{"code":404,"message":"models/some-model is not found","status":"NOT_FOUND"}}]`)
		default:
			w.Header().Set("Content-Type", "text/event-stream")
			end := `"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2}}` + "\n\ndata: [DONE]\n\n"
			if len(g.chats) == 1 {
				_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"1","extra_content":{"google":{"thought_signature":"sig+/="}},"function":{"name":"`+guidetest.Tool+`","arguments":"{}"}}]},`+end)
				return
			}
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"Привіт, "}}]}`+"\n\n"+`data: {"choices":[{"delta":{"content":"світе"},`+end)
		}
	default:
		fail(404, `{}`)
	}
}

func fake(t *testing.T, g *google) *Gemini {
	t.Helper()
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	return &Gemini{site: srv.URL}
}

func TestProvider(t *testing.T) {
	guidetest.Run(t, func(t *testing.T, s guidetest.Scenario) guidetest.Subject {
		return guidetest.Subject{Provider: fake(t, &google{scenario: s}), Access: guide.Access{Method: MethodKey, Secret: key}}
	})
}

func TestOnlyModelsThatAnswerAreOffered(t *testing.T) {
	list, err := fake(t, &google{}).Models(t.Context(), guide.Access{Secret: key})
	want := []guide.Model{{ID: "gemini-4-hydrogen", Name: "gemini-4-hydrogen", Context: 1_000_000}, {ID: "gemini-3.5-flash-lite", Name: "Gemini 3.5 Flash-Lite", Context: 1_048_576}}
	if err != nil || len(list) != 2 || list[0] != want[0] || list[1] != want[1] {
		t.Errorf("%+v, %v", list, err)
	}
}

// Nothing is sent to a provider that was not set up.
func TestNoKeyNoRequests(t *testing.T) {
	g := &google{}
	p := fake(t, g)
	_, err1 := p.Models(t.Context(), guide.Access{})
	_, err2 := p.Run(t.Context(), guide.Access{}, guide.Request{Model: "m"}, func(guide.Event) {})
	_, err3 := p.TryTools(t.Context(), guide.Access{}, "m")
	for _, err := range []error{err1, err2, err3} {
		if !errors.Is(err, guide.ErrSignedOut) {
			t.Error(err)
		}
	}
	if st := p.Status(t.Context(), guide.Access{}); st.Problem != guide.ProblemSignedOut || g.asked != 0 {
		t.Errorf("%+v, asked %d times", st, g.asked)
	}
}

func TestRequest(t *testing.T) {
	for quick, want := range map[bool]any{true: "low", false: nil} {
		g := &google{}
		_, _ = fake(t, g).Run(t.Context(), guide.Access{Secret: key}, guide.Request{Model: "m", Quick: quick}, func(guide.Event) {})
		if got := g.chats[0]["reasoning_effort"]; got != want {
			t.Errorf("quick %v: %v", quick, got)
		}
	}
}

func TestLogin(t *testing.T) {
	var out strings.Builder
	typed := " " + key + "\n"
	lio := guide.LoginIO{Out: &out, ReadSecret: func(string) (string, error) { return typed, nil }}
	p := fake(t, &google{})
	a := guide.Access{Method: MethodKey}
	if s, err := p.Login(t.Context(), a, lio); s != key || err != nil {
		t.Errorf("%q, %v", s, err)
	}
	if !strings.Contains(out.String(), "billing") || strings.Contains(out.String(), key) {
		t.Errorf("output %q", out.String())
	}
	typed = "wrong"
	if s, err := p.Login(t.Context(), a, lio); s != "" || err == nil || !strings.Contains(err.Error(), "does not work") {
		t.Errorf("%q, %v", s, err)
	}
	typed = ""
	if _, err := p.Login(t.Context(), a, lio); !errors.Is(err, guide.ErrCancelled) {
		t.Error(err)
	}
}
