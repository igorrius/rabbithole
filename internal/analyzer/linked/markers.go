package linked

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/analyzer/structure"
	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/gone"
	"github.com/igorrius/rabbithole/internal/inputs"
	"github.com/igorrius/rabbithole/internal/parallel"
	"github.com/igorrius/rabbithole/internal/syntax"
)

// MarkerKinds lists what Markers can find, in the order people see them. The kinds are
// those of Go: in the panel they are the same subject.
func (a *Analyzer) MarkerKinds() []analyzer.MarkerKind {
	kinds := []analyzer.MarkerKind{codeindex.ContractKind, codeindex.GoneKind, codeindex.NeighborsKind, codeindex.ErrorsKind, codeindex.ResourcesKind,
		codeindex.ConcurrencyKind, codeindex.UnusedKind, codeindex.TestsKind, codeindex.HardcodedKind}
	if inputs.Knows(a.lang.ID) {
		kinds = append(kinds, codeindex.InputKind)
	}
	return kinds
}

// marking finds the markers of one change.
type marking struct {
	*Analyzer
	ctx     context.Context
	changed []analyzer.ChangedSymbol
	added   codeindex.AddedLines
	base    structure.Before
	sources map[string][]byte // of the head commit, by path
	out     []analyzer.Marker
}

// Markers finds what is worth a look in a change. What needs calls is left out without
// the server; the rest is known from the syntax.
func (a *Analyzer) Markers(ctx context.Context, files []diffparse.FileDiff, changed []analyzer.ChangedSymbol) ([]analyzer.Marker, error) {
	if a.code == nil {
		return nil, nil
	}
	base, err := a.Before(ctx, files)
	if err != nil {
		return nil, err
	}
	m := &marking{Analyzer: a, ctx: ctx, changed: changed, added: codeindex.LinesOf(base.Changed), base: base, sources: map[string][]byte{}}
	dead, err := m.unused()
	if err != nil {
		return nil, err
	}
	m.findings()
	m.gone()
	m.contract()
	m.neighbors(dead)
	m.out = append(m.out, m.InputMarkers(m.added)...)
	slices.SortStableFunc(m.out, func(x, y analyzer.Marker) int {
		return cmp.Or(cmp.Compare(x.Path, y.Path), cmp.Compare(x.Line, y.Line))
	})
	return m.out, nil
}

func (m *marking) add(kind analyzer.MarkerKind, path string, line int, places []analyzer.Edge, format string, args ...any) {
	m.out = append(m.out, analyzer.Marker{Kind: kind.ID, Path: path, Line: line, Text: fmt.Sprintf(format, args...), Places: places})
}

// findings are what the syntax of the changed files tells on added lines.
func (m *marking) findings() {
	var paths []string
	for _, f := range m.base.Changed {
		if m.Decls.Files[f.NewPath] != nil {
			paths = append(paths, f.NewPath)
		}
	}
	m.readAll(paths)
	paths = paths[:0]
	for _, f := range m.base.Changed {
		if m.Decls.Files[f.NewPath] != nil && m.read(f.NewPath) != nil {
			paths = append(paths, f.NewPath)
		}
	}
	found := make([][]syntax.Finding, len(paths))
	parallel.Each(m.ctx, len(paths), func(i int) {
		if g, ok := syntax.For(paths[i]); ok {
			found[i], _ = g.Findings(paths[i], m.sources[paths[i]]) // nothing is said of a file that cannot be read
		}
	})
	for i, path := range paths {
		m.worth(path, found[i])
	}
}

// worth keeps the findings on added lines that the rest of the code does not explain.
func (m *marking) worth(path string, found []syntax.Finding) {
	for _, f := range found {
		switch {
		case !m.added[path][f.Line]:
		case f.Kind == "floating":
			if to := m.asyncCall(path, f.Line, f.Col); to != nil {
				m.add(codeindex.ErrorsKind, path, f.Line, nil, m.lang.Async.Dropped, to.Sym.Name)
			}
		case f.Helped && m.helped(path, f.Line), f.Unless != "" && m.declares(f.Unless):
		default:
			m.out = append(m.out, analyzer.Marker{Kind: f.Kind, Path: path, Line: f.Line, Text: f.Text})
		}
	}
}

// declares reports whether the repository has a type of a name.
func (m *marking) declares(name string) bool {
	for _, d := range m.Decls.Syms {
		if d.Sym.Kind == analyzer.KindType && lastName(d.Sym.Name) == name {
			return true
		}
	}
	return false
}

var checksSomething = regexp.MustCompile(`\b(expect|assert)|\b(throw|raise)\b`)

// helped reports whether a test calls something that may check for it. Without calls
// that is not known, so it may.
func (m *marking) helped(path string, line int) bool {
	if m.Status.Mode == analyzer.ModeStructure {
		return true
	}
	for _, d := range m.Decls.AtLine(path, line) {
		for _, e := range m.Out[d.Sym.ID] {
			if to := m.Decls.Syms[e.To]; to != nil && (to.Sym.Test || checksSomething.MatchString(m.textOf(to))) {
				return true
			}
		}
	}
	return false
}

