// Package several joins the analyzers of the languages of a review into one. A
// question goes to the language of the file or symbol it is about.
package several

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/lang"
)

// Part is the analyzer of one language.
type Part struct {
	Language lang.Language
	analyzer.Analyzer
}

// Analyzer asks its parts. The first one answers for symbols without a language.
type Analyzer struct {
	all   []Part
	parts []Part // those the change touches
	ready []Part // those that have loaded
}

// New returns an analyzer for all of the parts, see Touched.
func New(parts ...Part) *Analyzer { return &Analyzer{all: parts, parts: parts} }

// Touched leaves only the languages of the changed files.
func (a *Analyzer) Touched(files []diffparse.FileDiff) {
	a.parts = slices.DeleteFunc(slices.Clone(a.all), func(p Part) bool {
		return !slices.ContainsFunc(files, func(f diffparse.FileDiff) bool { return p.Language.Has(f.Path()) })
	})
}

// Load reads all languages at once. It fails only if none of them could be read.
func (a *Analyzer) Load(ctx context.Context, src analyzer.Source, progress func(analyzer.Progress)) (analyzer.Status, error) {
	type result struct {
		st  analyzer.Status
		err error
	}
	results := make([]result, len(a.parts))
	var wg sync.WaitGroup
	for i, p := range a.parts {
		say := func(analyzer.Progress) {}
		if i == a.slowest() {
			say = progress // two counters at once would jump back and forth
		}
		wg.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					results[i].err = fmt.Errorf("analyzer crashed: %v", r)
				}
			}()
			results[i].st, results[i].err = p.Load(ctx, src, say)
		})
	}
	wg.Wait()

	out := analyzer.Status{Mode: analyzer.ModeStructure, Problems: []analyzer.Problem{}}
	var deep, shallow analyzer.Mode
	deepest := 0
	for _, p := range a.parts {
		deepest = max(deepest, p.Language.Level)
	}
	var errs []error
	a.ready = nil
	for i, p := range a.parts {
		st, err := results[i].st, results[i].err
		ls := analyzer.LanguageStatus{ID: p.Language.ID, Mode: st.Mode}
		if err != nil {
			ls.Mode, ls.Error = "", err.Error()
			errs = append(errs, err)
			out.Languages = append(out.Languages, ls)
			out.Problems = append(out.Problems, analyzer.Problem{Package: p.Language.Name, Message: err.Error()})
			if p.Language.Level >= deepest {
				deep = worse(deep, analyzer.ModeAST)
			}
			continue
		}
		a.ready = append(a.ready, p)
		out.Languages = append(out.Languages, ls)
		out.Problems = append(out.Problems, st.Problems...)
		out.Unseen = append(out.Unseen, st.Unseen...)
		out.Cached = out.Cached || st.Cached
		for kind, text := range st.Failed {
			if out.Failed == nil {
				out.Failed = map[analyzer.EntryKind]string{}
			}
			out.Failed[kind] = text
		}
		if p.Language.Level >= deepest {
			deep = worse(deep, st.Mode)
		} else {
			shallow = worse(shallow, st.Mode)
		}
	}
	// What is known of the language that is analyzed in depth tells most; that some
	// calls of a shallower one could not be followed is said for that language.
	out.Mode = cmp.Or(deep, shallow, out.Mode)
	if len(a.ready) == 0 && len(errs) > 0 {
		return out, errors.Join(errs...)
	}
	return out, nil
}

// slowest is the part whose progress is worth watching: the one that knows most.
func (a *Analyzer) slowest() int {
	best := 0
	for i, p := range a.parts {
		if p.Language.Level > a.parts[best].Language.Level {
			best = i
		}
	}
	return best
}

// worse returns the mode of two languages together. One of which only the structure
// is known says nothing about how well the others were read.
func worse(x, y analyzer.Mode) analyzer.Mode {
	order := []analyzer.Mode{"", analyzer.ModeStructure, analyzer.ModeFull, analyzer.ModePartial, analyzer.ModeAST}
	return order[max(slices.Index(order, x), slices.Index(order, y), 0)]
}

func (a *Analyzer) ofPath(path string) analyzer.Analyzer {
	for _, p := range a.ready {
		if p.Language.Has(path) {
			return p.Analyzer
		}
	}
	return nil
}

func (a *Analyzer) ofSymbol(id analyzer.SymbolID) analyzer.Analyzer {
	l := lang.OfSymbol(string(id))
	for _, p := range a.ready {
		if p.Language.ID == l.ID {
			return p.Analyzer
		}
	}
	return nil
}

