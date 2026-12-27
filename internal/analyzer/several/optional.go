package several

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
)

// What only some languages can do. The others are left out.

// Outline works before Load, too, and in all languages.
func (a *Analyzer) Outline(path string, src []byte) []analyzer.Symbol {
	for _, p := range a.all {
		if o, ok := p.Analyzer.(analyzer.Outlining); ok && p.Language.Has(path) {
			return o.Outline(path, src)
		}
	}
	return nil
}

// Close lets the parts end what they keep running, such as a language server.
func (a *Analyzer) Close() {
	for _, p := range a.all {
		if c, ok := p.Analyzer.(interface{ Close() }); ok {
			c.Close()
		}
	}
}

// Keep lets the parts save their results.
func (a *Analyzer) Keep(ctx context.Context) {
	var wg sync.WaitGroup
	for _, p := range a.ready {
		if k, ok := p.Analyzer.(analyzer.Keeper); ok {
			wg.Go(func() { k.Keep(ctx) })
		}
	}
	wg.Wait()
}

// MarkerKinds returns those of all parts, also of languages the change does not touch:
// one can turn them off in the settings.
func (a *Analyzer) MarkerKinds() []analyzer.MarkerKind {
	var out []analyzer.MarkerKind
	for _, p := range a.all {
		if m, ok := p.Analyzer.(analyzer.Marking); ok {
			for _, k := range m.MarkerKinds() {
				if !slices.ContainsFunc(out, func(o analyzer.MarkerKind) bool { return o.ID == k.ID }) {
					out = append(out, k)
				}
			}
		}
	}
	return out
}

// Markers returns what the languages have found, by place.
func (a *Analyzer) Markers(ctx context.Context, files []diffparse.FileDiff, changed []analyzer.ChangedSymbol) ([]analyzer.Marker, error) {
	var out []analyzer.Marker
	for _, p := range a.ready {
		m, ok := p.Analyzer.(analyzer.Marking)
		if !ok {
			continue
		}
		list, err := m.Markers(ctx, files, a.of(p, changed))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.Language.Name, err)
		}
		out = append(out, list...)
	}
	if len(a.ready) > 1 {
		slices.SortStableFunc(out, func(x, y analyzer.Marker) int {
			return cmp.Or(strings.Compare(x.Path, y.Path), cmp.Compare(x.Line, y.Line))
		})
	}
	return out, nil
}

// of returns the symbols of one part.
func (a *Analyzer) of(p Part, changed []analyzer.ChangedSymbol) []analyzer.ChangedSymbol {
	return slices.DeleteFunc(slices.Clone(changed), func(c analyzer.ChangedSymbol) bool { return a.ofSymbol(c.ID) != p.Analyzer })
}

// Measures tells how much there is to the changed declarations.
func (a *Analyzer) Measures(changed []analyzer.ChangedSymbol) map[analyzer.SymbolID]analyzer.Measure {
	out := map[analyzer.SymbolID]analyzer.Measure{}
	for _, p := range a.ready {
		if m, ok := p.Analyzer.(analyzer.Measuring); ok {
			maps.Copy(out, m.Measures(a.of(p, changed)))
		}
	}
	return out
}

// Effects returns what a function does outside of the program.
func (a *Analyzer) Effects(id analyzer.SymbolID) []analyzer.Effect {
	if r, ok := a.ofSymbol(id).(analyzer.Reaching); ok {
		return r.Effects(id)
	}
	return nil
}

// Traces reports whether one of the languages can.
func (a *Analyzer) Traces() bool {
	return slices.ContainsFunc(a.ready, func(p Part) bool {
		t, ok := p.Analyzer.(analyzer.Tracing)
		return ok && t.Traces()
	})
}

// Flows returns those of all languages.
func (a *Analyzer) Flows() []analyzer.Flow {
	var out []analyzer.Flow
	for _, p := range a.ready {
		if t, ok := p.Analyzer.(analyzer.Tracing); ok {
			out = append(out, t.Flows()...)
		}
	}
	return out
}

// Mentions returns what lines of a file mention.
func (a *Analyzer) Mentions(path string, from, to int) []analyzer.Use {
	if m, ok := a.ofPath(path).(analyzer.Mentioning); ok {
		return m.Mentions(path, from, to)
	}
	return nil
}

// Functions returns those of all languages.
func (a *Analyzer) Functions() []analyzer.Symbol {
	var out []analyzer.Symbol
	for _, p := range a.ready {
		if m, ok := p.Analyzer.(analyzer.Mentioning); ok {
			out = append(out, m.Functions()...)
		}
	}
	return out
}

// Probe tries entry point modules on the language that has them.
func (a *Analyzer) Probe(ctx context.Context, src analyzer.Source) (analyzer.Probe, error) {
	for _, p := range a.all {
		if m, ok := p.Analyzer.(analyzer.Prober); ok {
			return m.Probe(ctx, src)
		}
	}
	return nil, errors.New("no language of this change has entry point modules")
}

// Implementations asks the language of the symbol.
func (a *Analyzer) Implementations(id analyzer.SymbolID) ([]analyzer.Symbol, error) {
	if f, ok := a.ofSymbol(id).(analyzer.Fulfilling); ok {
		return f.Implementations(id)
	}
	return nil, errors.New("nothing is known of this code")
}

// Implemented asks the language of the file.
func (a *Analyzer) Implemented(path string) []analyzer.Implemented {
	if f, ok := a.ofPath(path).(analyzer.Fulfilling); ok {
		return f.Implemented(path)
	}
	return nil
}

// Implements asks the language of the file.
func (a *Analyzer) Implements(path string) []analyzer.Implements {
	if m, ok := a.ofPath(path).(analyzer.Implementing); ok {
		return m.Implements(path)
	}
	return []analyzer.Implements{}
}
