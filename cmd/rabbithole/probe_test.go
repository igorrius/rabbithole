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

// Grok Build and Codex stay out until a person has run the probe with the real
// program and an account, and it has passed:
// https://github.com/igorrius/rabbithole/issues/128 and 129.
func TestProbedProgramsAreNotOfferedYet(t *testing.T) {
	for name, probed := range probes() {
		if probed.ID() != name {
			t.Errorf("%s is called %s", name, probed.ID())
		}
		if slices.ContainsFunc(providers(config.Config{}), func(p guide.Provider) bool { return p.ID() == name }) {
			t.Errorf("%s is offered without proof that it only reads", name)
		}
	}
}
