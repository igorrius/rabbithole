package linked

import (
	"cmp"
	"context"
	"fmt"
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
	for _, f := range base.Changed {
		m.findings(f.NewPath)
	}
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

// findings are what the syntax of a file tells on added lines.
func (m *marking) findings(path string) {
	g, ok := syntax.For(path)
	if !ok || m.Decls.Files[path] == nil {
		return
	}
	src := m.read(path)
	if src == nil {
		return
	}
	found, err := g.Findings(path, src)
	if err != nil {
		return
	}
	for _, f := range found {
		switch {
		case !m.added[path][f.Line]:
		case f.Kind == "floating":
			if to := m.asyncCall(path, f.Line, f.Col); to != nil {
				m.add(codeindex.ErrorsKind, path, f.Line, nil, "%s returns a promise that nothing waits for: what it throws is lost, and what follows may run before it ends", to.Sym.Name)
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

var checksSomething = regexp.MustCompile(`\b(expect|assert)|\bthrow\b`)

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
	m.out = append(m.out, m.Contract(m.base.Decls, m.changed, written)...)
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
			m.add(codeindex.ContractKind, now.Sym.Loc.Path, now.Sym.Loc.Line, places, "%s returns a promise now, and old calls do not wait for it", now.Sym.Name)
		}
	}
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
