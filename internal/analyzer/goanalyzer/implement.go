package goanalyzer

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/packages"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// candidate is a type that may implement interfaces.
type candidate struct {
	pkg   *packages.Package // where it was met
	named *types.Named
	own   bool // declared in the repository
}

// noteImplementations notes which types implement which interfaces, as the type
// checker sees it. Types of libraries count for interfaces of the repository, and
// only if the code has values of them: a client of the standard library behind an
// interface of one's own is common. It runs after indexNames.
func (a *Analyzer) noteImplementations(pkgs []*packages.Package) {
	dirs := libraryDirs(pkgs)
	var ifaces []candidate
	withMethod := map[string][]candidate{} // by the name of a method
	seen := map[types.Type]bool{}
	add := func(p *packages.Package, t types.Type) {
		if ptr, ok := types.Unalias(t).(*types.Pointer); ok {
			t = ptr.Elem()
		}
		named, ok := types.Unalias(t).(*types.Named)
		if !ok || seen[named] {
			return
		}
		seen[named] = true
		c := candidate{pkg: p, named: named, own: a.owns(p, named.Obj())}
		if it, ok := named.Underlying().(*types.Interface); ok {
			if it.NumMethods() > 0 {
				ifaces = append(ifaces, c)
			}
			return
		}
		for m := range types.NewMethodSet(types.NewPointer(named)).Methods() {
			withMethod[m.Obj().Name()] = append(withMethod[m.Obj().Name()], c)
		}
	}
	for _, p := range pkgs {
		if p.Types == nil || p.TypesInfo == nil {
			continue
		}
		scope := p.Types.Scope()
		for _, name := range scope.Names() {
			if tn, ok := scope.Lookup(name).(*types.TypeName); ok {
				add(p, tn.Type())
			}
		}
		// Types of libraries, and generic ones with their arguments. Files keep the order.
		for _, f := range p.Syntax {
			ast.Inspect(f, func(n ast.Node) bool {
				e, ok := n.(ast.Expr)
				if !ok {
					return true
				}
				switch t := p.TypesInfo.Types[e].Type.(type) {
				case nil:
				case *types.Tuple:
					for v := range t.Variables() {
						add(p, v.Type())
					}
				default:
					add(p, t)
				}
				return true
			})
		}
	}
	for _, i := range ifaces {
		a.noteImplementationsOf(i, withMethod, dirs)
	}
}

func (a *Analyzer) noteImplementationsOf(i candidate, withMethod map[string][]candidate, dirs map[string]string) {
	it := i.named.Underlying().(*types.Interface)
	rarest := withMethod[it.Method(0).Name()]
	for m := range it.Methods() {
		if list := withMethod[m.Name()]; len(list) < len(rarest) {
			rarest = list
		}
	}
	for _, c := range rarest {
		ptr := types.NewPointer(c.named)
		if !i.own && !c.own || !types.Implements(ptr, it) {
			continue
		}
		a.Names.Implement(a.target(i.pkg, i.named.Obj(), dirs), a.target(c.pkg, c.named.Obj(), dirs))
		for m := range it.Methods() {
			obj, _, _ := types.LookupFieldOrMethod(ptr, false, m.Pkg(), m.Name())
			by, ok := obj.(*types.Func)
			if !ok || types.IsInterface(by.Signature().Recv().Type()) {
				continue // an interface embedded in a struct: the method is that of another value
			}
			id := a.target(i.pkg, m, dirs)
			if a.isType(id) {
				continue // of another module: only its interface is known by name
			}
			if to := a.target(c.pkg, by, dirs); !a.isType(to) {
				a.Names.Implement(id, to)
			}
		}
	}
}

func (a *Analyzer) isType(id analyzer.SymbolID) bool {
	d := a.Decls.Syms[id]
	return d != nil && d.Sym.Kind == analyzer.KindType
}

// owns reports whether an object is declared in the repository.
func (a *Analyzer) owns(p *packages.Package, obj types.Object) bool {
	return a.declOf(p.Fset, obj) != nil
}
