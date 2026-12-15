package openrouter

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/guidetest"
)

const key = "sk-or-v1-secret"

// site is openrouter.ai.
type site struct {
	scenario guidetest.Scenario
	asked    []string
	chats    []map[string]any
	exchange map[string]string
	referer  string
}

const models = `{"data":[
 {"id":"z/kept","name":"Z: Kept","context_length":0,"pricing":{"prompt":"0","completion":"0"},"supported_parameters":["tools"],"architecture":{"output_modalities":["text"]}},
 {"id":"a/private","name":"A: Private","context_length":1000000,"pricing":{"prompt":"0.0000025","completion":"0.00001"},"supported_parameters":["tools","reasoning"],"architecture":{"output_modalities":["text"]}},
 {"id":"~a/latest","name":"","context_length":200000,"pricing":{"prompt":"-1","completion":"-1"},"supported_parameters":["tools"],"architecture":{"output_modalities":["text"]}},
 {"id":"a/private:batch","name":"A: Private (batch)","supported_parameters":["tools"],"architecture":{"output_modalities":["text"]}},
 {"id":"a/no-tools","name":"A: No tools","supported_parameters":["reasoning"],"architecture":{"output_modalities":["text"]}},
 {"id":"a/painter","name":"A: Painter","supported_parameters":["tools"],"architecture":{"output_modalities":["image"]}}]}`

const private = `{"data":[
 {"model_id":"a/private","supported_parameters":["tools"],"safety_retention":false},
 {"model_id":"~a/latest","supported_parameters":["tools"],"safety_retention":false},
 {"model_id":"a/private:batch","supported_parameters":["tools"],"safety_retention":false},
 {"model_id":"z/kept","supported_parameters":["temperature"],"safety_retention":false},
 {"model_id":"z/kept","supported_parameters":["tools"],"safety_retention":true}]}`

func (s *site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.asked = append(s.asked, r.URL.Path)
	s.referer = r.Header.Get("HTTP-Referer")
	fail := func(code int, text string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, `{"error":{"message":"`+text+`"}}`)
	}
	if r.URL.Path == "/api/v1/auth/keys" {
		_ = json.NewDecoder(r.Body).Decode(&s.exchange)
		if s.exchange["code"] != "good" {
			fail(403, "Invalid code or code_verifier")
			return
		}
		_, _ = io.WriteString(w, `{"key":"`+key+`"}`)
		return
	}
	if s.scenario == guidetest.SignedOut || r.Header.Get("Authorization") != "Bearer "+key {
		fail(401, "User not found.")
		return
	}
	switch r.URL.Path {
	case "/api/v1/key":
		_, _ = io.WriteString(w, `{"data":{"label":"x"}}`)
	case "/api/v1/models/user":
		_, _ = io.WriteString(w, models)
	case "/api/v1/endpoints/zdr":
		_, _ = io.WriteString(w, private)
	case "/api/v1/chat/completions":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.chats = append(s.chats, body)
		switch s.scenario {
		case guidetest.Hangs:
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
		case guidetest.RateLimited:
			fail(429, "Rate limit exceeded")
		case guidetest.UnknownModel:
			fail(400, "some-model is not a valid model ID")
		default:
			w.Header().Set("Content-Type", "text/event-stream")
			end := `"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"cost":0.001}}` + "\n\ndata: [DONE]\n\n"
			if len(s.chats) == 1 {
				_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"1","function":{"name":"`+guidetest.Tool+`","arguments":"{}"}}]},`+end)
				return
			}
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"Привіт, "}}]}`+"\n\n"+`data: {"choices":[{"delta":{"content":"світе"},`+end)
		}
	default:
		fail(404, "Not found")
	}
}

func fake(t *testing.T, s *site) *OpenRouter {
	t.Helper()
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return &OpenRouter{site: srv.URL}
}

func TestProvider(t *testing.T) {
	guidetest.Run(t, func(t *testing.T, s guidetest.Scenario) guidetest.Subject {
		return guidetest.Subject{Provider: fake(t, &site{scenario: s}), Access: guide.Access{Method: MethodKey, Secret: key}}
	})
}

