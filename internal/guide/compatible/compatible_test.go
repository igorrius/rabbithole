package compatible

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/guidetest"
)

const key = "sk-secret"

// server is an API at /v1.
type server struct {
	scenario guidetest.Scenario
	open     bool   // asks for no key
	models   string // reply to /models; empty: there is no such page
	chats    []map[string]any
	auth     string // of the last request
}

const twoModels = `{"object":"list","data":[{"id":"qwen3:8b","object":"model"},{"id":"nomic-embed-text:latest"},{"id":"~bad name"},{"id":"llama","max_model_len":131072}]}`

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.auth = r.Header.Get("Authorization")
	fail := func(code int, text string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, `{"error":{"message":"`+text+`","type":"x","code":null}}`)
	}
	if s.scenario == guidetest.SignedOut || (!s.open && s.auth != "Bearer "+key) {
		fail(401, "Incorrect API key provided: "+strings.TrimPrefix(s.auth, "Bearer "))
		return
	}
	switch {
	case r.URL.Path == "/v1/models" && s.models != "":
		_, _ = io.WriteString(w, s.models)
	case r.URL.Path == "/v1/chat/completions":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.chats = append(s.chats, body)
		switch s.scenario {
		case guidetest.Hangs:
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
		case guidetest.RateLimited:
			fail(429, "You exceeded your current quota")
		case guidetest.UnknownModel:
			fail(404, `model \"some-model\" not found`)
		default:
			w.Header().Set("Content-Type", "text/event-stream")
			end := `"finish_reason":"stop"}]}` + "\n\n"
			if o, _ := body["stream_options"].(map[string]any); o["include_usage"] == true {
				end += `data: {"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":2}}` + "\n\n"
			}
			end += "data: [DONE]\n\n"
			if len(s.chats) == 1 {
				_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"1","function":{"name":"`+guidetest.Tool+`","arguments":"{}"}}]},`+end)
				return
			}
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"Привіт, "}}]}`+"\n\n"+`data: {"choices":[{"delta":{"content":"світе"},`+end)
		}
	default:
		fail(404, "404 page not found")
	}
}

func start(t *testing.T, s *server) string {
	t.Helper()
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

func TestProvider(t *testing.T) {
	guidetest.Run(t, func(t *testing.T, s guidetest.Scenario) guidetest.Subject {
		url := start(t, &server{scenario: s, models: twoModels})
		return guidetest.Subject{Provider: New().Connection("api-work", "Work"), Access: guide.Access{Method: MethodKey, URL: url, Secret: key}}
	})
}

func TestConnection(t *testing.T) {
	p := New().Connection("api-work", "Work")
	if p.ID() != "api-work" || p.Name() != "Work" {
		t.Errorf("%q, %q", p.ID(), p.Name())
	}
	if _, again := p.(guide.Connections); again {
		t.Error("a connection offers to make connections")
	}
	// Nobody is asked before there is an address.
	for _, p := range []guide.Provider{New(), p} {
		if st := p.Status(t.Context(), guide.Access{}); st.Problem != guide.ProblemNotSetUp {
			t.Errorf("%+v", st)
		}
		if _, err := p.Models(t.Context(), guide.Access{}); err == nil {
			t.Error("there are models without an address")
		}
		if _, err := p.Run(t.Context(), guide.Access{}, guide.Request{}, func(guide.Event) {}); err == nil {
			t.Error("there is an answer without an address")
		}
	}
}

func TestSuggestName(t *testing.T) {
	for url, want := range map[string]string{
		"http://localhost:11434/v1": "Ollama", "http://127.0.0.1:1234/v1": "LM Studio", "http://localhost:8000/v1": "localhost:8000",
		"https://api.openai.com/v1": "OpenAI", "https://ai.example.com/v1": "ai.example.com", "https://ai.example.com:11434": "ai.example.com:11434",
	} {
		if got := New().SuggestName(url); got != want {
			t.Errorf("%s: %q", url, got)
		}
	}
}

func TestModels(t *testing.T) {
	p := New().Connection("api-x", "X")
	list, err := p.Models(t.Context(), guide.Access{Method: MethodNone, URL: start(t, &server{open: true, models: twoModels})})
	if err != nil || len(list) != 2 || list[0] != (guide.Model{ID: "llama", Name: "llama", Context: 131072}) || list[1].ID != "qwen3:8b" {
		t.Errorf("%+v, %v", list, err)
	}
	for models, want := range map[string]string{
		"":                                    "no list of models",
		`{"error":"Unexpected endpoint"}`:     "no list of models",
		`{"object":"list","data":null}`:       "no models yet", // Ollama
		`{"object":"list","data":[]}`:         "no models yet",
		"<html>Sign in to the network</html>": "not an API",
	} {
		a := guide.Access{Method: MethodNone, URL: start(t, &server{open: true, models: models})}
		if _, err := p.Models(t.Context(), a); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", models, err)
		}
	}
}

