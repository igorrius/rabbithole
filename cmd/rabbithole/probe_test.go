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

func TestOnlyClaudeIsNotExperimental(t *testing.T) {
	var proven []string
	all := providers(config.Config{Providers: map[string]config.Provider{"api-home": {Auth: "none", Name: "Home", URL: "http://localhost:1"}}})
	for _, p := range all {
		if !guide.Experimental(p) {
			proven = append(proven, p.ID())
		}
	}
	if !slices.Equal(proven, []string{"claude"}) || len(all) != 5 {
		t.Errorf("proven: %v of %d", proven, len(all))
	}
}

// Scripts that leave out --provider must not change their meaning.
func TestWaysToSignInStillFindTheirProvider(t *testing.T) {
	for method, want := range map[string]string{"token": "claude", "current": "claude", "browser": "openrouter", "account": "grok"} {
		if got := providerWith(method, providers(config.Config{})); got != want {
			t.Errorf("%s: %q, want %q", method, got, want)
		}
	}
}