// ChangedSymbols returns those of all languages by place.
func (a *Analyzer) ChangedSymbols(ctx context.Context, files []diffparse.FileDiff) ([]analyzer.ChangedSymbol, error) {
	var out []analyzer.ChangedSymbol
	for _, p := range a.ready {
		list, err := p.ChangedSymbols(ctx, files)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.Language.Name, err)
		}
		out = append(out, list...)
	}
	if len(a.ready) > 1 {
		slices.SortStableFunc(out, func(x, y analyzer.ChangedSymbol) int {
			return cmp.Or(strings.Compare(x.Loc.Path, y.Loc.Path), cmp.Compare(x.Loc.Line, y.Loc.Line))
		})
	}
	return out, nil
}

// Symbol returns a declaration by ID.
func (a *Analyzer) Symbol(id analyzer.SymbolID) (analyzer.Symbol, bool) {
	if p := a.ofSymbol(id); p != nil {
		return p.Symbol(id)
	}
	return analyzer.Symbol{}, false
}

// At returns the innermost declaration or handler around a line.
func (a *Analyzer) At(path string, line int) (analyzer.Symbol, bool) {
	if p := a.ofPath(path); p != nil {
		return p.At(path, line)
	}
	return analyzer.Symbol{}, false
}

// Find returns the closest matches of all languages.
func (a *Analyzer) Find(query string, limit int) []analyzer.Symbol {
	var out []analyzer.Symbol
	for _, p := range a.ready {
		out = append(out, p.Find(query, limit)...)
	}
	codeindex.SortMatches(out, query)
	return out[:min(limit, len(out))]
}

// Resolve asks the language of near first. Without an answer there, all others.
func (a *Analyzer) Resolve(name string, near analyzer.SymbolID) []analyzer.Symbol {
	first := a.ofSymbol(near)
	if near != "" && first != nil {
		if out := first.Resolve(name, near); len(out) > 0 {
			return out
		}
	}
	var out []analyzer.Symbol
	for _, p := range a.ready {
		if near == "" || p.Analyzer != first {
			out = append(out, p.Resolve(name, "")...)
		}
	}
	return out
}

// Fragments works before Load, too.
func (a *Analyzer) Fragments(path string, src []byte, from, to analyzer.Place) []analyzer.Fragment {
	for _, p := range a.all {
		if p.Language.Has(path) {
			return p.Fragments(path, src, from, to)
		}
	}
	return nil
}

// Declared works before Load, too.
func (a *Analyzer) Declared(path string, src []byte, line int) (analyzer.Declared, bool) {
	for _, p := range a.all {
		if p.Language.Has(path) {
			return p.Declared(path, src, line)
		}
	}
	return analyzer.Declared{}, false
}

// EntryPoints returns those of all languages.
func (a *Analyzer) EntryPoints() []analyzer.Entry {
	if len(a.ready) == 1 {
		return a.ready[0].EntryPoints()
	}
	var out []analyzer.Entry
	for _, p := range a.ready {
		out = append(out, p.EntryPoints()...)
	}
	return out
}

// Callers returns incoming edges.
func (a *Analyzer) Callers(id analyzer.SymbolID) []analyzer.Edge {
	if p := a.ofSymbol(id); p != nil {
		return p.Callers(id)
	}
	return nil
}

// Callees returns outgoing edges.
func (a *Analyzer) Callees(id analyzer.SymbolID) []analyzer.Edge {
	if p := a.ofSymbol(id); p != nil {
		return p.Callees(id)
	}
	return nil
}

// TypeUses returns the types a type declaration mentions.
func (a *Analyzer) TypeUses(id analyzer.SymbolID) []analyzer.Edge {
	if p := a.ofSymbol(id); p != nil {
		return p.TypeUses(id)
	}
	return nil
}

// Definition resolves a name in a file.
func (a *Analyzer) Definition(path string, line, col int) (analyzer.Symbol, bool) {
	if p := a.ofPath(path); p != nil {
		return p.Definition(path, line, col)
	}
	return analyzer.Symbol{}, false
}

// Library returns the file behind a library path.
func (a *Analyzer) Library(path string) (string, bool) {
	for _, p := range a.ready {
		if file, ok := p.Library(path); ok {
			return file, true
		}
	}
	return "", false
}

// Occurrences returns the places that name the same thing.
func (a *Analyzer) Occurrences(path string, line, col int) []analyzer.Span {
	if p := a.ofPath(path); p != nil {
		return p.Occurrences(path, line, col)
	}
	return nil
}

// Similar returns functions of the same language that look alike.
func (a *Analyzer) Similar(id analyzer.SymbolID, limit int) []analyzer.Similar {
	if p := a.ofSymbol(id); p != nil {
		return p.Similar(id, limit)
	}
	return nil
}

// References returns uses of a symbol.
func (a *Analyzer) References(id analyzer.SymbolID, limit int) ([]analyzer.Location, int) {
	if p := a.ofSymbol(id); p != nil {
		return p.References(id, limit)
	}
	return nil, 0
}
