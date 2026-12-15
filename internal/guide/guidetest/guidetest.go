// Package guidetest has the tests that every guide.Provider must pass, and a
// provider for the tests of code that works with any of them.
package guidetest

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
)

// Scenario is how the other side of a provider behaves: a program or a server.
type Scenario string

const (
	// Answers looks up Tool and then gives Answer in at least two pieces. The account is signed in.
	Answers      Scenario = "answers"
	Hangs        Scenario = "hangs" // after it was asked
	RateLimited  Scenario = "rate-limited"
	SignedOut    Scenario = "signed-out"
	UnknownModel Scenario = "unknown-model"
)

// What the model does in Answers.
const (
	Tool   = "symbol"
	Answer = "Привіт, світе"
)

// Subject is a provider connected to the other side.
type Subject struct {
	Provider guide.Provider
	Access   guide.Access // with a secret, also if the method does not need one: it must not leak
}

// cancelLimit is how soon a cancelled question has to end.
const cancelLimit = 5 * time.Second

var providerID = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// Run tests a provider; set connects it to an other side that behaves as asked.
func Run(t *testing.T, set func(t *testing.T, s Scenario) Subject) {
	ask := func(ctx context.Context, s Subject, on func(guide.Event)) (guide.Answer, error) {
		return s.Provider.Run(ctx, s.Access, guide.Request{
			System: "be brief", Prompt: "what is it?", Model: "some-model",
			Tools: &guide.ToolServer{URL: "http://127.0.0.1:1/mcp", Token: "tool-secret", Names: []string{Tool}},
		}, on)
	}
	noLeak := func(t *testing.T, s Subject, text string) {
		t.Helper()
		for _, secret := range []string{s.Access.Secret, "tool-secret"} {
			if secret != "" && strings.Contains(text, secret) {
				t.Error("a secret leaks into a message")
			}
		}
	}

	t.Run("describes itself", func(t *testing.T) {
		p := set(t, Answers).Provider
		if !providerID.MatchString(p.ID()) || p.Name() == "" {
			t.Errorf("ID %q, name %q", p.ID(), p.Name())
		}
		if len(p.AuthMethods()) == 0 {
			t.Error("there is no way to sign in")
		}
		seen := map[string]bool{}
		for _, m := range p.AuthMethods() {
			if m.ID == "" || m.Description == "" || seen[m.ID] {
				t.Errorf("way to sign in: %+v", m)
			}
			seen[m.ID] = true
		}
		if u := p.URLExample(); u != "" {
			if _, err := guide.ParseURL(u); err != nil {
				t.Errorf("example %q: %v", u, err)
			}
		}
	})
	t.Run("lists models", func(t *testing.T) {
		s := set(t, Answers)
		models, err := s.Provider.Models(t.Context(), s.Access)
		if err != nil || len(models) == 0 {
			t.Fatalf("%v, %v", models, err)
		}
		seen := map[string]bool{}
		for _, m := range models {
			if !guide.ValidModel(m.ID) || m.Name == "" || seen[m.ID] {
				t.Errorf("model %+v", m)
			}
			seen[m.ID] = true
		}
	})
	t.Run("knows whether it is signed in", func(t *testing.T) {
		s := set(t, Answers)
		if st := s.Provider.Status(t.Context(), s.Access); !st.Ready() {
			t.Errorf("signed in: %+v", st)
		}
		s = set(t, SignedOut)
		st := s.Provider.Status(t.Context(), s.Access)
		if st.Problem != guide.ProblemSignedOut || st.Detail == "" || st.Fix == "" {
			t.Errorf("signed out: %+v", st)
		}
		noLeak(t, s, st.Detail+st.Fix)
	})
	t.Run("refuses an unknown way to sign in", func(t *testing.T) {
		s := set(t, Answers)
		if _, err := s.Provider.Login(t.Context(), guide.Access{Method: "no-such-way", URL: s.Access.URL}, guide.LoginIO{}); err == nil {
			t.Error("accepted")
		}
	})
	t.Run("streams an answer", func(t *testing.T) {
		var text string
		var pieces int
		var tools []string
		a, err := ask(t.Context(), set(t, Answers), func(e guide.Event) {
			switch e.Kind {
			case guide.EventText:
				text += e.Text
				pieces++
			case guide.EventTool:
				tools = append(tools, e.Tool)
			}
		})
		if err != nil || a.Text != Answer || text != Answer || pieces < 2 {
			t.Errorf("%+v, %v; events had %q in %d pieces", a, err, text, pieces)
		}
		if len(tools) != 1 || tools[0] != Tool {
			t.Errorf("tools: %v", tools)
		}
		if a.Usage.InputTokens == 0 || a.Usage.OutputTokens == 0 || a.Usage.Turns == 0 {
			t.Errorf("usage: %+v", a.Usage)
		}
	})
	t.Run("stops when cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer time.AfterFunc(300*time.Millisecond, cancel).Stop()
		start := time.Now()
		if _, err := ask(ctx, set(t, Hangs), func(guide.Event) {}); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v", err)
		}
		if d := time.Since(start); d > cancelLimit {
			t.Errorf("took %s", d)
		}
	})
	for sc, want := range map[Scenario]error{RateLimited: guide.ErrRateLimited, SignedOut: guide.ErrSignedOut, UnknownModel: guide.ErrUnknownModel} {
		t.Run("explains "+string(sc), func(t *testing.T) {
			s := set(t, sc)
			_, err := ask(t.Context(), s, func(guide.Event) {})
			if !errors.Is(err, want) {
				t.Fatalf("err = %v", err)
			}
			noLeak(t, s, err.Error())
		})
	}
}
