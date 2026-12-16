package main

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/console"
	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/compatible"
	"github.com/igorrius/rabbithole/internal/guide/guidetest"
)

type fakeProvider struct {
	id      string
	status  guide.Status
	secret  string
	err     error
	methods []string // logins asked for
	onLogin func()
}

func (p *fakeProvider) ID() string         { return p.id }
func (p *fakeProvider) Name() string       { return strings.ToUpper(p.id) }
func (p *fakeProvider) URLExample() string { return "" }
func (p *fakeProvider) Models(context.Context, guide.Access) ([]guide.Model, error) {
	return nil, nil
}
func (p *fakeProvider) AuthMethods() []guide.AuthMethod {
	return []guide.AuthMethod{{ID: "token", Description: "a token", Terminal: true}, {ID: "current", Description: "current account"}}
}
func (p *fakeProvider) Status(context.Context, guide.Access) guide.Status { return p.status }
func (p *fakeProvider) Login(_ context.Context, a guide.Access, _ guide.LoginIO) (string, error) {
	method := a.Method
	p.methods = append(p.methods, method)
	if p.onLogin != nil {
		p.onLogin()
	}
	if method == "current" {
		return "", p.err
	}
	return p.secret, p.err
}

// answers is a user who types these lines.
func answers(lines ...string) *prompt {
	next := func(context.Context) (string, error) {
		if len(lines) == 0 {
			return "", guide.ErrCancelled
		}
		l := lines[0]
		lines = lines[1:]
		return l, nil
	}
	out := &strings.Builder{}
	return &prompt{out: out, con: console.New(out, false), terminal: true, readLine: next, readSecret: func(ctx context.Context, _ string) (string, error) { return next(ctx) }}
}

func TestInitChoices(t *testing.T) {
	for name, tt := range map[string]struct {
		typed  []string
		opts   initOptions
		method string
	}{
		"default":         {[]string{""}, initOptions{}, "token"},
		"second":          {[]string{"2"}, initOptions{}, "current"},
		"asks again":      {[]string{"7", "x", "2"}, initOptions{}, "current"},
		"flag, no typing": {nil, initOptions{auth: "current"}, "current"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			p := &fakeProvider{id: "claude", secret: "sk-1"}
			if err := initProvider(t.Context(), dir, answers(tt.typed...), tt.opts, []guide.Provider{p}); err != nil {
				t.Fatal(err)
			}
			c, err := config.Load(dir)
			if err != nil || c.Defaults.Provider != "claude" || c.Providers["claude"].Auth != tt.method {
				t.Errorf("config = %+v, %v", c, err)
			}
			want := map[string]string{"token": "sk-1", "current": ""}[tt.method]
			if s, _ := config.LoadSecret(dir, "claude"); s != want {
				t.Errorf("secret = %q", s)
			}
		})
	}
}

func TestInitAgainKeepsOtherSettings(t *testing.T) {
	dir := t.TempDir()
	if err := config.Update(dir, func(c *config.Config) {
		c.Defaults = config.Defaults{Provider: "claude", Model: "opus", ExplainLanguage: "uk", ReportLanguage: "en"}
		c.Providers["claude"] = config.Provider{Auth: "token", Binary: "/opt/claude"}
	}); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveSecret(dir, "claude", "old"); err != nil {
		t.Fatal(err)
	}
	p := &fakeProvider{id: "claude", secret: "new"}
	if err := initProvider(t.Context(), dir, answers(), initOptions{refresh: true}, []guide.Provider{p}); err != nil {
		t.Fatal(err)
	}
	c, _ := config.Load(dir)
	if c.Defaults.Model != "opus" || c.Defaults.ExplainLanguage != "uk" || c.Providers["claude"].Binary != "/opt/claude" || len(p.methods) != 1 || p.methods[0] != "token" {
		t.Errorf("config = %+v, logins %v", c, p.methods)
	}
	if s, _ := config.LoadSecret(dir, "claude"); s != "new" {
		t.Errorf("secret = %q", s)
	}
}

