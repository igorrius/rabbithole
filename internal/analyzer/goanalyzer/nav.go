package goanalyzer

import (
	"fmt"
	"go/ast"
	"go/types"
	"path/filepath"
	"sort"

	"golang.org/x/tools/go/packages"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
)

func (a *Analyzer) indexNames(pkgs []*packages.Package) {
	dirs := libraryDirs(pkgs)
	for _, p := range pkgs {
		if p.TypesInfo == nil {
			continue
		}
		for _, f := range p.Syntax {
			file, _ := a.position(p.Fset, f.Package)
			if file == "" {
				continue
			}
			if _, done := a.Names.Idents[file]; done {
				continue // the same file in a test variant
			}
			list := []codeindex.Ident{}
			ast.Inspect(f, func(n ast.Node) bool {
				id, ok := n.(*ast.Ident)
				if !ok {
					return true
				}
				obj, use := p.TypesInfo.Uses[id], true
				if obj == nil {
					obj, use = p.TypesInfo.Defs[id], false
				}
				if obj == nil {
					return true
				}
				target := a.target(p, obj, dirs)
				if real := aliased(obj); real != nil {
					if to := a.target(p, real, dirs); to != target {
						a.Names.Aliases[target] = to
					}
				}
				pos := p.Fset.PositionFor(id.Pos(), false)
				list = append(list, codeindex.Ident{Line: pos.Line, Col: pos.Column, End: pos.Column + len(id.Name), Use: use, Target: target})
				if use {
					a.Names.Refs[target] = append(a.Names.Refs[target], analyzer.Location{Path: file, Line: pos.Line, Col: pos.Column})
				}
				return true
			})
			sort.SliceStable(list, func(i, j int) bool {
				if list[i].Line != list[j].Line {
					return list[i].Line < list[j].Line
				}
				return list[i].Col < list[j].Col
			})
			a.Names.Idents[file] = list
		}
	}
}

// target returns the ID of an object, recording symbols the declaration index does not have.
func (a *Analyzer) target(p *packages.Package, obj types.Object, dirs map[string]string) analyzer.SymbolID {
	switch o := obj.(type) {
	case *types.Func:
		obj = o.Origin()
	case *types.Var:
		obj = o.Origin()
	}
	qualifier := func(q *types.Package) string { return q.Name() }
	file, pos := a.position(p.Fset, obj.Pos())
	if file == "" {
		if d := a.declNamed(obj); d != nil {
			return d.Sym.ID
		}
		id := analyzer.SymbolID(obj.Name())
		if v, ok := obj.(*types.Var); ok && v.IsField() {
			at := p.Fset.Position(obj.Pos()) // a type of the package may have the same name
			id = analyzer.SymbolID(fmt.Sprintf("%s:%d:%s", at.Filename, at.Line, obj.Name()))
		} else if f, ok := obj.(*types.Func); ok {
			id = analyzer.SymbolID(f.FullName())
		} else if obj.Pkg() != nil {
			id = analyzer.SymbolID(obj.Pkg().Path() + "." + obj.Name())
		}
		if known, ok := a.Names.Extra[id]; ok {
			id = known.ID // one string for all uses
		} else {
			s := analyzer.Symbol{ID: id, Name: obj.Name(), Signature: types.ObjectString(obj, qualifier), Kind: kindOf(obj), Loc: analyzer.Location{External: true}}
			if obj.Pkg() != nil {
				s.Pkg = obj.Pkg().Path()
			}
			if dir, ok := dirs[filepath.Dir(pos.Filename)]; ok && pos.IsValid() {
				s.Loc.Path = analyzer.LibraryPrefix + dir + "/" + filepath.Base(pos.Filename)
				s.Loc.Line, s.Loc.Col, s.Loc.StartLine, s.Loc.EndLine = pos.Line, pos.Column, pos.Line, pos.Line
				a.Names.Libs[s.Loc.Path] = pos.Filename
			}
			a.Names.Extra[id] = s
		}
		return id
	}
	if d := a.Decls.Named(file, pos.Line, pos.Column); d != nil {
		return d.Sym.ID
	}
	id := analyzer.SymbolID(fmt.Sprintf("%s:%d:%s", file, pos.Line, obj.Name()))
	if known, ok := a.Names.Extra[id]; ok {
		id = known.ID
	} else {
		s := analyzer.Symbol{ID: id, Name: obj.Name(), Signature: types.ObjectString(obj, qualifier), Kind: kindOf(obj),
			Loc: analyzer.Location{Path: file, Line: pos.Line, Col: pos.Column, StartLine: pos.Line, EndLine: pos.Line}}
		if f := a.Decls.Files[file]; f != nil {
			s.Pkg = f.Pkg
		}
		if o, ok := obj.(*types.PkgName); ok {
			s.Pkg, s.Signature = o.Imported().Path(), fmt.Sprintf("import %q", o.Imported().Path())
			if o.Name() != o.Imported().Name() {
				s.Signature = fmt.Sprintf("import %s %q", o.Name(), o.Imported().Path())
			}
		}
		a.Names.Extra[id] = s
	}
	return id
}

// aliased returns the named type behind a type alias, or nil.
func aliased(obj types.Object) types.Object {
	tn, ok := obj.(*types.TypeName)
	if !ok || !tn.IsAlias() {
		return nil
	}
	switch t := types.Unalias(tn.Type()).(type) {
	case *types.Named:
		return t.Origin().Obj()
	case *types.Basic:
		return types.Universe.Lookup(t.Name()) // nil for unsafe.Pointer
	}
	return nil
}

func kindOf(obj types.Object) analyzer.Kind {
	global := obj.Pkg() == nil || obj.Parent() == obj.Pkg().Scope()
	switch o := obj.(type) {
	case *types.PkgName:
		return analyzer.KindPackage
	case *types.Func:
		if o.Signature().Recv() != nil {
			return analyzer.KindMethod
		}
		return analyzer.KindFunc
	case *types.Var:
		if o.IsField() {
			return analyzer.KindField
		}
		if global {
			return analyzer.KindVar
		}
	case *types.Const:
		if global {
			return analyzer.KindConst
		}
	case *types.TypeName:
		if global {
			return analyzer.KindType
		}
	}
	return analyzer.KindLocal
}