// textOf is the source of a declaration.
func (m *marking) textOf(d *codeindex.Decl) string {
	src := m.read(d.Sym.Loc.Path)
	if d.Start < 0 || d.End > len(src) || d.Start > d.End {
		return ""
	}
	return string(src[d.Start:d.End])
}

// gone finds protection that is not there any more. It needs the sources only.
func (m *marking) gone() {
	var files []diffparse.FileDiff
	for _, f := range m.base.Changed {
		if g, ok := syntax.For(f.Path()); ok && g.Protected() {
			files = append(files, f)
		}
	}
	for _, f := range gone.Find(files, m.base.Sources, func(path, as string, src []byte) []*gone.Function {
		g, _ := syntax.For(as)
		return g.Protection(path, as, src)
	}) {
		m.add(codeindex.GoneKind, f.Path, f.Line, nil, "%s", f.Text)
	}
}

// contract compares what changed functions promise with how they are still used.
func (m *marking) contract() {
	if m.Status.Mode == analyzer.ModeStructure {
		return
	}
	// The place of a call is its name, but the change may have written its arguments only.
	written := codeindex.AddedLines{}
	for path, lines := range m.added {
		all := map[int]bool{}
		for l := range lines {
			all[l] = true
		}
		if g, ok := syntax.For(path); ok && len(lines) > 0 {
			for _, l := range g.Touched(path, m.read(path), lines) {
				all[l] = true
			}
		}
		written[path] = all
	}
	all := m.changed
	m.changed = slices.DeleteFunc(slices.Clone(all), func(c analyzer.ChangedSymbol) bool { return overloaded(m.base.Decls, m.Decls, c.ID) })
	defer func() { m.changed = all }()
	m.out = append(m.out, m.named(written)...)
	for _, c := range m.changed {
		old, now := m.base.Decls.Syms[c.ID], m.Decls.Syms[c.ID]
		if c.Change != analyzer.Modified || c.Test || old == nil || now == nil || len(old.FactsOf(codeindex.FactAsync)) > 0 || len(now.FactsOf(codeindex.FactAsync)) == 0 {
			continue
		}
		places := slices.DeleteFunc(m.LeftAsTheyWere(c.ID, written), func(e analyzer.Edge) bool {
			g, ok := syntax.For(e.Site.Path)
			return !ok || !g.Unwaited(e.Site.Path, m.read(e.Site.Path), e.Site.Line, e.Site.Col)
		})
		if len(places) > 0 {
			m.add(codeindex.ContractKind, now.Sym.Loc.Path, now.Sym.Loc.Line, places, m.lang.Async.Now, now.Sym.Name)
		}
	}
}

// overloaded reports whether a function only seems to have other parameters: functions of
// one name are told apart by their order in the file, and one with the old ones is there.
func overloaded(base, head *codeindex.Decls, id analyzer.SymbolID) bool {
	old, now := base.Syms[id], head.Syms[id]
	if old == nil || now == nil || head.Files[now.Sym.Loc.Path] == nil {
		return false
	}
	want := codeindex.Texts(old.FactsOf(codeindex.FactParam))
	return !slices.Equal(want, codeindex.Texts(now.FactsOf(codeindex.FactParam))) &&
		slices.ContainsFunc(head.Files[now.Sym.Loc.Path].Decls, func(d *codeindex.Decl) bool {
			return d != now && d.Sym.Name == now.Sym.Name && slices.Equal(want, codeindex.Texts(d.FactsOf(codeindex.FactParam)))
		})
}