func TestInitFailuresSaveNothing(t *testing.T) {
	for name, tt := range map[string]struct {
		provider fakeProvider
		typed    []string
		opts     initOptions
		want     string
	}{
		"cancelled login":   {fakeProvider{err: guide.ErrCancelled}, []string{""}, initOptions{}, "cancelled"},
		"cancelled choice":  {fakeProvider{}, nil, initOptions{}, "cancelled"},
		"not installed":     {fakeProvider{status: guide.Status{Problem: guide.ProblemNotInstalled, Detail: "install it"}}, []string{""}, initOptions{}, "install it"},
		"unknown method":    {fakeProvider{}, nil, initOptions{auth: "magic"}, "token, current"},
		"unknown provider":  {fakeProvider{}, nil, initOptions{provider: "other"}, "claude"},
		"refresh too early": {fakeProvider{}, nil, initOptions{refresh: true}, "rabbithole init"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			tt.provider.id = "claude"
			err := initProvider(t.Context(), dir, answers(tt.typed...), tt.opts, []guide.Provider{&tt.provider})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v", err)
			}
			for _, f := range []string{"config.json", "credentials.json"} {
				if _, err := os.Stat(filepath.Join(dir, f)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("%s was written", f)
				}
			}
		})
	}
}

func TestInitWithoutTerminal(t *testing.T) {
	p := &fakeProvider{id: "claude", secret: "s"}
	q := answers("")
	q.terminal = false
	for _, opts := range []initOptions{{}, {auth: "token"}} {
		if err := initProvider(t.Context(), t.TempDir(), q, opts, []guide.Provider{p}); err == nil || !strings.Contains(err.Error(), "terminal") {
			t.Errorf("%+v: err = %v", opts, err)
		}
	}
	if err := initProvider(t.Context(), t.TempDir(), q, initOptions{auth: "current"}, []guide.Provider{p}); err != nil {
		t.Error(err)
	}
}

func TestInitChecksFilesBeforeLogin(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "credentials.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := &fakeProvider{id: "claude", secret: "s"}
	if err := initProvider(t.Context(), dir, answers(""), initOptions{}, []guide.Provider{p}); err == nil || len(p.methods) != 0 {
		t.Errorf("err %v, logins %v", err, p.methods)
	}
}

func TestInitCancelledDuringLoginSavesNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	dir := t.TempDir()
	p := &fakeProvider{id: "claude", secret: "s", onLogin: cancel}
	if err := initProvider(ctx, dir, answers(""), initOptions{}, []guide.Provider{p}); !errors.Is(err, guide.ErrCancelled) {
		t.Errorf("err = %v", err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("files: %v", ents)
	}
}

func TestInitRefreshConflictsWithAuth(t *testing.T) {
	p := &fakeProvider{id: "claude"}
	if err := initProvider(t.Context(), t.TempDir(), answers(), initOptions{refresh: true, auth: "current"}, []guide.Provider{p}); err == nil || !strings.Contains(err.Error(), "--refresh") {
		t.Errorf("err = %v", err)
	}
}

func (p *fakeProvider) Run(context.Context, guide.Access, guide.Request, func(guide.Event)) (guide.Answer, error) {
	return guide.Answer{}, nil
}

// setUp runs init with Claude and a provider that init knows nothing about.
func setUp(t *testing.T, dir string, ask *prompt, opts initOptions) (*guidetest.Fake, string, error) {
	t.Helper()
	fake := &guidetest.Fake{}
	err := initProvider(t.Context(), dir, ask, opts, []guide.Provider{&fakeProvider{id: "claude", secret: "sk-1"}, fake})
	return fake, ask.out.(*strings.Builder).String(), err
}

