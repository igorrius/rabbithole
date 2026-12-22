package linked

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/lsp"
)

// Navigation asks the server while the review is open: answers for all names of
// all files would take longer than the rest of the analysis.

const (
	askTimeout = 15 * time.Second
	// idleAfter stops a server nobody has asked for a while; it starts again when needed.
	idleAfter = 10 * time.Minute
)

// ask returns a running server, or nil.
func (a *Analyzer) ask() *lsp.Client {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.src == nil {
		return nil // closed, or no program
	}
	a.used = time.Now()
	if a.client != nil && a.client.Alive() {
		return a.client
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*askTimeout)
	defer cancel()
	if a.root == "" && a.export(ctx) != nil { // the index was saved by an earlier run
		return nil
	}
	c, err := a.start(ctx)
	if err != nil {
		return nil
	}
	a.client = c
	return c
}

func (a *Analyzer) idle() {
	for {
		time.Sleep(time.Minute)
		a.mu.Lock()
		if a.src == nil {
			a.mu.Unlock()
			return
		}
		if a.client != nil && time.Since(a.used) > idleAfter {
			a.client.Close()
			a.client = nil
		}
		a.mu.Unlock()
	}
}

// Close stops the server and removes the exported commit.
func (a *Analyzer) Close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.client != nil {
		a.client.Close()
		a.client = nil
	}
	if a.root != "" {
		os.RemoveAll(a.root)
		os.RemoveAll(a.home())
		a.root = ""
	}
	a.src = nil
}

// Definition asks the server what the name at a place stands for.
func (a *Analyzer) Definition(path string, line, col int) (analyzer.Symbol, bool) {
	if !filepath.IsLocal(filepath.FromSlash(path)) {
		return analyzer.Symbol{}, false
	}
	c := a.ask()
	if c == nil {
		return analyzer.Symbol{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()
	list, err := c.Definition(ctx, a.at(path, line, col))
	if err != nil || len(list) == 0 {
		return analyzer.Symbol{}, false
	}
	return a.symbolAt(list[0])
}

// symbolAt is what a location names: a declaration, or a name of its own.
func (a *Analyzer) symbolAt(l lsp.Location) (analyzer.Symbol, bool) {
	path, ok := a.relative(l.Path)
	if !ok {
		return analyzer.Symbol{}, false // libraries cannot be shown yet
	}
	if d := a.declAt(l); d != nil {
		return d.Sym, true
	}
	line, col := a.place(path, l.Range.Start)
	_, end := a.place(path, l.Range.End)
	text := ""
	if s := a.lineOf(path, line); col-1 < len(s) && end-1 <= len(s) && col < end {
		text = s[col-1 : end-1]
	}
	id := analyzer.SymbolID(fmt.Sprintf("%s:%s#:%d:%d", a.lang.ID, path, line, col))
	sym := analyzer.Symbol{ID: id, Name: text, Kind: analyzer.KindLocal, Signature: text, Loc: analyzer.Location{Path: path, Line: line, Col: col, StartLine: line, EndLine: line}}
	if f := a.Decls.Files[path]; f != nil {
		sym.Pkg = f.Pkg
	}
	a.extra.Store(id, sym)
	return sym, true
}

// Symbol returns a declaration, or a name the server has led to.
func (a *Analyzer) Symbol(id analyzer.SymbolID) (analyzer.Symbol, bool) {
	if s, ok := a.Index.Symbol(id); ok {
		return s, true
	}
	if s, ok := a.extra.Load(id); ok {
		return s.(analyzer.Symbol), true
	}
	return analyzer.Symbol{}, false
}

// Occurrences are the places of the file that name the same.
func (a *Analyzer) Occurrences(path string, line, col int) []analyzer.Span {
	if !filepath.IsLocal(filepath.FromSlash(path)) {
		return nil
	}
	c := a.ask()
	if c == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()
	list, err := c.Highlights(ctx, a.at(path, line, col))
	if err != nil {
		return nil
	}
	out := make([]analyzer.Span, 0, len(list))
	for _, r := range list {
		l, from := a.place(path, r.Start)
		_, to := a.place(path, r.End)
		out = append(out, analyzer.Span{Line: l, Col: from, End: to})
	}
	return out
}

// References asks the server where a declaration is used.
func (a *Analyzer) References(id analyzer.SymbolID, limit int) ([]analyzer.Location, int) {
	s, ok := a.Symbol(id)
	c := a.ask()
	if !ok || c == nil || s.Loc.External {
		return nil, 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()
	list, err := c.References(ctx, a.at(s.Loc.Path, s.Loc.Line, s.Loc.Col))
	if err != nil {
		return nil, 0
	}
	var out []analyzer.Location
	for _, l := range list {
		path, ok := a.relative(l.Path)
		if !ok {
			continue
		}
		line, col := a.place(path, l.Range.Start)
		out = append(out, analyzer.Location{Path: path, Line: line, Col: col})
	}
	return out[:min(limit, len(out))], len(out)
}

// Mentions lists the functions of the repository that lines of a file call: the
// server is not asked about every name.
func (a *Analyzer) Mentions(path string, from, to int) []analyzer.Use {
	var out []analyzer.Use
	file := a.Decls.Files[path]
	if file == nil {
		return nil
	}
	seen := map[analyzer.SymbolID]bool{}
	for _, d := range file.Decls {
		if seen[d.Sym.ID] || d.Sym.Loc.EndLine < from || d.Sym.Loc.StartLine > to {
			continue
		}
		seen[d.Sym.ID] = true
		for _, e := range a.Out[d.Sym.ID] {
			if e.Site.Path == path && from <= e.Site.Line && e.Site.Line <= to {
				if s, ok := a.Symbol(e.To); ok {
					out = append(out, analyzer.Use{Symbol: s, Line: e.Site.Line})
				}
			}
		}
	}
	slices.SortStableFunc(out, func(x, y analyzer.Use) int { return x.Line - y.Line })
	return out
}
