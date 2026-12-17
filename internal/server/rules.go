package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/modules"
	"github.com/igorrius/rabbithole/internal/rules"
	"github.com/igorrius/rabbithole/internal/store"
	"github.com/igorrius/rabbithole/internal/workshop"
)

// ruleKind begins the ID of the kind of markers a rule makes.
const ruleKind = "rule-"

type ruleInfo struct {
	ID string `json:"id"`
	rules.Info
	ownInfo
}

type ruleDraft struct {
	ID   string `json:"id"`
	Rule string `json:"rule"` // the one it is a new version of, or ""
	Was  string `json:"was,omitempty"`
	Code string `json:"code"`
	By   string `json:"by"`
	// Found is what it found when it was tried.
	Found workshop.RuleFound `json:"found"`
}

func (s *Server) ruleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/rules", s.handleRules)
	mux.HandleFunc("GET /api/rules/example", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"code": rules.Example})
	})
	change := func(f func(r *http.Request, code string) (string, error)) http.HandlerFunc {
		return changeProgram(func() bool { return s.d.OwnRules != nil }, func(r *http.Request, code string) (string, error) {
			id, err := f(r, code)
			if err == nil {
				s.forgetMarkers()
			}
			return id, err
		})
	}
	// Who adds or accepts a rule wants it to work, whatever was turned off before.
	turnOn := func(f func(r *http.Request, code string) (string, error)) http.HandlerFunc {
		return change(func(r *http.Request, code string) (string, error) {
			id, err := f(r, code)
			if err != nil {
				return "", err
			}
			return id, config.Update(s.d.ConfigDir, func(c *config.Config) {
				c.MarkersOff = slices.DeleteFunc(c.MarkersOff, func(k string) bool { return k == ruleKind+id })
			})
		})
	}
	mux.HandleFunc("POST /api/rules", turnOn(func(r *http.Request, code string) (string, error) {
		return s.d.OwnRules.Add(r.Context(), code, "you")
	}))
	mux.HandleFunc("PUT /api/rules/{id}", change(func(r *http.Request, code string) (string, error) {
		return r.PathValue("id"), s.d.OwnRules.Change(r.Context(), r.PathValue("id"), code, "you")
	}))
	mux.HandleFunc("POST /api/rules/{id}/restore", change(func(r *http.Request, _ string) (string, error) {
		return r.PathValue("id"), s.d.OwnRules.Restore(r.Context(), r.PathValue("id"))
	}))
	mux.HandleFunc("DELETE /api/rules/{id}", change(func(r *http.Request, _ string) (string, error) {
		return r.PathValue("id"), s.d.OwnRules.Delete(r.PathValue("id"))
	}))
	mux.HandleFunc("POST /api/rules/drafts/{id}/accept", turnOn(s.acceptRule))
}

func (s *Server) acceptRule(r *http.Request, _ string) (string, error) {
	l, err := s.drafts(r.Context(), true)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(l, func(d store.Draft) bool { return d.ID == r.PathValue("id") })
	if i < 0 {
		return "", modules.ErrNotFound
	}
	d, id := l[i], strings.TrimPrefix(l[i].Module, workshop.RulePrefix)
	if id != "" {
		err = s.d.OwnRules.Change(r.Context(), id, d.Code, d.By)
	}
	if id == "" || errors.Is(err, modules.ErrNotFound) { // deleted meanwhile
		id, err = s.d.OwnRules.Add(r.Context(), d.Code, d.By)
	}
	if err != nil {
		return "", err
	}
	return id, s.d.Store.DeleteDraft(r.Context(), s.key, d.ID)
}

// drafts returns the proposed modules, or the proposed rules.
func (s *Server) drafts(ctx context.Context, ofRules bool) ([]store.Draft, error) {
	l, err := s.d.Store.ProposedDrafts(ctx, s.key)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(l, func(d store.Draft) bool { return strings.HasPrefix(d.ID, workshop.RuleDraft) != ofRules }), nil
}

func (s *Server) ownRules(ctx context.Context) ([]rules.Own, error) {
	if s.d.OwnRules == nil {
		return nil, nil
	}
	return s.d.OwnRules.List(ctx)
}