// named are the markers of Contract, seen with the names calls give to parameters where a
// language has that: another order does no harm to such a call, but another name does.
func (m *marking) named(written codeindex.AddedLines) []analyzer.Marker {
	given := func(e analyzer.Edge) (syntax.Given, bool) {
		g, ok := syntax.For(e.Site.Path)
		if !ok {
			return syntax.Given{}, false
		}
		return g.Given(e.Site.Path, m.read(e.Site.Path), e.Site.Line, e.Site.Col)
	}
	var out []analyzer.Marker
	retyped := map[string]bool{}
	for _, c := range m.changed {
		old, now := m.base.Decls.Syms[c.ID], m.Decls.Syms[c.ID]
		if m.lang.Strict && old != nil && now != nil && len(old.FactsOf(codeindex.FactParam)) == len(now.FactsOf(codeindex.FactParam)) {
			retyped[fmt.Sprint(now.Sym.Loc.Path, now.Sym.Loc.Line)] = true
		}
	}
	told := map[string]bool{} // places of functions with another signature
	for _, x := range m.Contract(m.base.Decls, m.changed, written) {
		if strings.HasPrefix(x.Text, codeindex.OtherOrder) {
			x.Places = slices.DeleteFunc(x.Places, func(e analyzer.Edge) bool {
				c, ok := given(e)
				return ok && c.All && c.Positional < 2
			})
			if len(x.Places) == 0 {
				continue
			}
		}
		if strings.HasPrefix(x.Text, codeindex.OtherSignature) && retyped[fmt.Sprint(x.Path, x.Line)] {
			continue
		}
		if strings.HasPrefix(x.Text, codeindex.OtherOrder) || strings.HasPrefix(x.Text, codeindex.OtherSignature) {
			told[fmt.Sprint(x.Path, x.Line)] = true
		}
		out = append(out, x)
	}
	for _, c := range m.changed {
		old, now := m.base.Decls.Syms[c.ID], m.Decls.Syms[c.ID]
		if c.Change != analyzer.Modified || c.Test || old == nil || now == nil || told[fmt.Sprint(now.Sym.Loc.Path, now.Sym.Loc.Line)] {
			continue
		}
		names := codeindex.Texts(now.FactsOf(codeindex.FactKeyword))
		if slices.Contains(names, "**") {
			continue
		}
		lost := slices.DeleteFunc(codeindex.Texts(old.FactsOf(codeindex.FactKeyword)), func(n string) bool { return n == "**" || slices.Contains(names, n) })
		var used []string
		places := slices.DeleteFunc(m.LeftAsTheyWere(c.ID, written), func(e analyzer.Edge) bool {
			call, _ := given(e)
			keeps := false
			for _, n := range call.Names {
				if slices.Contains(lost, n) {
					keeps = true
					if !slices.Contains(used, n) {
						used = append(used, n)
					}
				}
			}
			return !keeps
		})
		if len(places) > 0 {
			out = append(out, analyzer.Marker{Kind: codeindex.ContractKind.ID, Path: now.Sym.Loc.Path, Line: now.Sym.Loc.Line, Places: places,
				Text: fmt.Sprintf("%s has no parameter %s any more, and old calls still give it by that name", now.Sym.Name, strings.Join(used, ", "))})
		}
	}
	return out
}

// neighbors finds steps that similar code takes. Not every call is known, so a step the
// code names in any way counts as taken. Components are left out: what one page shows is
// no reason for another to show it.
func (m *marking) neighbors(dead map[analyzer.SymbolID]bool) {
	if m.Status.Mode == analyzer.ModeStructure {
		return
	}
	for _, x := range m.UnlikeNeighbors(m.changed) {
		if len(x.Places) == 0 {
			continue
		}
		step, _ := m.Symbol(x.Places[0].To)
		var code *codeindex.Decl
		for _, d := range m.Decls.AtLine(x.Path, x.Line) {
			if d.Sym.Loc.Line == x.Line {
				code = d
			}
		}
		if code != nil && !dead[code.Sym.ID] && !component(code) && !strings.Contains(m.textOf(code), lastName(step.Name)) {
			m.out = append(m.out, x)
		}
	}
}

func component(d *codeindex.Decl) bool {
	name := lastName(d.Sym.Name)
	return d.Sym.Kind == analyzer.KindFunc && name != "" && unicode.IsUpper([]rune(name)[0])
}

// asyncCall returns the async function a call at a place leads to, if the graph knows it.
func (a *Analyzer) asyncCall(path string, line, col int) *codeindex.Decl {
	from := a.top(path)
	if d := a.Decls.AtLine(path, line); len(d) > 0 {
		from = d[0].Sym.ID
	}
	for _, e := range a.Out[from] {
		if e.Site.Path == path && e.Site.Line == line && e.Site.Col == col {
			if d := a.Decls.Syms[e.To]; d != nil && len(d.FactsOf(codeindex.FactAsync)) > 0 {
				return d
			}
		}
	}
	return nil
}

// read returns a file of the head commit, or nil.
func (m *marking) read(path string) []byte {
	src, ok := m.sources[path]
	if !ok {
		src, _ = m.source(m.ctx, path) //nolint:errcheck // nothing is said of a file that cannot be read
		m.sources[path] = src
	}
	return src
}

// readAll reads many files at once: asking for each starts git every time.
func (m *marking) readAll(paths []string) {
	wanted := map[string]bool{}
	for _, p := range paths {
		if _, ok := m.sources[p]; !ok {
			wanted[p] = true
		}
	}
	if len(wanted) == 0 {
		return
	}
	files, err := m.code.Files(m.ctx, func(p string) bool { return wanted[p] })
	if err != nil {
		return // then each is tried on its own
	}
	maps.Copy(m.sources, files)
}

// source reads a file of the head commit.
func (a *Analyzer) source(ctx context.Context, path string) ([]byte, error) {
	if a.root != "" && filepath.IsLocal(filepath.FromSlash(path)) {
		if b, err := os.ReadFile(filepath.Join(a.root, filepath.FromSlash(path))); err == nil {
			return b, nil
		}
	}
	files, err := a.code.Files(ctx, func(p string) bool { return p == path })
	if err != nil {
		return nil, err
	}
	b, ok := files[path]
	if !ok {
		return nil, fmt.Errorf("%s is not in the commit", path)
	}
	return b, nil
}

func lastName(name string) string { return name[strings.LastIndexByte(name, '.')+1:] }
