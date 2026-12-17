package linked

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/syntax"
)

// The kinds are those of Go: in the panel they are the same subject.
var kinds = []analyzer.MarkerKind{
	{ID: "errors", Name: "Errors", About: "Errors that are thrown away, replaced by nil or skipped, and a panic that is swallowed. A comment on the line or above it counts as an explanation."},
	{ID: "resources", Name: "Resources", About: "Answers, rows and files that are never closed, a context that is never cancelled, HTTP clients and servers without a timeout."},
}

// MarkerKinds lists what Markers can find.
func (a *Analyzer) MarkerKinds() []analyzer.MarkerKind { return kinds }

// Markers finds, in the lines a change adds, promises nothing waits for and effects
// that are never undone. Without the server the first is not known.
func (a *Analyzer) Markers(ctx context.Context, files []diffparse.FileDiff, changed []analyzer.ChangedSymbol) ([]analyzer.Marker, error) {
	added := codeindex.LinesOf(files)
	var out []analyzer.Marker
	for _, path := range slices.Sorted(maps.Keys(added)) {
		g, ok := syntax.For(path)
		if !ok || a.Decls.Files[path] == nil || a.src == nil {
			continue
		}
		src, err := a.source(ctx, path)
		if err != nil {
			continue
		}
		found, err := g.Findings(path, src)
		if err != nil {
			continue
		}
		for _, f := range found {
			if !added[path][f.Line] {
				continue
			}
			switch f.Kind {
			case "cleanup":
				out = append(out, analyzer.Marker{Kind: "resources", Path: path, Line: f.Line, Text: f.Text})
			case "floating":
				if to := a.asyncCall(path, f.Line, f.Col); to != nil {
					out = append(out, analyzer.Marker{Kind: "errors", Path: path, Line: f.Line,
						Text: fmt.Sprintf("%s returns a promise that nothing waits for: what it throws is lost, and what follows may run before it ends", to.Sym.Name)})
				}
			}
		}
	}
	slices.SortStableFunc(out, func(x, y analyzer.Marker) int {
		return cmp.Or(cmp.Compare(x.Path, y.Path), cmp.Compare(x.Line, y.Line))
	})
	return out, nil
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

// source reads a file of the head commit.
func (a *Analyzer) source(ctx context.Context, path string) ([]byte, error) {
	if a.root != "" && filepath.IsLocal(filepath.FromSlash(path)) {
		if b, err := os.ReadFile(filepath.Join(a.root, filepath.FromSlash(path))); err == nil {
			return b, nil
		}
	}
	files, err := a.src.Files(ctx, func(p string) bool { return p == path })
	if err != nil {
		return nil, err
	}
	b, ok := files[path]
	if !ok {
		return nil, fmt.Errorf("%s is not in the commit", path)
	}
	return b, nil
}
