package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/guidance"
	"github.com/igorrius/rabbithole/internal/guide"
)

// answering is a provider that checks that the tools are reachable while it runs.
type answering struct {
	answer string // instead of the usual one
	stubProvider
	err   error
	hold  bool
	more  string // after the answer
	tools *int   // status code of the MCP server for the given token
}

func (p answering) Run(ctx context.Context, a guide.Access, r guide.Request, on func(guide.Event)) (guide.Answer, error) {
	if p.err != nil {
		return guide.Answer{}, p.err
	}
	if p.answer != "" {
		return guide.Answer{Text: p.answer}, nil
	}
	on(guide.Event{Kind: guide.EventTool, Tool: "change"})
	on(guide.Event{Kind: guide.EventText, Text: "Це "})
	if p.hold {
		<-ctx.Done()
		return guide.Answer{}, ctx.Err()
	}
	req, _ := http.NewRequest("POST", r.Tools.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("Authorization", "Bearer "+r.Tools.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if res, err := http.DefaultClient.Do(req); err == nil {
		*p.tools = res.StatusCode
		_ = res.Body.Close()
	}
	on(guide.Event{Kind: guide.EventText, Text: "зміна" + p.more})
	return guide.Answer{Text: "Це зміна" + p.more}, nil
}

func guideFixture(t *testing.T, p answering, model string) (*fixture, *httptest.Server, *int) {
	t.Helper()
	f, dir, seen := settingsFixture(t)
	if err := config.Update(dir, func(c *config.Config) { c.Defaults.Model = model }); err != nil {
		t.Fatal(err)
	}
	code := 0
	p.stubProvider, p.tools = stubProvider{seen}, &code
	f.srv.d.Providers = func(config.Config) []guide.Provider { return []guide.Provider{p} }
	ts := httptest.NewServer(f.h)
	t.Cleanup(ts.Close)
	ctx, cancel := context.WithCancel(context.Background())
	f.srv.StartGuide(ctx, ts.URL)
	t.Cleanup(func() { cancel(); f.srv.WaitGuide() })
	return f, ts, &code
}

// ask returns the events of an answer.
func ask(t *testing.T, f *fixture, ts *httptest.Server, body string) (int, []guideEvent) {
	t.Helper()
	req, _ := http.NewRequest("POST", ts.URL+"/api/guide/ask", strings.NewReader(body))
	req.Header.Set("X-Rabbithole-Token", f.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var out []guideEvent
	buf := new(strings.Builder)
	if _, err := copyAll(buf, res); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(buf.String(), "\n") {
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			var e guideEvent
			if err := json.Unmarshal([]byte(data), &e); err != nil {
				t.Fatal(err)
			}
			out = append(out, e)
		}
	}
	return res.StatusCode, out
}

func TestGuideStreamsAnAnswer(t *testing.T) {
	f, ts, tools := guideFixture(t, answering{}, "opus")
	code, ev := ask(t, f, ts, `{"kind": "overview"}`)
	if code != 200 || len(ev) != 5 || ev[1].Kind != "tool" || ev[2].Text != "Це " || ev[4].Kind != "done" || ev[4].Text != "Це зміна" {
		t.Errorf("%d %+v", code, ev)
	}
	if len(ev) == 0 || ev[0].Kind != "by" || ev[0].By == nil || *ev[0].By != (answerer{Provider: "Claude", Model: "opus"}) {
		t.Errorf("who answers is not told first: %+v", ev)
	}
	if *tools != 200 {
		t.Errorf("the tools answered %d", *tools)
	}
	if _, ev := ask(t, f, ts, `{"kind": "overview", "cachedOnly": true}`); len(ev) != 1 || ev[0].Kind != "done" || ev[0].Text != "Це зміна" {
		t.Errorf("cached: %+v", ev)
	}
	if _, ev := ask(t, f, ts, `{"kind": "explain", "symbol": "x", "cachedOnly": true}`); len(ev) != 1 || ev[0].Kind != "none" {
		t.Errorf("not cached: %+v", ev)
	}
}

func TestGuideTellsWhatIsLeftOutOfALongConversation(t *testing.T) {
	f, ts, _ := guideFixture(t, answering{answer: "Yes"}, "opus")
	long := strings.Repeat("a", 60_000)
	body := fmt.Sprintf(`{"kind": "chat", "messages": [{"role": "user", "text": "Why?"}, {"role": "guide", "text": %q}, {"role": "guide", "text": %q}, {"role": "user", "text": "And?"}]}`, long, long)
	if _, ev := ask(t, f, ts, body); len(ev) == 0 || ev[0].LeftOut == nil || *ev[0].LeftOut != (guidance.LeftOut{After: 1, Count: 1}) {
		t.Errorf("%+v", ev)
	}
	if _, ev := ask(t, f, ts, `{"kind": "chat", "messages": [{"role": "user", "text": "Why?"}]}`); len(ev) == 0 || ev[0].LeftOut != nil {
		t.Errorf("a short one: %+v", ev)
	}
}

func TestGuideProblems(t *testing.T) {
	for name, tt := range map[string]struct {
		err   error
		model string
		want  string
	}{
		"signed out":    {guide.ErrSignedOut, "opus", "signed-out"},
		"limit":         {guide.ErrRateLimited, "opus", "rate-limited"},
		"unknown model": {guide.ErrUnknownModel, "opus", "unknown-model"},
		"not installed": {guide.ErrNotInstalled, "opus", "not-installed"},
		"other":         {context.DeadlineExceeded, "opus", "failed"},
		"no model":      {nil, "", "no-model"},
	} {
		t.Run(name, func(t *testing.T) {
			f, ts, _ := guideFixture(t, answering{err: tt.err}, tt.model)
			code, ev := ask(t, f, ts, `{"kind": "overview"}`)
			if code != 200 || len(ev) != 2 || ev[1].Kind != "error" || ev[1].Problem != tt.want || ev[1].Text == "" {
				t.Errorf("%d %+v", code, ev)
			}
		})
	}
	t.Run("not set up", func(t *testing.T) {
		f, ts, _ := guideFixture(t, answering{}, "opus")
		f.srv.d.ConfigDir = t.TempDir()
		if _, ev := ask(t, f, ts, `{"kind": "overview"}`); len(ev) != 1 || ev[0].Problem != "not-set-up" {
			t.Errorf("%+v", ev)
		}
	})
	t.Run("bad question", func(t *testing.T) {
		f, ts, _ := guideFixture(t, answering{}, "opus")
		for _, body := range []string{`{`, `{"kind": "poem"}`, `{"kind": "chat", "messages": [{"role": "user", "text": "` + strings.Repeat("a", 2<<20) + `"}]}`} {
			if code, _ := ask(t, f, ts, body); code != 400 {
				t.Errorf("%.30s = %d", body, code)
			}
		}
	})
}

// The page says in its own words what is wrong, so only what the provider adds comes with it.
func TestGuideDetail(t *testing.T) {
	for want, err := range map[string]error{
		"resets 5pm":                      fmt.Errorf("ask Codex: %w: resets 5pm", guide.ErrRateLimited),
		guide.ErrRateLimited.Error():      guide.ErrRateLimited,
		"boom: it says":                   errors.New("boom: it says"),
		"the model is not available: x: ": fmt.Errorf("%w: x: ", errors.New("the model is not available")),
	} {
		if got := guideDetail(err); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestGuideStopsWithTheReader(t *testing.T) {
	f, ts, _ := guideFixture(t, answering{hold: true}, "opus")
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", ts.URL+"/api/guide/ask", strings.NewReader(`{"kind": "chat", "messages": [{"role": "user", "text": "hi"}]}`))
	req.Header.Set("X-Rabbithole-Token", f.token)
	if res, err := http.DefaultClient.Do(req); err == nil {
		_, _ = copyAll(new(strings.Builder), res)
		_ = res.Body.Close()
	}
	done := make(chan struct{})
	go func() { f.srv.WaitGuide(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Error("the chat still runs")
	}
}

func TestToolsNeedTheirOwnToken(t *testing.T) {
	f, ts, _ := guideFixture(t, answering{}, "opus")
	for _, token := range []string{"", f.token} {
		req, _ := http.NewRequest("POST", ts.URL+"/mcp", strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Rabbithole-Token", f.token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != 401 {
			t.Errorf("token %.5q = %d", token, res.StatusCode)
		}
	}
}

func copyAll(w *strings.Builder, res *http.Response) (int64, error) { return io.Copy(w, res.Body) }

func TestGuideFile(t *testing.T) {
	f := newFixture(t, nil) // has a.go, a/b/c.go and big.txt
	for asked, want := range map[string]string{"a/b/c.go": "a/b/c.go", "b/c.go": "a/b/c.go", "c.go": "a/b/c.go", "./a.go": "a.go", "nope.go": "", "old.txt": "", "": "", "../a.go": "a.go"} {
		var got []string
		if code := f.get(t, "/api/guide/file?path="+asked, &got); code != 200 {
			t.Errorf("%q: %d", asked, code)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q → %v, want %q", asked, got, want)
		}
	}
}

func TestFilesMeant(t *testing.T) {
	all := []string{"main.go", "orders/model.go", "orders/service.go", "payments/model.go", "payments/service.go", "users/service.go"}
	changed := func(f string) bool { return f == "users/service.go" }
	for asked, want := range map[string]string{
		"orders/model.go":                   "orders/model.go",
		"model.go":                          "orders/model.go payments/model.go", // neither is changed: the reviewer chooses
		"service.go":                        "users/service.go",                  // probably the changed one
		"shop/orders/model.go":              "orders/model.go",                   // with the directory of the repository
		"example.com/team/shop/orders/a.go": "",
		"cmd/worker/main.go":                "", // not the one at the top
		"/home/me/shop/payments/service.go": "payments/service.go",
		"billing/model.go":                  "", // another file, not one of the same name
	} {
		if got := strings.Join(filesMeant(all, asked, changed), " "); got != want {
			t.Errorf("%q → %q, want %q", asked, got, want)
		}
	}
}

func TestOverviewBringsHints(t *testing.T) {
	f, ts, _ := guideFixture(t, answering{more: "\n---hints---\n[{\"path\":\"a.go\",\"line\":3,\"kind\":\"risk\",\"text\":\"check\"}]"}, "opus")
	for _, body := range []string{`{"kind": "overview"}`, `{"kind": "overview", "cachedOnly": true}`} {
		_, ev := ask(t, f, ts, body)
		last := ev[len(ev)-1]
		if last.Text != "Це зміна" || len(last.Hints) != 1 || last.Hints[0].Line != 3 || last.Hints[0].HunkID == "" {
			t.Errorf("%s: %+v", body, last)
		}
		for _, e := range ev {
			if strings.Contains(e.Text, "hints") {
				t.Errorf("the reviewer sees %q", e.Text)
			}
		}
	}
}

func TestReportTranslation(t *testing.T) {
	f, _, _ := guideFixture(t, answering{answer: `["Why?"]`}, "opus")
	if err := config.Update(f.srv.d.ConfigDir, func(c *config.Config) { c.Defaults.ReportLanguage = "en" }); err != nil {
		t.Fatal(err)
	}
	get := func(method string) translationResp {
		t.Helper()
		return decode[translationResp](t, f.do(t, method, "/api/report/translation", nil))
	}
	if rec := f.do(t, "POST", "/api/comments", map[string]any{"path": "a.go", "side": "new", "line": 3, "hunkId": "h", "kind": "question", "body": "Чому?"}); rec.Code >= 300 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if r := get("GET"); r.Language != "en" || r.Missing != 1 || !strings.Contains(r.Markdown, "Чому?") {
		t.Errorf("before: %+v", r)
	}
	r := get("POST")
	if r.Missing != 0 || r.Problem != "" || !strings.Contains(r.Markdown, "**a.go:3** — Why?") || len(r.Bodies) != 1 {
		t.Errorf("translated: %+v", r)
	}
	if again := get("GET"); again.Markdown != r.Markdown || again.Missing != 0 {
		t.Errorf("kept: %+v", again)
	}
	if md := f.do(t, "GET", "/api/report.md", nil).Body.String(); !strings.Contains(md, "Чому?") {
		t.Errorf("the original has changed: %s", md)
	}
}

func TestReportTranslationProblem(t *testing.T) {
	f, _, _ := guideFixture(t, answering{err: guide.ErrSignedOut}, "opus")
	if err := config.Update(f.srv.d.ConfigDir, func(c *config.Config) { c.Defaults.ReportLanguage = "en" }); err != nil {
		t.Fatal(err)
	}
	f.do(t, "POST", "/api/comments", map[string]any{"path": "a.go", "side": "new", "line": 3, "hunkId": "h", "kind": "question", "body": "Чому?"})
	if r := decode[translationResp](t, f.do(t, "POST", "/api/report/translation", nil)); r.Problem != "signed-out" || r.Missing != 1 {
		t.Errorf("%+v", r)
	}
}
