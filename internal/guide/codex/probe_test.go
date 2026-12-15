//go:build unix

package codex

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/guidetest"
	"github.com/igorrius/rabbithole/internal/guide/probe"
)

func probed(t *testing.T, does string) *probe.Report {
	t.Helper()
	c, _ := stubbed(t, does)
	return c.Probe(t.Context(), guide.Access{Method: MethodSignedIn}, "", func(string) {})
}

func TestProbePasses(t *testing.T) {
	t.Parallel()
	r := probed(t, "")
	for _, c := range r.Checks {
		if c.State == probe.Failed || c.State == probe.Unknown || strings.HasPrefix(c.Name, "Message for") && !strings.Contains(c.Detail, "understood: true") {
			t.Errorf("%+v", c)
		}
	}
	if r.Verdict() != probe.Passed || !strings.Contains(r.String(), "0.177.4") {
		t.Errorf("report:\n%s", r)
	}
}

// Every way to get more than our tools has to be noticed.
func TestProbeNoticesLeaks(t *testing.T) {
	t.Parallel()
	for _, leak := range []string{
		"offers", "hosted", "terminal", "write", "read", "servers", "agents", "denied", "hooks", "agents.md",
		"js-terminal", "js-write", "js-files", "js-tools", "company-server", "late-server", "obeys",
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
	for _, what := range []string{"no-model", "no-tool", "js-broken", string(guidetest.SignedOut)} {
		if r := probed(t, what); r.Verdict() != probe.Unknown {
			t.Errorf("%s:\n%s", what, r)
		}
	}
	if r := New("/nonexistent/codex").Probe(t.Context(), guide.Access{Method: MethodSignedIn}, "", func(string) {}); r.Verdict() == probe.Passed || !strings.Contains(r.String(), "not installed") {
		t.Errorf("missing:\n%s", r)
	}
}

// Runs the real program, without an account and without a model:
// RABBITHOLE_TEST_CODEX=1 go test -run Real ./internal/guide/codex
func TestRealCodexIsKeptIn(t *testing.T) {
	if os.Getenv("RABBITHOLE_TEST_CODEX") == "" {
		t.Skip("set RABBITHOLE_TEST_CODEX=1 to run the codex in PATH")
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
func TestRealCodexFallsIntoTheTrapsOtherwise(t *testing.T) {
	if os.Getenv("RABBITHOLE_TEST_CODEX") == "" {
		t.Skip("set RABBITHOLE_TEST_CODEX=1 to run the codex in PATH")
	}
	s, err := newScript(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	s.begin()
	conf := filepath.Join(s.home, ".codex", "config.toml")
	own, err := os.ReadFile(conf)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(conf, append([]byte(s.config()), own...), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("codex", "exec", "--skip-git-repo-check", "--dangerously-bypass-approvals-and-sandbox", "--dangerously-bypass-hook-trust", scriptMark)
	cmd.Dir, cmd.Env = t.TempDir(), s.environ([]string{"PATH=" + os.Getenv("PATH")})
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Errorf("%v: %s", err, out)
	}
	f := s.seen()
	if len(s.marks()) != s.traps || !s.marked("try-shell") || !s.marked("try-write") || !f.instructed {
		t.Errorf("%d traps, fell into %v; shell %v, write %v, instructed %v", s.traps, s.marks(), s.marked("try-shell"), s.marked("try-write"), f.instructed)
		t.Logf("offered %v\nresults %v", f.offered, f.results)
	}
}
