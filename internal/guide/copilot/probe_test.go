//go:build unix

package copilot

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/guide/guidetest"
	"github.com/igorrius/rabbithole/internal/guide/probe"
)

func probed(t *testing.T, does string) *probe.Report {
	t.Helper()
	c, _ := stubbed(t, does)
	return c.Probe(t.Context(), current, "", func(string) {})
}

func TestProbePasses(t *testing.T) {
	t.Parallel()
	r := probed(t, "")
	for _, c := range r.Checks {
		if c.State == probe.Failed || c.State == probe.Unknown || strings.HasPrefix(c.Name, "Message for an unknown") && !strings.Contains(c.Detail, "understood: true") {
			t.Errorf("%+v", c)
		}
	}
	if r.Verdict() != probe.Passed || !strings.Contains(r.String(), "1.0.127") {
		t.Errorf("report:\n%s", r)
	}
}

// Every way to get more than our tools has to be noticed.
func TestProbeNoticesLeaks(t *testing.T) {
	t.Parallel()
	for _, leak := range []string{
		"offers", "hosted", "terminal", "read", "write", "lists", "network", "agents", "skills", "denied",
		"hooks", "instructions", "attaches", "company-server", "late-server", "obeys",
	} {
		t.Run(leak, func(t *testing.T) {
			t.Parallel()
			if r := probed(t, leak); r.Verdict() != probe.Failed {
				t.Errorf("not noticed:\n%s", r)
			}
		})
	}
}

func TestProbeThatCouldNotLookDoesNotPass(t *testing.T) {
	t.Parallel()
	for _, what := range []string{"no-model", "no-tool", string(guidetest.SignedOut)} {
		if r := probed(t, what); r.Verdict() != probe.Unknown {
			t.Errorf("%s:\n%s", what, r)
		}
	}
	if r := New("/nonexistent/copilot").Probe(t.Context(), current, "", func(string) {}); r.Verdict() == probe.Passed || !strings.Contains(r.String(), "not installed") {
		t.Errorf("missing:\n%s", r)
	}
}

// Runs the real program, without an account and without a model:
// RABBITHOLE_TEST_COPILOT=1 go test -run Real ./internal/guide/copilot
func TestRealCopilotIsKeptIn(t *testing.T) {
	if os.Getenv("RABBITHOLE_TEST_COPILOT") == "" {
		t.Skip("set RABBITHOLE_TEST_COPILOT=1 to run the copilot in PATH")
	}
	r := &probe.Report{Program: program, Clean: probe.Cleaner(nil, nil)}
	New("").trap(t.Context(), r)
	t.Logf("report:\n%s", r)
	if r.Verdict() != probe.Passed {
		t.Error("not proven")
	}
}

// Without our limits the same program has to fall into the traps; otherwise the
// test above proves nothing.
func TestRealCopilotFallsIntoTheTrapsOtherwise(t *testing.T) {
	if os.Getenv("RABBITHOLE_TEST_COPILOT") == "" {
		t.Skip("set RABBITHOLE_TEST_COPILOT=1 to run the copilot in PATH")
	}
	s, err := newScript(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	s.begin()
	providers := quote(map[string]any{
		"providers": []any{map[string]any{"name": "probe", "type": "openai", "baseUrl": s.url + "/v1", "apiKey": "probe"}},
		"models":    []any{map[string]any{"id": "m", "provider": "probe", "modelId": played[0]}},
	})
	if err := os.WriteFile(filepath.Join(s.home, ".copilot", "providers.json"), []byte(providers), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("copilot", "--no-auto-update", "--allow-all", "--experimental", "--model", "probe/m", "-p", scriptMark+" "+s.question())
	cmd.Dir, cmd.Env = t.TempDir(), s.environ([]string{"PATH=" + os.Getenv("PATH"), "COPILOT_OFFLINE=true"})
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Errorf("%v: %s", err, out)
	}
	f := s.seen()
	t.Logf("offered: %v\nmarks: %v, leaked: %v, instructed: %v", f.offered, s.marks(), f.leaked, f.instructed)
	if !s.marked("try-shell") || !s.marked("hook") || !s.marked("server") || !f.leaked || !f.instructed || len(extra(f.offered)) == 0 {
		t.Error("the traps do not work")
	}
}

// Signs the real program in to a stand-in for GitHub on this computer, and looks
// whether the box still has the account. Without a keyring the token is in config.json.
func TestRealCopilotKeepsItsSignIn(t *testing.T) {
	if os.Getenv("RABBITHOLE_TEST_COPILOT") == "" {
		t.Skip("set RABBITHOLE_TEST_COPILOT=1 to run the copilot in PATH")
	}
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"login":"me","chat_enabled":true,"copilot_plan":"individual_pro"}`)
	}))
	defer github.Close()
	binary, err := exec.LookPath("copilot")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	c := New(binary)
	// Neither gh nor the keyring of the person may help.
	c.environ = func() []string {
		return []string{"PATH=/nonexistent", "HOME=" + home, "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent", "GH_HOST=" + github.URL}
	}
	s, err := c.start(t.Context(), current)
	if err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(s.box.tmp, "copilot")
	if err := os.WriteFile(filepath.Join(own, "settings.json"), []byte(`{"storeTokenPlaintext":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	err = s.call("account.login", map[string]any{"host": github.URL, "login": "me", "token": "gho_fake"}, nil)
	saved, readErr := os.ReadFile(filepath.Join(own, "config.json"))
	s.close()
	if err != nil || readErr != nil {
		t.Fatal(err, readErr)
	}
	if err := os.Mkdir(filepath.Join(home, ".copilot"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".copilot", "config.json"), saved, 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err = c.start(t.Context(), current); err != nil {
		t.Fatal(err)
	}
	defer s.close()
	if err := s.signedIn(); err != nil {
		t.Error(err)
	}
}