func TestOnlyUsefulModelsAreOffered(t *testing.T) {
	p := fake(t, &site{})
	for keep, want := range map[bool]string{false: "A: Private|~a/latest", true: "A: Private|Z: Kept|~a/latest"} {
		list, err := p.Models(t.Context(), guide.Access{Secret: key, AllowRetention: keep})
		var names []string
		for _, m := range list {
			names = append(names, m.Name)
		}
		if err != nil || strings.Join(names, "|") != want {
			t.Errorf("retention %v: %v, %v", keep, names, err)
		}
	}
}

func TestModelsTellPriceAndContext(t *testing.T) {
	list, err := fake(t, &site{}).Models(t.Context(), guide.Access{Secret: key, AllowRetention: true})
	if err != nil || len(list) != 3 {
		t.Fatalf("%v, %v", list, err)
	}
	if m := list[0]; m.Context != 1_000_000 || m.Price == nil || *m.Price != (guide.Price{Input: 2.5, Output: 10}) {
		t.Errorf("%+v, %+v", m, m.Price)
	}
	if m := list[1]; m.Context != 0 || m.Price == nil || *m.Price != (guide.Price{}) {
		t.Errorf("free: %+v, %+v", m, m.Price)
	}
	if m := list[2]; m.Context != 200_000 || m.Price != nil { // it depends on where the question goes
		t.Errorf("a changing price: %+v, %+v", m, m.Price)
	}
}

// Nothing is sent to a provider that was not set up.
func TestNoKeyNoRequests(t *testing.T) {
	s := &site{}
	p := fake(t, s)
	if l, err := p.Models(t.Context(), guide.Access{}); len(l) != 0 || !errors.Is(err, guide.ErrSignedOut) {
		t.Errorf("%v, %v", l, err)
	}
	if st := p.Status(t.Context(), guide.Access{}); st.Problem != guide.ProblemSignedOut {
		t.Errorf("%+v", st)
	}
	if _, err := p.Run(t.Context(), guide.Access{}, guide.Request{Model: "m"}, func(guide.Event) {}); !errors.Is(err, guide.ErrSignedOut) {
		t.Error(err)
	}
	if len(s.asked) != 0 {
		t.Errorf("asked %v", s.asked)
	}
}

func TestStatusWithoutNetwork(t *testing.T) {
	p := &OpenRouter{site: "http://127.0.0.1:1"}
	if st := p.Status(t.Context(), guide.Access{Secret: key}); st.Problem != guide.ProblemUnknown || st.Detail == "" || strings.Contains(st.Detail, key) {
		t.Errorf("%+v", st)
	}
}

func TestRequest(t *testing.T) {
	ask := func(a guide.Access, r guide.Request) map[string]any {
		s := &site{}
		a.Secret = key
		_, _ = fake(t, s).Run(t.Context(), a, r, func(guide.Event) {})
		if s.referer != "" {
			t.Error("the request tells more than it has to")
		}
		return s.chats[0]
	}
	b := ask(guide.Access{}, guide.Request{Model: "anthropic/x", Quick: true})
	if p, _ := b["provider"].(map[string]any); p["zdr"] != true {
		t.Errorf("provider: %v", b["provider"])
	}
	if r, _ := b["reasoning"].(map[string]any); r["effort"] != "low" {
		t.Errorf("reasoning: %v", b["reasoning"])
	}
	if b["cache_control"] == nil {
		t.Error("every step pays for the whole conversation again")
	}
	b = ask(guide.Access{AllowRetention: true}, guide.Request{Model: "openai/x"})
	for _, f := range []string{"provider", "reasoning", "cache_control"} {
		if b[f] != nil {
			t.Errorf("%s: %v", f, b[f])
		}
	}
}