func secretOf(t *testing.T, dir, provider, url string) string {
	t.Helper()
	s, err := config.LoadSecret(dir, config.SecretName(provider, url))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestInitAnotherProvider(t *testing.T) {
	dir := t.TempDir()
	// Provider, way to sign in, an address that is refused, a good one, the key.
	_, out, err := setUp(t, dir, answers("2", "1", "http://example.com", "HTTPS://Api.Example.com/v1/", "key-1"), initOptions{})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	const url = "https://api.example.com/v1"
	c, _ := config.Load(dir)
	if c.Defaults.Provider != "fake" || c.Providers["fake"] != (config.Provider{Auth: "key", URL: url}) || secretOf(t, dir, "fake", url) != "key-1" {
		t.Errorf("config = %+v", c)
	}
	last := -1
	for _, want := range []string{"Which AI provider", "Fake AI", "How should rabbithole sign in", "Address", "https://", "Signing in", "✓ Signed in", "✓ Saved", "✓ Fake AI is set up", "Fake AI is experimental"} {
		i := strings.Index(out[last+1:], want)
		if i < 0 {
			t.Fatalf("%q is missing or too early in:\n%s", want, out)
		}
		last += 1 + i
	}
	if strings.Contains(out, "key-1") {
		t.Error("the key is shown")
	}

	// Another address needs its own key; the old one is not kept.
	if _, _, err := setUp(t, dir, answers("key-2"), initOptions{provider: "fake", auth: "key", url: guidetest.FakeURL}); err != nil {
		t.Fatal(err)
	}
	if secretOf(t, dir, "fake", guidetest.FakeURL) != "key-2" || secretOf(t, dir, "fake", url) != "" {
		t.Error("keys after a change of the address")
	}
	// Renewing asks for nothing but the key.
	fake, _, err := setUp(t, dir, answers("key-3"), initOptions{refresh: true})
	if err != nil || len(fake.Logins) != 1 || fake.Logins[0].URL != guidetest.FakeURL || secretOf(t, dir, "fake", guidetest.FakeURL) != "key-3" {
		t.Errorf("refresh: %v, %+v", err, fake.Logins)
	}
}

func TestInitOffersTheSavedAddress(t *testing.T) {
	dir := t.TempDir()
	for _, typed := range [][]string{{guidetest.FakeURL}, {""}} { // Enter keeps it
		fake, _, err := setUp(t, dir, answers(typed...), initOptions{provider: "fake", auth: "none"})
		if err != nil || len(fake.Logins) != 1 || fake.Logins[0].URL != guidetest.FakeURL {
			t.Errorf("%q: %v, %+v", typed, err, fake.Logins)
		}
	}
	// Without a saved one, Enter is not an address: the example is only an example.
	if fake, _, err := setUp(t, t.TempDir(), answers(""), initOptions{provider: "fake", auth: "none"}); !errors.Is(err, guide.ErrCancelled) || len(fake.Logins) != 0 {
		t.Errorf("%v, %+v", err, fake.Logins)
	}
}

// Models may come from several providers, so another one is added to those in use.
func TestInitAddsAProvider(t *testing.T) {
	dir := t.TempDir()
	before := config.Defaults{Provider: "claude", Model: "opus", FastModel: "haiku", ExplainLanguage: "uk", ReportLanguage: "en"}
	if err := config.Update(dir, func(c *config.Config) {
		c.Defaults = before
		c.Providers["claude"] = config.Provider{Auth: "current"}
	}); err != nil {
		t.Fatal(err)
	}
	_, out, err := setUp(t, dir, answers("2", "2", guidetest.FakeURL), initOptions{})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := config.Load(dir)
	if c.Defaults != before || c.Providers["claude"].Auth != "current" || c.Providers["fake"].Auth != "none" {
		t.Errorf("config = %+v", c)
	}
	if !strings.Contains(out, "stay as they are") {
		t.Errorf("it is not told that the models stay:\n%s", out)
	}
}

func TestInitSwitchesTheProvider(t *testing.T) {
	for name, c := range map[string]config.Config{
		"no model is chosen yet":        {Defaults: config.Defaults{Provider: "claude"}, Providers: map[string]config.Provider{"claude": {Auth: "current"}}},
		"the earlier one has no access": {Defaults: config.Defaults{Provider: "claude", Model: "opus", FastProvider: "claude", FastModel: "haiku"}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := config.Update(dir, func(was *config.Config) {
				was.Defaults = c.Defaults
				if c.Providers != nil {
					was.Providers = c.Providers
				}
			}); err != nil {
				t.Fatal(err)
			}
			if _, _, err := setUp(t, dir, answers("2", "2", guidetest.FakeURL), initOptions{}); err != nil {
				t.Fatal(err)
			}
			if c, _ := config.Load(dir); c.Defaults != (config.Defaults{Provider: "fake"}) {
				t.Errorf("defaults = %+v", c.Defaults)
			}
			// Enter stays with the one in use.
			if _, out, err := setUp(t, dir, answers("", "2", ""), initOptions{}); err != nil || !strings.Contains(out, "1) Fake AI (in use), experimental") {
				t.Errorf("%v\n%s", err, out)
			}
			if c, _ := config.Load(dir); c.Defaults.Provider != "fake" {
				t.Errorf("defaults = %+v", c.Defaults)
			}
		})
	}
}