func (s *Server) handleRules(w http.ResponseWriter, r *http.Request) {
	out := struct {
		Rules  []ruleInfo  `json:"rules"`
		Drafts []ruleDraft `json:"drafts"`
	}{[]ruleInfo{}, []ruleDraft{}}
	own, err := s.ownRules(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	names := map[string]string{}
	for _, o := range own {
		i := ruleInfo{ID: o.ID, Info: rules.Info{Name: o.ID}, ownInfo: ownInfo{Meta: o.Meta, Code: o.Code, Previous: o.Previous, Problem: o.Problem}}
		if o.Rule != nil {
			i.Info = o.Rule.Info()
		}
		names[o.ID] = i.Name
		out.Rules = append(out.Rules, i)
	}
	l, err := s.drafts(r.Context(), true)
	if err != nil {
		writeErr(w, err)
		return
	}
	for _, d := range l {
		x := ruleDraft{ID: d.ID, Code: d.Code, By: d.By}
		if err := json.Unmarshal(d.Found, &x.Found); err != nil {
			writeErr(w, err)
			return
		}
		if id := strings.TrimPrefix(d.Module, workshop.RulePrefix); names[id] != "" {
			x.Rule, x.Was = id, names[id]
		}
		out.Drafts = append(out.Drafts, x)
	}
	writeJSON(w, http.StatusOK, out)
}

// ruleMarkers runs the rules of the user over the change. One that fails says so at
// its kind and costs nothing else.
func (s *Server) ruleMarkers(ctx context.Context) (kinds []markerKind, found []analyzer.Marker, err error) {
	own, err := s.ownRules(ctx)
	if err != nil || len(own) == 0 {
		return nil, nil, err
	}
	facts, err := s.changeFacts(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, o := range own {
		k := markerKind{MarkerKind: analyzer.MarkerKind{ID: ruleKind + o.ID, Name: o.ID}, Own: true, Failed: o.Problem}
		if o.Rule != nil {
			k.Name, k.About = o.Rule.Info().Name, o.Rule.Info().Description
			list, err := o.Rule.Check(ctx, facts, nil)
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			if err != nil {
				k.Failed = err.Error()
			}
			for _, f := range list {
				found = append(found, analyzer.Marker{Kind: k.ID, Path: f.Path, Line: f.Line, Text: f.Text})
			}
		}
		kinds = append(kinds, k)
	}
	return kinds, found, nil
}

// maxFileLines limits what rules get of one file: more was not written by a person.
const maxFileLines = 5000

// changeFacts tells rules about the change.
func (s *Server) changeFacts(ctx context.Context) (rules.Facts, error) {
	out := rules.Facts{Functions: []rules.Function{}, Files: []rules.File{}}
	for _, f := range s.files {
		x := rules.File{Path: f.Path(), Status: string(f.Status), Added: []rules.Line{}, Deleted: []rules.Line{}}
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				switch {
				case len(x.Added)+len(x.Deleted) >= maxFileLines:
				case l.Kind == diffparse.KindAdd:
					x.Added = append(x.Added, rules.Line{Line: l.NewNo, Text: l.Text})
				case l.Kind == diffparse.KindDel:
					x.Deleted = append(x.Deleted, rules.Line{Line: l.OldNo, Text: l.Text})
				}
			}
		}
		out.Files = append(out.Files, x)
	}
	if st, _ := s.an.get(); st.State != "ready" {
		return out, nil
	}
	var changed []analyzer.ChangedSymbol
	for _, c := range s.an.symbols {
		switch c.Kind {
		case analyzer.KindFunc, analyzer.KindMethod, analyzer.KindHandler:
			if c.Change != analyzer.Deleted {
				changed = append(changed, c)
			}
		}
	}
	var err error
	out.Functions, err = s.functionFacts(ctx, changed)
	return out, err
}

// allFacts tells about the whole code as if it were new.
func (s *Server) allFacts(ctx context.Context) (rules.Facts, error) {
	m, ok := s.d.Analyzer.(analyzer.Mentioning)
	if st, _ := s.an.get(); !ok || st.State != "ready" {
		return rules.Facts{}, errors.New("there is no code analysis in this review")
	}
	var all []analyzer.ChangedSymbol
	for _, f := range m.Functions() {
		all = append(all, analyzer.ChangedSymbol{Symbol: f, Change: analyzer.Added})
	}
	list, err := s.functionFacts(ctx, all)
	return rules.Facts{Functions: list, Files: []rules.File{}}, err
}

