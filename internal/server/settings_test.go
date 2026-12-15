package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/store"
)

type stubProvider struct{ seen *guide.Access }

func (stubProvider) ID() string                      { return "claude" }
func (stubProvider) Name() string                    { return "Claude" }
func (stubProvider) Models() []guide.Model           { return []guide.Model{{ID: "opus", Name: "Opus"}} }
func (stubProvider) AuthMethods() []guide.AuthMethod { return nil }
func (p stubProvider) Status(_ context.Context, a guide.Access) guide.Status {
	*p.seen = a
	return guide.Status{Version: "2.1", Problem: guide.ProblemSignedOut, Detail: "signed out"}
}
func (stubProvider) Login(context.Context, string, guide.LoginIO) (string, error) { return "", nil }

func settingsFixture(t *testing.T) (*fixture, string, *guide.Access) {
	t.Helper()
	dir := t.TempDir()
	if err := config.Update(dir, func(c *config.Config) {
		c.Defaults = config.Defaults{Provider: "claude", ExplainLanguage: "uk", ReportLanguage: "en"}
		c.Providers["claude"] = config.Provider{Auth: "token"}
	}); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveSecret(dir, "claude", "sk-secret"); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, nil)
	seen := &guide.Access{}
	f.srv.d.ConfigDir = dir
	f.srv.d.Providers = func(config.Config) []guide.Provider { return []guide.Provider{stubProvider{seen}} }
	return f, dir, seen
}

func (f *fixture) put(url, body string) (int, string) {
	req := httptest.NewRequest("PUT", url, strings.NewReader(body))
	req.Header.Set("X-Rabbithole-Token", f.token)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

func TestSettingsFallBackToDefaults(t *testing.T) {
	f, dir, _ := settingsFixture(t)
	var got settingsResp
	if code := f.get(t, "/api/settings", &got); code != 200 {
		t.Fatal(code)
	}
	if got.Review != (store.Settings{}) || got.Effective != (store.Settings{Provider: "claude", ExplainLanguage: "uk", ReportLanguage: "en"}) || len(got.Languages) < 2 {
		t.Errorf("got %+v", got)
	}

	code, body := f.put("/api/settings", `{"review": {"model": "opus", "reportLanguage": "pl"}}`)
	if err := json.Unmarshal([]byte(body), &got); code != 200 || err != nil {
		t.Fatalf("%d %s", code, body)
	}
	if got.Effective != (store.Settings{Provider: "claude", Model: "opus", ExplainLanguage: "uk", ReportLanguage: "pl"}) {
		t.Errorf("effective = %+v", got.Effective)
	}
	if c, _ := config.Load(dir); c.Defaults.Model != "" {
		t.Errorf("defaults changed without being asked: %+v", c.Defaults)
	}
}

func TestMakeDefault(t *testing.T) {
	f, dir, _ := settingsFixture(t)
	if code, body := f.put("/api/settings", `{"review": {"model": "opus", "explainLanguage": "pl"}, "makeDefault": true}`); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	c, err := config.Load(dir)
	if err != nil || c.Defaults != (config.Defaults{Provider: "claude", Model: "opus", ExplainLanguage: "pl", ReportLanguage: "en"}) || c.Providers["claude"].Auth != "token" {
		t.Errorf("config = %+v, %v", c, err)
	}
}

func TestSettingsValidation(t *testing.T) {
	f, dir, _ := settingsFixture(t)
	for _, body := range []string{
		`{"review": {"provider": "nope"}}`, `{"review": {"explainLanguage": "українська"}}`, `{"review": {"model": "--mcp-config=x"}}`, `{"review": {"fastModel": "--x"}}`,
		`{"review": {"model": "a b"}}`, `{`, `{"review": {"model": "` + strings.Repeat("m", 300) + `"}}`,
	} {
		if code, _ := f.put("/api/settings", strings.Replace(body, "}}", `}, "makeDefault": true}`, 1)); code != 400 {
			t.Errorf("%.60s = %d", body, code)
		}
	}
	for _, model := range []string{"sonnet", "claude-opus-5-5[1m]", "us.anthropic.claude-x-v1:0"} {
		if code, msg := f.put("/api/settings", `{"review": {"model": "`+model+`"}}`); code != 200 {
			t.Errorf("%s = %d %s", model, code, msg)
		}
	}
	if c, _ := config.Load(dir); c.Defaults.Model != "" {
		t.Errorf("defaults = %+v", c.Defaults)
	}
}

func TestProviders(t *testing.T) {
	f, _, seen := settingsFixture(t)
	var got []providerResp
	if code := f.get(t, "/api/providers", &got); code != 200 || len(got) != 1 {
		t.Fatalf("%d %+v", code, got)
	}
	if p := got[0]; p.ID != "claude" || p.Status.Problem != guide.ProblemSignedOut || len(p.Models) != 1 {
		t.Errorf("provider = %+v", p)
	}
	if seen.Secret != "sk-secret" || seen.Method != "token" {
		t.Error("the provider did not get the saved access")
	}
}

func TestSecretsStayInside(t *testing.T) {
	f, _, _ := settingsFixture(t)
	for _, url := range []string{"/api/settings", "/api/providers", "/api/review"} {
		req := httptest.NewRequest("GET", url, nil)
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, req)
		if w.Code != 401 {
			t.Errorf("%s without a token = %d", url, w.Code)
		}
		req.Header.Set("X-Rabbithole-Token", f.token)
		w = httptest.NewRecorder()
		f.h.ServeHTTP(w, req)
		if strings.Contains(w.Body.String(), "sk-secret") {
			t.Errorf("%s shows the secret", url)
		}
	}
}

func TestBrokenConfigIsExplained(t *testing.T) {
	f, dir, _ := settingsFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"version": 1,`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"GET", "PUT"} {
		req := httptest.NewRequest(method, "/api/settings", strings.NewReader(`{"review": {"model": "opus"}}`))
		req.Header.Set("X-Rabbithole-Token", f.token)
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, req)
		if w.Code != 500 || !strings.Contains(w.Body.String(), "config.json is not valid JSON") {
			t.Errorf("%s: %d %s", method, w.Code, w.Body)
		}
	}
	if code := f.get(t, "/api/review", nil); code != 200 {
		t.Errorf("review = %d", code)
	}
}

func (stubProvider) Run(context.Context, guide.Access, guide.Request, func(guide.Event)) (guide.Answer, error) {
	return guide.Answer{}, nil
}