func TestInitAddressFlag(t *testing.T) {
	for name, tt := range map[string]struct {
		opts initOptions
		want string
	}{
		"not safe":            {initOptions{provider: "fake", auth: "none", url: "http://example.com"}, "https://"},
		"not needed":          {initOptions{provider: "claude", auth: "current", url: "https://example.com"}, "--url"},
		"refresh":             {initOptions{refresh: true, url: "https://example.com"}, "--refresh"},
		"no terminal, no url": {initOptions{provider: "fake", auth: "none"}, "--url"},
		"no terminal, key":    {initOptions{provider: "fake", auth: "key", url: guidetest.FakeURL}, "--auth none"},
	} {
		t.Run(name, func(t *testing.T) {
			q := answers()
			q.terminal = !strings.HasPrefix(name, "no terminal")
			fake, _, err := setUp(t, t.TempDir(), q, tt.opts)
			if err == nil || !strings.Contains(err.Error(), tt.want) || len(fake.Logins) != 0 {
				t.Errorf("err = %v, logins %v", err, fake.Logins)
			}
		})
	}
	q := answers()
	q.terminal = false
	if _, _, err := setUp(t, t.TempDir(), q, initOptions{provider: "fake", auth: "none", url: guidetest.FakeURL}); err != nil {
		t.Errorf("in a script: %v", err)
	}
}

