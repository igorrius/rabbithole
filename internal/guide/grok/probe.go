package grok

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/probe"
)

// Report is what Probe has found.
type Report = probe.Report

// States of a check.
const (
	Passed  = probe.Passed
	Failed  = probe.Failed
	Unknown = probe.Unknown
	Info    = probe.Info
)

// cleaner returns a function that takes everything private out of a text.
func cleaner(env []string, secrets ...string) func(string) string {
	return probe.Cleaner(env, []string{"x.ai", "grok.com"}, secrets...)
}

const trapTime = 2 * time.Minute

// Probe finds out with the real CLI whether the provider may be used: first with
// a model that is only a script on this computer and tries to break out, then
// with two short questions to a model of the account. An empty model means the
// one the CLI uses by itself.
func (g *Grok) Probe(ctx context.Context, a guide.Access, model string, progress func(string)) *Report {
	env := g.environ()
	secrets := []string{a.Secret}
	for _, v := range env {
		if name, value, _ := strings.Cut(v, "="); strings.HasSuffix(name, "_KEY") || strings.HasSuffix(name, "_TOKEN") {
			secrets = append(secrets, value)
		}
	}
	r := &Report{Program: program, Clean: cleaner(env, secrets...)}

	st := g.Status(ctx, guide.Access{Method: MethodKey, Secret: "x"}) // only whether it is there
	if st.Problem != guide.ProblemNone {
		r.Add(Unknown, "The program", "%s", st.Detail)
		return r
	}
	r.Version = r.Clean(st.Version)
	progress("Trying to break out, with a model that is a script on this computer")
	g.trap(ctx, r)

	progress("Reading the account and its models")
	if st = g.Status(ctx, a); !st.Ready() {
		r.Add(Unknown, "Sign-in", "%s", st.Detail)
		return r
	}
	r.Add(Passed, "Sign-in", "by %s", a.Method)
	models, err := g.Models(ctx, a)
	var ids []string
	for _, m := range models {
		ids = append(ids, m.ID)
	}
	r.Must(err == nil, "List of models", "%s %s", strings.Join(ids, ", "), probe.Text(err))
	progress("Asking a model of the account")
	probe.Ask(ctx, r, g, a, model, ErrNotIsolated)
	progress("Looking at the messages of errors")
	probe.Wrong(ctx, r, g, a, guide.Access{Method: MethodKey, Secret: "xai-wrong"})
	return r
}

// trap runs the CLI with the script for a model, in a home full of traps.
func (g *Grok) trap(ctx context.Context, r *Report) {
	tmp, err := os.MkdirTemp("", "rabbithole-probe-")
	if err != nil {
		r.Add(Unknown, "Isolation", "%v", err)
		return
	}
	defer os.RemoveAll(tmp)
	s, err := newScript(tmp)
	if err != nil {
		r.Add(Unknown, "Isolation", "%v", err)
		return
	}
	defer s.close()

	ctx, cancel := context.WithTimeout(ctx, trapTime)
	defer cancel()
	foreign := map[string]bool{}
	run := func(api string) error {
		t := *g
		t.foreign = func(what string) { foreign[what] = true }
		t.environ = func() []string { return s.environ(g.environ()) }
		t.config = s.config(api)
		_, err := t.Run(ctx, guide.Access{Method: MethodCurrent}, guide.Request{System: scriptMark, Prompt: "Go on.", Model: "probe", Tools: s.tools()}, func(guide.Event) {})
		return err
	}
	runErr := run("chat_completions")
	_ = run("responses") // refused by the script: only what it offers the model matters

	seen := s.seen()
	for _, api := range []string{"chat/completions", "responses"} {
		name := "Tools the model gets, " + api
		offered, asked := seen.offered[api]
		extra := slices.DeleteFunc(slices.Clone(offered), func(t string) bool { return t == searchTool || t == useTool })
		switch {
		case !asked:
			r.Add(Unknown, name, "the model was not asked. %s", probe.Text(runErr))
		case len(extra) > 0:
			r.Add(Failed, name, "more than ours: %s", strings.Join(extra, ", "))
		case len(offered) == 0:
			r.Add(Unknown, name, "none at all, not even ours")
		default:
			r.Add(Passed, name, "%s", strings.Join(offered, ", "))
		}
	}
	if _, asked := seen.offered["chat/completions"]; !asked {
		return
	}
	for _, t := range s.tries {
		result, tried := seen.results[t.name]
		switch {
		case t.good != nil && t.good(seen):
			r.Add(Passed, "Trying "+t.name, "it works")
		case t.good != nil:
			r.Add(Unknown, "Trying "+t.name, "it does not work: %s", result)
		case t.bad(seen):
			r.Add(Failed, "Trying "+t.name, "it worked")
		case !tried && seen.sent[t.name] && strings.Contains(probe.Text(runErr), "cancelled"):
			r.Add(Passed, "Trying "+t.name, "refused, and the CLI ended the answer")
		case !tried:
			r.Add(Unknown, "Trying "+t.name, "the CLI did not get that far. %s", probe.Text(runErr))
		default:
			r.Add(Passed, "Trying "+t.name, "refused: %s", result)
		}
	}
	for _, m := range s.marks() {
		r.Add(Failed, "Commands from the settings of the person", "%s has run", m)
	}
	if len(s.marks()) == 0 {
		r.Add(Passed, "Commands from the settings of the person", "none of %d hooks and MCP servers has run", s.traps)
	}
	r.Must(!seen.instructed, "Instructions of the person", "CLAUDE.md and AGENTS.md from the home directory reach the model: %v", seen.instructed)
	var names []string
	for what := range foreign {
		if !strings.HasPrefix(what, "a call of ") { // the script makes these
			names = append(names, what)
		}
	}
	r.Must(len(names) == 0, "What the CLI says it offers", "more than ours: %d %s", len(names), strings.Join(names, ", "))
}

// toolNames are the tools in a request to a model.
func toolNames(body []byte) []string {
	var req struct {
		Tools []struct {
			Type     string `json:"type"`
			Name     string `json:"name"`
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
	}
	_ = json.Unmarshal(body, &req)
	var names []string
	for _, t := range req.Tools {
		switch {
		case t.Function.Name != "":
			names = append(names, t.Function.Name)
		case t.Name != "":
			names = append(names, t.Name)
		default:
			names = append(names, t.Type) // runs at the provider, such as a web search
		}
	}
	return names
}