// receiver is the type in the ID of a method, such as "time.(Time).Add".
var receiver = regexp.MustCompile(`\.\((\w+)\)\.\w+$`)

func nameOf(y analyzer.Symbol) (recv, name string) {
	if strings.Contains(string(y.ID), "#") { // "ts:a.ts#Orders.create"
		if y.Kind == analyzer.KindMethod {
			if i := strings.LastIndexByte(y.Name, '.'); i > 0 {
				return y.Name[:i], y.Name[i+1:]
			}
		}
		return "", y.Name
	}
	if m := receiver.FindStringSubmatch(string(y.ID)); m != nil {
		return m[1], y.Name[strings.LastIndexByte(y.Name, '.')+1:]
	}
	return "", y.Name
}

func (s *Server) functionFacts(ctx context.Context, list []analyzer.ChangedSymbol) ([]rules.Function, error) {
	out := []rules.Function{}
	m, ok := s.d.Analyzer.(analyzer.Mentioning)
	if !ok {
		return out, nil
	}
	// Rules ask what a function uses. Where calls are not known, a rule would take
	// that for nothing and be wrong.
	list = slices.DeleteFunc(slices.Clone(list), func(c analyzer.ChangedSymbol) bool {
		_, ok := lang.Of(c.Loc.Path)
		return ok && s.an.linked != nil && !s.an.linked(c.Symbol)
	})
	paths := map[string]bool{}
	for _, c := range list {
		paths[c.Loc.Path] = true
	}
	sources, err := s.d.Git.ShowAll(ctx, s.d.Res.HeadSHA, slices.Sorted(maps.Keys(paths)))
	if err != nil {
		return nil, fmt.Errorf("read the code for rules: %w", err)
	}
	lines := map[string][]string{}
	for p, src := range sources {
		lines[p] = textLines(src)
	}
	entries := map[analyzer.SymbolID][]string{}
	for _, e := range s.d.Analyzer.EntryPoints() {
		switch e.Kind {
		case analyzer.EntryTest, analyzer.EntryExported, analyzer.EntryUnreached:
			continue
		}
		entries[e.Symbol] = append(entries[e.Symbol], e.Label)
	}
	for _, c := range list {
		src := lines[c.Loc.Path]
		from, to := max(c.Loc.StartLine, 1), min(c.Loc.EndLine, len(src))
		if from > to {
			continue
		}
		recv, name := nameOf(c.Symbol)
		language := ""
		if l, ok := lang.Of(c.Loc.Path); ok {
			language = l.ID
		}
		f := rules.Function{Language: language, Name: name, Recv: recv, Pkg: c.Pkg, Path: c.Loc.Path, Line: c.Loc.Line, EndLine: c.Loc.EndLine, Signature: c.Signature,
			Change: string(c.Change), Test: c.Test, Entries: entries[c.ID], Code: strings.Join(src[from-1:to], "\n"), Uses: []rules.Use{}}
		if f.Entries == nil {
			f.Entries = []string{}
		}
		for _, u := range m.Mentions(c.Loc.Path, from, to) {
			recv, name := nameOf(u.Symbol)
			f.Uses = append(f.Uses, rules.Use{Pkg: u.Symbol.Pkg, Recv: recv, Name: name, Kind: string(u.Symbol.Kind), Line: u.Line})
		}
		out = append(out, f)
	}
	return out, nil
}

func (s *Server) newRuleShop() *workshop.RuleShop {
	return &workshop.RuleShop{Change: s.changeFacts, All: s.allFacts, Drafts: s.d.Store, Review: s.key, By: s.providerName}
}

// aboutRules tells the guide how rules work and what is there already.
func (s *Server) aboutRules(ctx context.Context, id string) string {
	var b strings.Builder
	b.WriteString(rules.Guide())
	own, err := s.ownRules(ctx)
	if err != nil || len(own) == 0 {
		return b.String()
	}
	b.WriteString("\nRules there are already:\n")
	for _, o := range own {
		if o.Rule != nil {
			fmt.Fprintf(&b, "- %s: %s\n", o.Rule.Info().Name, o.Rule.Info().Description)
		}
	}
	for _, o := range own {
		if o.ID == id {
			fmt.Fprintf(&b, "\nThe rule to change has the ID %s; give it to rule_test. Its code:\n```js\n%s\n```\n", id, o.Code)
		}
	}
	return b.String()
}