func TestStatus(t *testing.T) {
	p := New().Connection("api-x", "X")
	status := func(a guide.Access) guide.Status { return p.Status(t.Context(), a) }
	const fix = "rabbithole init --provider api-x"
	withKey := start(t, &server{models: twoModels})
	if st := status(guide.Access{Method: MethodKey, URL: withKey}); st.Problem != guide.ProblemSignedOut || st.Fix != fix {
		t.Errorf("no saved key: %+v", st)
	}
	if st := status(guide.Access{Method: MethodNone, URL: withKey}); st.Problem != guide.ProblemSignedOut || st.Fix != fix || !strings.Contains(st.Detail, "key") {
		t.Errorf("a key is needed: %+v", st)
	}
	if st := status(guide.Access{Method: MethodNone, URL: start(t, &server{open: true})}); !st.Ready() {
		t.Errorf("without a list of models: %+v", st)
	}
	down := httptest.NewServer(nil)
	down.Close()
	if st := status(guide.Access{Method: MethodNone, URL: down.URL}); st.Problem != guide.ProblemUnknown || !strings.Contains(st.Detail, "running") || !strings.Contains(st.Detail, down.URL) {
		t.Errorf("down: %+v", st)
	}
}

func TestLogin(t *testing.T) {
	p := New().Connection("api-x", "X")
	typed := key
	var out strings.Builder
	login := func(method, url string) (string, error) {
		out.Reset()
		return p.Login(t.Context(), guide.Access{Method: method, URL: url}, guide.LoginIO{Out: &out, ReadSecret: func(string) (string, error) { return typed, nil }})
	}
	closed, open := start(t, &server{models: twoModels}), start(t, &server{open: true, models: twoModels})
	if s, err := login(MethodKey, closed); err != nil || s != key {
		t.Errorf("%q, %v", s, err)
	}
	if s, err := login(MethodNone, open); err != nil || s != "" {
		t.Errorf("%q, %v", s, err)
	}
	if _, err := login(MethodNone, closed); err == nil || !strings.Contains(err.Error(), "asks for a key") {
		t.Errorf("a key is needed: %v", err)
	}
	// The key cannot be checked, which is no reason to refuse it.
	if s, err := login(MethodKey, start(t, &server{})); err != nil || s != key || !strings.Contains(out.String(), "no list of models") {
		t.Errorf("%q, %v, %s", s, err, out.String())
	}
	if _, err := login(MethodNone, start(t, &server{open: true, models: "<html>"})); err == nil || !strings.Contains(err.Error(), "not an API") {
		t.Errorf("a page: %v", err)
	}
	for _, url := range []string{open, closed} {
		if _, err := login(MethodKey, strings.TrimSuffix(url, "/v1")); err == nil || !strings.Contains(err.Error(), url) {
			t.Errorf("without /v1: %v", err)
		}
	}
	typed = "sk-wrong"
	if _, err := login(MethodKey, closed); err == nil || strings.Contains(err.Error(), typed) {
		t.Errorf("wrong key: %v", err)
	}
	typed = " "
	if _, err := login(MethodKey, closed); !errors.Is(err, guide.ErrCancelled) {
		t.Errorf("no key: %v", err)
	}
}

func TestNoKeyIsSentWithoutOne(t *testing.T) {
	s := &server{open: true, models: twoModels}
	a := guide.Access{Method: MethodNone, URL: start(t, s), Secret: "left over"}
	if _, err := New().Connection("api-x", "X").Models(t.Context(), a); err != nil || s.auth != "" {
		t.Errorf("sent %q, %v", s.auth, err)
	}
}

func TestTryTools(t *testing.T) {
	p := New().Connection("api-x", "X").(guide.ToolTrier)
	s := &server{open: true}
	a := guide.Access{Method: MethodNone, URL: start(t, s)}
	if _, err := p.TryTools(t.Context(), a, "m"); err != nil {
		t.Error(err)
	}
	if _, err := p.TryTools(t.Context(), a, "m"); !errors.Is(err, guide.ErrNoTools) { // now it only talks
		t.Errorf("%v", err)
	}
}

// A model on this computer may read a long question for minutes without a word.
func TestSlowServerOnThisComputerIsAlive(t *testing.T) {
	defer func(d time.Duration) { aliveEvery = d }(aliveEvery)
	aliveEvery = time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(50 * time.Millisecond)
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	var alive, after atomic.Int32
	done := atomic.Bool{}
	_, err := New().Connection("api-x", "X").Run(t.Context(), guide.Access{Method: MethodNone, URL: srv.URL}, guide.Request{Model: "m"}, func(e guide.Event) {
		if done.Load() {
			after.Add(1)
		}
		if e.Kind == guide.EventAlive {
			alive.Add(1)
		}
	})
	done.Store(true)
	time.Sleep(10 * time.Millisecond)
	if err != nil || alive.Load() < 2 || after.Load() != 0 {
		t.Errorf("%d signs of life, %d after the answer, %v", alive.Load(), after.Load(), err)
	}
}
