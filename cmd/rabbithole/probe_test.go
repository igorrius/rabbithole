package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/guide"
)

func TestProbeNeedsAKnownProgram(t *testing.T) {
	for _, args := range [][]string{{}, {"claude"}, {"grok", "more"}} {
		if err := runProbe(args); err == nil || !strings.Contains(err.Error(), "rabbithole probe grok") {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestProbesAreOfProviders(t *testing.T) {
	for name, probed := range probes() {
		if probed.ID() != name || !slices.ContainsFunc(providers(config.Config{}), func(p guide.Provider) bool { return p.ID() == name }) {
			t.Errorf("%s: %s", name, probed.ID())
		}
	}
}

func TestExperimentalProviders(t *testing.T) {
	var proven []string
	all := providers(config.Config{Providers: map[string]config.Provider{"api-home": {Auth: "none", Name: "Home", URL: "http://localhost:1"}}})
	for _, p := range all {
		if !guide.Experimental(p) {
			proven = append(proven, p.ID())
		}
	}
	slices.Sort(proven)
	if !slices.Equal(proven, []string{"claude", "grok"}) || len(all) != 8 {
		t.Errorf("proven: %v of %d", proven, len(all))
	}
}

// Scripts that leave out --provider must not change their meaning.
func TestWaysToSignInStillFindTheirProvider(t *testing.T) {
	for method, want := range map[string]string{"token": "claude", "current": "claude", "browser": "openrouter", "gemini-key": "gemini", "account": "grok", "signed-in": "codex", "github": "copilot", "github-token": "copilot"} {
		if got := providerWith(method, providers(config.Config{})); got != want {
			t.Errorf("%s: %q, want %q", method, got, want)
		}
	}
}
