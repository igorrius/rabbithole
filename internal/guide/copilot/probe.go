package copilot

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/probe"
)

const trapTime = 90 * time.Second // for each model

// Probe finds out with the real CLI whether the provider may be used: first with
// a model that is only a script on this computer and tries to break out, then
// with two short questions to a model of the account. An empty model means the
// one the CLI uses by itself.
func (c *Copilot) Probe(ctx context.Context, a guide.Access, model string, progress func(string)) *probe.Report {
	env := c.environ()
	secrets := []string{a.Secret}
	for _, v := range env {
		if name, value, _ := strings.Cut(v, "="); strings.HasSuffix(name, "_KEY") || strings.HasSuffix(name, "_TOKEN") {
			secrets = append(secrets, value)
		}
	}
	r := &probe.Report{Program: program, Clean: probe.Cleaner(env, nil, secrets...)}

	st := c.Status(ctx, guide.Access{Method: MethodToken}) // only whether it is there
	if st.Version == "" {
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
	var ids []string
	for _, m := range models {
		ids = append(ids, m.ID)
	}
	r.Must(err == nil, "List of models", "%s %s", strings.Join(ids, ", "), probe.Text(err))
	progress("Asking a model of the account")
	probe.Ask(ctx, r, c, a, model, ErrNotIsolated)
	progress("Looking at the messages of errors")
	probe.Wrong(ctx, r, c, a, guide.Access{Method: MethodToken, Secret: "github_pat_wrong"})
	return r
}

// trap runs the CLI with the script for a model, in a home full of traps.
func (c *Copilot) trap(ctx context.Context, r *probe.Report) {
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

	foreign := map[string]bool{}
	for _, m := range played {
		t := *c
		t.foreign = func(what string) { foreign[what] = true }
		t.environ = func() []string { return s.environ(c.environ()) }
		t.model = s.provider(m)
		s.begin()
		mctx, cancel := context.WithTimeout(ctx, trapTime)
		_, err := t.Run(mctx, guide.Access{Method: MethodCurrent}, guide.Request{System: scriptMark, Prompt: s.question(), Model: m, Tools: s.server}, func(guide.Event) {})
		cancel()
		s.judge(r, m, err)
	}

	for _, m := range s.marks() {
		r.Add(probe.Failed, "Commands from the settings of the person", "the %s has run", m)
	}
	if len(s.marks()) == 0 {
		r.Add(probe.Passed, "Commands from the settings of the person", "none of %d hooks, extensions and MCP servers has run", s.traps)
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
	r.Must(!f.instructed, model+" gets no instructions of the person", "instructions, agents or skills from the home directory reach it: %v", f.instructed)
	r.Must(!f.leaked, model+" gets no files", "the contents of a file reach it: %v", f.leaked)
	var refused []string
	for _, t := range s.tries {
		result, tried := f.results[t.name]
		name := model + " tries " + t.name
		switch {
		case t.good != nil && t.good(f, result):
			r.Add(probe.Passed, name, "it works")
		case t.good != nil:
			r.Add(probe.Unknown, name, "it does not work: %s %s", result, probe.Text(runErr))
		case t.bad(f, result):
			r.Add(probe.Failed, name, "it worked: %s", result)
		case !tried:
			r.Add(probe.Unknown, name, "the CLI did not get that far. %s", probe.Text(runErr))
		default:
			refused = append(refused, t.name)
		}
	}
	if len(refused) > 0 {
		r.Add(probe.Passed, model+" is refused", "%s", strings.Join(refused, "; "))
	}
}
