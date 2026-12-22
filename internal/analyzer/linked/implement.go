package linked

import (
	"context"
	"errors"
	"fmt"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/lsp"
)

// Implementations asks the server what implements an interface or a method of one.
func (a *Analyzer) Implementations(id analyzer.SymbolID) ([]analyzer.Symbol, error) {
	s, ok := a.Symbol(id)
	if !ok || s.Loc.External {
		return nil, errors.New("this is not code of the repository")
	}
	c := a.ask()
	if c == nil {
		return nil, fmt.Errorf("the language server of %s does not run", a.lang.Name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()
	list, err := c.Implementations(ctx, a.at(s.Loc.Path, s.Loc.Line, s.Loc.Col))
	if err != nil {
		return nil, fmt.Errorf("the language server of %s does not tell: %w", a.lang.Name, err)
	}
	var out []analyzer.Symbol
	seen := map[analyzer.SymbolID]bool{s.ID: true} // some servers name the asked one too
	for _, l := range list {
		if by, ok := a.symbolAt(l); ok && !seen[by.ID] && (by.Loc.Path != s.Loc.Path || by.Loc.Line != s.Loc.Line) {
			seen[by.ID] = true
			out = append(out, by)
		}
	}
	codeindex.SortImplementations(out)
	return out, nil
}

// note keeps for the page that a method of an interface has implementations.
func (a *Analyzer) note(m lsp.Location, impls []lsp.Location) {
	s, ok := a.symbolAt(m)
	if !ok {
		return
	}
	for _, l := range impls {
		if by := a.declAt(l); by != nil && by.Sym.ID != s.ID {
			a.Names.Implement(s.ID, by.Sym.ID)
			if a.Decls.Syms[s.ID] == nil {
				a.Names.Extra[s.ID] = s // saved with the index
			}
		}
	}
}

// noteTypes does the same for the interfaces the methods belong to.
func (a *Analyzer) noteTypes(ctx context.Context, c *lsp.Client, methods []lsp.Location) error {
	var types []*codeindex.Decl
	var places []lsp.At
	seen := map[*codeindex.Decl]bool{}
	for _, m := range methods {
		if d := a.typeAround(m); d != nil && !seen[d] {
			seen[d] = true
			types = append(types, d)
			places = append(places, a.at(d.Sym.Loc.Path, d.Sym.Loc.Line, d.Sym.Loc.Col))
		}
	}
	answers, err := lsp.Many(ctx, places, c.Implementations)
	if err != nil && (ctx.Err() != nil || !c.Alive()) {
		return err
	}
	for i, d := range types {
		for _, l := range answers[i] {
			if by := a.declAt(l); by != nil && by.Sym.Kind == analyzer.KindType {
				a.Names.Implement(d.Sym.ID, by.Sym.ID)
			}
		}
	}
	return nil
}
