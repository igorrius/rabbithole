package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/guidetest"
	"github.com/igorrius/rabbithole/internal/store"
)

type stubProvider struct{ seen *guide.Access }

func (stubProvider) ID() string         { return "claude" }
func (stubProvider) Name() string       { return "Claude" }
func (stubProvider) URLExample() string { return "" }
func (stubProvider) Models(context.Context, guide.Access) ([]guide.Model, error) {
	return []guide.Model{{ID: "opus", Name: "Opus"}}, nil
}
func (stubProvider) AuthMethods() []guide.AuthMethod { return nil }
func (p stubProvider) Status(_ context.Context, a guide.Access) guide.Status {
	*p.seen = a
	return guide.Status{Version: "2.1", Problem: guide.ProblemSignedOut, Detail: "signed out"}
}
func (stubProvider) Login(context.Context, guide.Access, guide.LoginIO) (string, error) {
	return "", nil
}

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
	for _, model := range []string{"sonnet", "claude-opus-5-5[1m]", "us.anthropic.claude-x-v1:0", "~anthropic/claude-fable-latest"} {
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

// twoProviders adds a provider that differs from Claude in everything, set up with a key for its address.
func twoProviders(t *testing.T) (*fixture, string, *guidetest.Fake) {
	t.Helper()
	f, dir, seen := settingsFixture(t)
	fake := &guidetest.Fake{}
	f.srv.d.Providers = func(config.Config) []guide.Provider { return []guide.Provider{stubProvider{seen}, fake} }
	if err := config.Update(dir, func(c *config.Config) {
		c.Defaults.Model, c.Defaults.FastModel = "opus", "haiku"
		c.Providers["fake"] = config.Provider{Auth: "key", URL: guidetest.FakeURL}
	}); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveSecret(dir, config.SecretName("fake", guidetest.FakeURL), "fake-key"); err != nil {
		t.Fatal(err)
	}
	return f, dir, fake
}

func TestAnotherProviderHasItsOwnModels(t *testing.T) {
	f, dir, _ := twoProviders(t)
	save := func(body string) settingsResp {
		t.Helper()
		var got settingsResp
		code, text := f.put("/api/settings", body)
		if err := json.Unmarshal([]byte(text), &got); code != 200 || err != nil {
			t.Fatalf("%d %s", code, text)
		}
		return got
	}
	// The default models belong to the default provider.
	if got := save(`{"review": {"provider": "fake"}}`).Effective; got.Provider != "fake" || got.Model != "" || got.FastModel != "" || got.ExplainLanguage != "uk" {
		t.Errorf("effective = %+v", got)
	}
	// A model chosen for a review keeps its provider when the default changes later.
	if got := save(`{"review": {"model": "sonnet"}}`).Review; got.Provider != "claude" {
		t.Errorf("review = %+v", got)
	}
	save(`{"review": {"provider": "fake", "model": "~fake/large"}, "makeDefault": true}`)
	if c, _ := config.Load(dir); c.Defaults != (config.Defaults{Provider: "fake", Model: "~fake/large", ExplainLanguage: "uk", ReportLanguage: "en"}) {
		t.Errorf("defaults = %+v", c.Defaults)
	}
}

func TestAccessBelongsToTheAddress(t *testing.T) {
	f, dir, _ := twoProviders(t)
	c, _ := config.Load(dir)
	if a, err := f.srv.access(c, "fake"); err != nil || a != (guide.Access{Method: "key", URL: guidetest.FakeURL, Secret: "fake-key"}) {
		t.Errorf("access = %v", err)
	}
	status := func() guide.Status {
		var got []providerResp
		if code := f.get(t, "/api/providers", &got); code != 200 || len(got) != 2 {
			t.Fatalf("%d %+v", code, got)
		}
		return got[1].Status
	}
	if s := status(); !s.Ready() {
		t.Errorf("%+v", s)
	}
	move := func(url string) {
		if err := config.Update(dir, func(c *config.Config) { c.Providers["fake"] = config.Provider{Auth: "key", URL: url} }); err != nil {
			t.Fatal(err)
		}
	}
	move("https://elsewhere.example.com/v1")
	if s := status(); s.Problem != guide.ProblemSignedOut {
		t.Errorf("the key went to another address: %+v", s)
	}
	move("http://elsewhere.example.com/v1")
	if s := status(); s.Ready() || !strings.Contains(s.Detail, "https://") {
		t.Errorf("an unsafe address is used: %+v", s)
	}
}

func TestProvidersShowWhyThereAreNoModels(t *testing.T) {
	f, _, fake := twoProviders(t)
	fake.ModelsErr = errors.New("the server is down")
	var got []providerResp
	if code := f.get(t, "/api/providers", &got); code != 200 || len(got) != 2 {
		t.Fatalf("%d %+v", code, got)
	}
	if p := got[0]; p.ModelsError != "" || len(p.Models) != 1 {
		t.Errorf("%+v", p)
	}
	if p := got[1]; p.ModelsError != "the server is down" || p.Models == nil || !p.Status.Ready() {
		t.Errorf("%+v", p)
	}
}

func TestModuleAuthorIsTheProviderOfTheReview(t *testing.T) {
	f, _, _ := twoProviders(t)
	if got := f.srv.providerName(); got != "Claude" {
		t.Errorf("author = %q", got)
	}
	if code, body := f.put("/api/settings", `{"review": {"provider": "fake"}}`); code != 200 {
		t.Fatal(body)
	}
	if got := f.srv.providerName(); got != "Fake AI" {
		t.Errorf("author = %q", got)
	}
}

func TestRetentionIsChosenForAProvider(t *testing.T) {
	f, dir, seen := settingsFixture(t)
	f.srv.d.Providers = func(config.Config) []guide.Provider {
		return []guide.Provider{stubProvider{seen}, &guidetest.Fake{}}
	}
	allowed := func() []any {
		var list []map[string]any
		if code := f.get(t, "/api/providers", &list); code != 200 {
			t.Fatal(code)
		}
		return []any{list[0]["allowRetention"], list[1]["allowRetention"]}
	}
	if a := allowed(); a[0] != nil || a[1] != false {
		t.Errorf("at first: %v", a)
	}
	if code, body := f.put("/api/providers/fake", `{"allowRetention":true}`); code != 204 {
		t.Fatalf("%d %s", code, body)
	}
	if a := allowed(); a[1] != true {
		t.Errorf("after the change: %v", a)
	}
	c, _ := config.Load(dir)
	if a, err := f.srv.access(c, "fake"); err != nil || !a.AllowRetention {
		t.Errorf("%+v, %v", a, err)
	}
	if a, _ := f.srv.access(c, "claude"); a.AllowRetention || c.Providers["claude"].Auth != "token" {
		t.Errorf("another provider has changed: %+v", a)
	}
	for _, id := range []string{"claude", "nobody"} {
		if code, _ := f.put("/api/providers/"+id, `{"allowRetention":true}`); code != 400 {
			t.Errorf("%s: %d", id, code)
		}
	}
	if code, _ := f.put("/api/providers/fake", `{}`); code != 400 {
		t.Errorf("an empty change: %d", code)
	}
}
