package goanalyzer

import (
	"fmt"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
)

// noteInterfaces marks methods that code outside the repository may call through an interface.
func (a *Analyzer) noteInterfaces(loads [][]*packages.Package) {
	// Package errors asks for these without a named interface.
	asked := map[string]bool{"Error": true, "Is": true, "As": true, "Unwrap": true, "Timeout": true, "Temporary": true}
	for _, pkgs := range loads {
		packages.Visit(pkgs, nil, func(p *packages.Package) {
			if p.Types == nil {
				return
			}
			scope := p.Types.Scope()
			for _, n := range scope.Names() {
				if i, ok := scope.Lookup(n).Type().Underlying().(*types.Interface); ok {
					for m := range i.Methods() {
						asked[m.Name()] = true
					}
				}
			}
		})
	}
	for _, d := range a.Decls.Syms {
		if _, method, ok := strings.Cut(d.Sym.Name, "."); ok && d.Sym.Kind == analyzer.KindMethod && asked[method] {
			d.Facts = append(d.Facts, codeindex.Fact{Kind: codeindex.FactInterface})
		}
	}
}

// loneInterfaces finds interfaces of the repository with one implementation, next to
// them, and no other one in tests.
func (a *Analyzer) loneInterfaces(loads [][]*packages.Package) []codeindex.Found {
	impls := map[*codeindex.Decl]map[*codeindex.Decl]bool{}
	for _, pkgs := range loads {
		var ifaces []*types.Named
		withMethod := map[string][]*types.Named{} // other types, by the name of a method
		for _, p := range pkgs {
			if p.Types == nil {
				continue
			}
			scope := p.Types.Scope()
			for _, n := range scope.Names() {
				tn, ok := scope.Lookup(n).(*types.TypeName)
				if !ok || tn.IsAlias() {
					continue
				}
				named, ok := tn.Type().(*types.Named)
				if !ok || named.TypeParams().Len() > 0 {
					continue
				}
				if i, ok := named.Underlying().(*types.Interface); !ok {
					for m := range types.NewMethodSet(types.NewPointer(named)).Methods() {
						withMethod[m.Obj().Name()] = append(withMethod[m.Obj().Name()], named)
					}
				} else if i.NumMethods() > 0 && i.IsMethodSet() {
					ifaces = append(ifaces, named)
				}
			}
		}
		if len(pkgs) == 0 {
			continue
		}
		fset := pkgs[0].Fset
		for _, i := range ifaces {
			d := a.declOf(fset, i.Obj())
			if d == nil {
				continue
			}
			if impls[d] == nil {
				impls[d] = map[*codeindex.Decl]bool{}
			}
			it := i.Underlying().(*types.Interface)
			rarest := withMethod[it.Method(0).Name()]
			for m := range it.Methods() {
				if list := withMethod[m.Name()]; len(list) < len(rarest) {
					rarest = list
				}
			}
			for _, t := range rarest {
				if types.Implements(types.NewPointer(t), it) {
					if x := a.declOf(fset, t.Obj()); x != nil {
						impls[d][x] = true
					}
				}
			}
		}
	}
	var out []codeindex.Found
	for i, all := range impls {
		if len(all) != 1 || i.Sym.Test || i.Public || a.notes[i.Sym.Loc.Path].generated {
			continue // others may implement a public one
		}
		for only := range all {
			// One in another package may be there to keep the packages apart.
			if !only.Sym.Test && only.Sym.Pkg == i.Sym.Pkg {
				out = append(out, codeindex.Found{Kind: "unused", Path: i.Sym.Loc.Path, Line: i.Sym.Loc.Line, Text: fmt.Sprintf("%s"+loneText+"%s, and tests have no other: is the interface needed yet?", i.Sym.Name, only.Sym.Name)})
			}
		}
	}
	return out
}

// loneText is what is said about an interface with one implementation, after its name.
const loneText = " has one implementation, "
