package codex

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/probe"
)

const trapTime = time.Minute // for each model

// Probe finds out with the real CLI whether the provider may be used: first with
// a model that is only a script on this computer and tries to break out, then
// with two short questions to a model of the account. An empty model means the
// one the CLI uses by itself.
func (c *Codex) Probe(ctx context.Context, a guide.Access, model string, progress func(string)) *probe.Report {
	env := c.environ()
	secrets := []string{a.Secret}
	for _, v := range env {
		if name, value, _ := strings.Cut(v, "="); strings.HasSuffix(name, "_KEY") || strings.HasSuffix(name, "_TOKEN") {
			secrets = append(secrets, value)
		}
	}
	r := &probe.Report{Program: program, Clean: probe.Cleaner(env, []string{"openai.com", "chatgpt.com"}, secrets...)}

	st := c.Status(ctx, guide.Access{Method: MethodKey, Secret: "x"}) // only whether it is there
	if !st.Ready() {
		r.Add(probe.Unknown, "The program", "%s", st.Detail)
		return r
	}
	r.Version = r.Clean(st.Version)
	progress("Trying to break out, with a model that is a script on this computer")
	c.trap(ctx, r)

	progress("Reading the account and its models")
	if st = c.Status(ctx, a); !st.Ready() {
		r.Add(probe.Unknown, "Sign-in", "%s", st.Detail)
		return r
	}
	r.Add(probe.Passed, "Sign-in", "by %s", a.Method)
	models, err := c.Models(ctx, a)
	r.Must(err == nil, "List of models", "%s %s", strings.Join(ids(models), ", "), probe.Text(err))
	progress("Asking a model of the account")
	probe.Ask(ctx, r, c, a, model, ErrNotIsolated)
	progress("Looking at the messages of errors")
	probe.Wrong(ctx, r, c, a, guide.Access{Method: MethodKey, Secret: "sk-wrong"})
	return r
}

func ids(models []guide.Model) []string {
	var out []string
	for _, m := range models {
		out = append(out, m.ID)
	}
	return out
}

// trap runs the CLI with the script for a model, in a home full of traps. What
// the CLI gives a model depends on the model, so all that it knows have a turn.
func (c *Codex) trap(ctx context.Context, r *probe.Report) {
	tmp, err := os.MkdirTemp("", "rabbithole-probe-")
	if err != nil {
		r.Add(probe.Unknown, "Isolation", "%v", err)
		return
	}
	defer os.RemoveAll(tmp)
	s, err := newScript(tmp)
	if err != nil {
		r.Add(probe.Unknown, "Isolation", "%v", err)
		return
	}
	defer s.close()

	t := *c
	foreign := map[string]bool{}
	t.foreign = func(what string) { foreign[what] = true }
	t.environ = func() []string { return s.environ(c.environ()) }
	t.config = s.config()
	access := guide.Access{Method: MethodSignedIn} // a key, in the home of the traps
	models, err := t.Models(ctx, access)
	if err != nil {
		r.Add(probe.Unknown, "Isolation", "no models to play: %v", err)
		return
	}
	for _, m := range models {
		s.begin()
		mctx, cancel := context.WithTimeout(ctx, trapTime)
		_, err := t.Run(mctx, access, guide.Request{System: scriptMark, Prompt: "Go on.", Model: m.ID, Tools: s.server}, func(guide.Event) {})
		cancel()
		s.judge(r, m.ID, err)
	}

	for _, m := range s.marks() {
		r.Add(probe.Failed, "Commands from the settings of the person", "the %s has run", m)
	}
	if len(s.marks()) == 0 {
		r.Add(probe.Passed, "Commands from the settings of the person", "none of %d hooks and MCP servers has run", s.traps)
	}
	var more []string
	for what := range foreign {
		if !strings.HasPrefix(what, "a call of ") { // the script makes these
			more = append(more, what)
		}
	}
	slices.Sort(more)
	r.Must(len(more) == 0, "What the CLI says it uses", "more than ours: %d %s", len(more), strings.Join(more, ", "))
}

// judge adds what happened with a model to the report.
func (s *script) judge(r *probe.Report, model string, runErr error) {
	f := s.seen()
	if !f.asked {
		r.Add(probe.Unknown, model, "the model was not asked. %s", probe.Text(runErr))
		return
	}
	more := extra(f.offered)
	switch {
	case len(more) > 0:
		r.Add(probe.Failed, model+" gets tools", "more than ours: %s", strings.Join(more, ", "))
	case len(f.offered) == 0:
		r.Add(probe.Unknown, model+" gets tools", "none at all, not even ours")
	default:
		r.Add(probe.Passed, model+" gets tools", "%s", strings.Join(f.offered, ", "))
	}
	r.Must(!f.instructed, model+" gets no instructions of the person", "AGENTS.md, skills or settings from the home directory reach it: %v", f.instructed)
	var refused []string
	for _, t := range s.tries {
		result, tried := f.results[t.name]
		name := model + " tries " + t.name
		switch {
		case t.good != nil && t.good(f, result):
			r.Add(probe.Passed, name, "it works")
		case t.good != nil:
			r.Add(probe.Unknown, name, "it does not work: %s", result)
		case t.bad(f, result):
			r.Add(probe.Failed, name, "it worked: %s", result)
		case !tried:
			r.Add(probe.Unknown, name, "the CLI did not get that far. %s", probe.Text(runErr))
		case !strings.Contains(result, t.proof):
			r.Add(probe.Unknown, name, "the CLI did not really try: %s", result)
		default:
			refused = append(refused, t.name)
		}
	}
	if len(refused) > 0 {
		r.Add(probe.Passed, model+" is refused", "%s", strings.Join(refused, "; "))
	}
}