func TestLoginWithKey(t *testing.T) {
	typed := " " + key + "\n"
	lio := guide.LoginIO{Out: io.Discard, ReadSecret: func(string) (string, error) { return typed, nil }}
	p := fake(t, &site{})
	if s, err := p.Login(t.Context(), guide.Access{Method: MethodKey}, lio); s != key || err != nil {
		t.Errorf("%q, %v", s, err)
	}
	typed = "wrong"
	if s, err := p.Login(t.Context(), guide.Access{Method: MethodKey}, lio); s != "" || err == nil || !strings.Contains(err.Error(), "does not work") {
		t.Errorf("%q, %v", s, err)
	}
	typed = ""
	if _, err := p.Login(t.Context(), guide.Access{Method: MethodKey}, lio); !errors.Is(err, guide.ErrCancelled) {
		t.Error(err)
	}
}

// browse is a person who signs in on the page; visit gets the address to return to.
func browse(t *testing.T, visit func(callback url.Values, back string)) (*site, string, string, error) {
	t.Helper()
	s := &site{}
	p := fake(t, s)
	var out strings.Builder
	var wg sync.WaitGroup
	defer wg.Wait()
	got, err := p.Login(t.Context(), guide.Access{Method: MethodBrowser}, guide.LoginIO{Out: &out, OpenURL: func(page string) error {
		u, err := url.Parse(page)
		if err != nil || u.Path != "/auth" {
			t.Errorf("page %q, %v", page, err)
		}
		wg.Go(func() { visit(u.Query(), u.Query().Get("callback_url")) })
		return nil
	}})
	return s, got, out.String(), err
}

func get(t *testing.T, address string) string {
	res, err := http.Get(address)
	if err != nil {
		t.Error(err)
		return ""
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.Status + " " + string(b)
}

func TestLoginInBrowser(t *testing.T) {
	var challenge, page, forged string
	s, got, out, err := browse(t, func(q url.Values, back string) {
		challenge = q.Get("code_challenge")
		if q.Get("code_challenge_method") != "S256" || q.Get("state") == "" || !strings.HasPrefix(back, "http://localhost:") {
			t.Errorf("query %v", q)
		}
		forged = get(t, back+"?code=evil&state=guess")
		page = get(t, back+"?code=good&state="+url.QueryEscape(q.Get("state")))
	})
	if got != key || err != nil {
		t.Fatalf("%q, %v", got, err)
	}
	if !strings.HasPrefix(forged, "400") || !strings.Contains(page, "terminal") {
		t.Errorf("forged: %s; page: %s", forged, page)
	}
	sum := sha256.Sum256([]byte(s.exchange["code_verifier"]))
	if len(s.exchange["code_verifier"]) < 43 || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge || s.exchange["code_challenge_method"] != "S256" {
		t.Errorf("exchange %v for %s", s.exchange, challenge)
	}
	if !strings.Contains(out, "/auth?") || strings.Contains(out, key) || strings.Contains(out, s.exchange["code_verifier"]) {
		t.Errorf("output %s", out)
	}
}

func TestLoginInBrowserRefused(t *testing.T) {
	if _, got, _, err := browse(t, func(_ url.Values, back string) { get(t, back+"?error=access_denied") }); got != "" || !errors.Is(err, guide.ErrCancelled) {
		t.Errorf("%q, %v", got, err)
	}
	if _, got, _, err := browse(t, func(q url.Values, back string) { get(t, back+"?code=old&state="+q.Get("state")) }); got != "" || err == nil || !strings.Contains(err.Error(), "Invalid code") {
		t.Errorf("%q, %v", got, err)
	}
}

func TestLoginWithoutBrowser(t *testing.T) {
	var out strings.Builder
	ctx := t.Context()
	p := fake(t, &site{})
	done := make(chan error, 1)
	opened := make(chan string, 1)
	go func() {
		_, err := p.Login(ctx, guide.Access{Method: MethodBrowser}, guide.LoginIO{Out: &out, OpenURL: func(u string) error { opened <- u; return errors.New("no browser") }})
		done <- err
	}()
	u, _ := url.Parse(<-opened)
	q := u.Query()
	get(t, q.Get("callback_url")+"?code=good&state="+q.Get("state")) // the person followed the printed link
	if err := <-done; err != nil || !strings.Contains(out.String(), u.String()) {
		t.Errorf("%v, %s", err, out.String())
	}
}