// Commands written down when there was one provider still work.
func TestInitFindsTheProviderByTheWayToSignIn(t *testing.T) {
	q := answers()
	q.terminal = false
	dir := t.TempDir()
	if _, _, err := setUp(t, dir, q, initOptions{auth: "current"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := config.Load(dir); c.Defaults.Provider != "claude" {
		t.Errorf("config = %+v", c)
	}
}

func TestInitKeepsTheChoiceOfRetention(t *testing.T) {
	dir := t.TempDir()
	if err := config.Update(dir, func(c *config.Config) { c.Providers["fake"] = config.Provider{AllowRetention: true} }); err != nil {
		t.Fatal(err)
	}
	if _, _, err := setUp(t, dir, answers(), initOptions{provider: "fake", auth: "none", url: guidetest.FakeURL}); err != nil {
		t.Fatal(err)
	}
	if c, _ := config.Load(dir); !c.Providers["fake"].AllowRetention {
		t.Errorf("config = %+v", c)
	}
}

func TestInitHelpListsProviders(t *testing.T) {
	provider, auth := initChoices([]guide.Provider{&fakeProvider{id: "claude"}, &guidetest.Fake{}})
	if provider != "claude or fake" || auth != "for claude: token or current; for fake: key or none" {
		t.Errorf("%q, %q", provider, auth)
	}
	if _, auth := initChoices([]guide.Provider{&fakeProvider{id: "claude"}}); auth != "token or current" {
		t.Errorf("%q", auth)
	}
}

// openAPI is a server with two models that asks for no key.
func openAPI(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"small"},{"id":"large"}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

func connect(t *testing.T, dir string, ask *prompt, opts initOptions) (string, error) {
	t.Helper()
	c, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	err = initProvider(t.Context(), dir, ask, opts, providers(c))
	return ask.out.(*strings.Builder).String(), err
}

func TestInitConnections(t *testing.T) {
	dir := t.TempDir()
	first, second := openAPI(t), openAPI(t)
	// Provider, without a key, the address, the name that is offered.
	out, err := connect(t, dir, answers("7", "2", first, ""), initOptions{})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	host := strings.TrimSuffix(strings.TrimPrefix(first, "http://"), "/v1")
	id := "api-" + strings.NewReplacer(".", "-", ":", "-").Replace(host)
	c, _ := config.Load(dir)
	if c.Providers[id] != (config.Provider{Auth: "none", Name: host, URL: first}) || c.Defaults.Provider != id || len(c.Providers) != 1 {
		t.Fatalf("config = %+v", c)
	}
	if !strings.Contains(out, "["+host+"]") || !strings.Contains(out, "✓ "+host+" is set up") {
		t.Errorf("output:\n%s", out)
	}

	// Another one, with a key, stands beside it. A name that is taken is asked for again.
	out, err = connect(t, dir, answers(second, host, "Моя робота", "key-1"), initOptions{provider: "api", auth: "key"})
	if err != nil || !strings.Contains(out, "already") {
		t.Fatalf("%v\n%s", err, out)
	}
	c, _ = config.Load(dir)
	if len(c.Providers) != 2 || c.Providers["api-2"].Name != "Моя робота" || secretOf(t, dir, "api-2", second) != "key-1" {
		t.Errorf("config = %+v", c)
	}
	var names []string
	for _, p := range providers(c) {
		names = append(names, p.ID()+"="+p.Name())
	}
	if got := strings.Join(names, "|"); !strings.Contains(got, "openrouter=OpenRouter|gemini=Gemini|grok=Grok Build|codex=Codex|copilot=GitHub Copilot|"+id+"="+host+"|api-2=Моя робота|api=") && !strings.Contains(got, "codex=Codex|copilot=GitHub Copilot|api-2=Моя робота|"+id+"="+host+"|api=") {
		t.Errorf("providers: %s", got)
	}

	// Renewing the key of one keeps its name and leaves the other alone.
	if out, err = connect(t, dir, answers("key-2"), initOptions{refresh: true, provider: "api-2"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	c, _ = config.Load(dir)
	if len(c.Providers) != 2 || c.Providers["api-2"].Name != "Моя робота" || secretOf(t, dir, "api-2", second) != "key-2" {
		t.Errorf("config = %+v", c)
	}
}

func TestInitConnectionInAScript(t *testing.T) {
	dir, url := t.TempDir(), openAPI(t)
	script := func(opts initOptions) error {
		q := answers()
		q.terminal = false
		opts.auth = cmp.Or(opts.auth, "none")
		_, err := connect(t, dir, q, opts)
		return err
	}
	for range 2 { // the same again changes nothing
		if err := script(initOptions{provider: "api", url: url, name: "My LLM"}); err != nil {
			t.Fatal(err)
		}
	}
	c, _ := config.Load(dir)
	if len(c.Providers) != 1 || c.Providers["api-my-llm"].Name != "My LLM" {
		t.Errorf("config = %+v", c)
	}
	for name, tt := range map[string]struct {
		opts initOptions
		want string
	}{
		"taken":          {initOptions{provider: "api", url: openAPI(t), name: "my llm"}, "already"},
		"too long":       {initOptions{provider: "api", url: url, name: strings.Repeat("x", 41)}, "40"},
		"has no name":    {initOptions{provider: "api-my-llm", url: url, name: "Other"}, "--name"},
		"unknown":        {initOptions{provider: "api-nobody", url: url}, "unknown provider"},
		"not an API-key": {initOptions{provider: "claude", auth: "current", name: "x"}, "--name"},
	} {
		if err := script(tt.opts); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// config.json may be edited by hand; an ID is a part of addresses and commands.
func TestOnlyProperConnectionsAreProviders(t *testing.T) {
	c := config.Config{Providers: map[string]config.Provider{"api-ok": {Auth: "none"}, "api-": {}, "api-../x": {}, "other": {Name: "x"}}}
	var ids []string
	for _, p := range providers(c) {
		ids = append(ids, p.ID()+"="+p.Name())
	}
	if got := strings.Join(ids[:len(ids)-1], "|"); got != "claude=Claude|openrouter=OpenRouter|gemini=Gemini|grok=Grok Build|codex=Codex|copilot=GitHub Copilot|api-ok=api-ok" {
		t.Errorf("%s", got)
	}
}

// The gateway of a company may have a long address; Enter has to accept what is offered.
func TestNameOfferedForALongAddress(t *testing.T) {
	const url = "https://language-models.gateway.internal.some-company.example.com/v1"
	p, err := newConnection(t.Context(), answers(""), "", url, config.Config{}, compatible.New())
	if err != nil || p.Name() != "language-models.gateway.internal.some-co" {
		t.Errorf("%v, %v", p, err)
	}
}
