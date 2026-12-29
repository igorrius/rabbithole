package linked

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/syntax"
)

// pyModules follows the imports of Python as they are written, for what is asked before
// the server has started, or so often that asking it would take long. Files are read when
// they are needed.
type pyModules struct {
	a     *Analyzer
	files map[string]*syntax.Exports // nil for one that is being read or cannot be
	bases map[analyzer.SymbolID][]analyzer.SymbolID
}

func newPyModules(a *Analyzer) *pyModules {
	return &pyModules{a: a, files: map[string]*syntax.Exports{}, bases: map[analyzer.SymbolID][]analyzer.SymbolID{}}
}

// maxImports is how often a name may be imported by one file from another.
const maxImports = 6

// file is the one a module is in, as seen from another file; "" if it is not in the
// repository.
func (p *pyModules) file(from, module string) string {
	at := func(dir, rel string) string {
		base := path.Join(dir, rel)
		for _, f := range []string{base + ".py", path.Join(base, "__init__.py")} {
			if p.a.Decls.Files[f] != nil {
				return f
			}
		}
		return ""
	}
	rest := strings.TrimLeft(module, ".")
	rel := strings.ReplaceAll(rest, ".", "/")
	dir := path.Dir(from)
	if up := len(module) - len(rest); up > 0 {
		for range up - 1 {
			dir = path.Dir(dir)
		}
		return at(dir, rel)
	}
	// Where the search of Python starts is not written anywhere: at the root, in src/, or
	// in a part of the repository. The outermost directory that has the module is meant.
	var dirs []string
	for ; dir != "."; dir = path.Dir(dir) {
		dirs = append(dirs, dir)
	}
	for _, d := range slices.Backward(append(dirs, ".")) {
		if f := at(d, rel); f != "" {
			return f
		}
	}
	return ""
}

// exports of a file; nil if there is nothing to know.
func (p *pyModules) exports(file string) *syntax.Exports {
	if e, ok := p.files[file]; ok {
		return e
	}
	p.files[file] = nil // files may import each other
	g, ok := syntax.For(file)
	if !ok {
		return nil
	}
	src, err := os.ReadFile(filepath.Join(p.a.root, filepath.FromSlash(file)))
	if err != nil {
		return nil
	}
	if e, err := g.Made(file, src, p.from(file)); err == nil {
		p.files[file] = &e
	}
	return p.files[file]
}

// from answers for what a file imports.
func (p *pyModules) from(file string) syntax.Elsewhere {
	return func(module, name string) (syntax.Made, bool) { return p.made(file, module, name, 0) }
}

func (p *pyModules) made(from, module, name string, depth int) (syntax.Made, bool) {
	if name == "" {
		file := p.file(from, module)
		return syntax.Made{At: file}, file != ""
	}
	if m, ok := p.name(from, module, name, depth); ok {
		return m, true
	}
	// from shop import urls
	file := p.file(from, syntax.Submodule(module, name))
	return syntax.Made{At: file}, file != ""
}

// name finds what a module has made or imported.
func (p *pyModules) name(from, module, name string, depth int) (syntax.Made, bool) {
	file := p.file(from, module)
	if file == "" || depth > maxImports {
		return syntax.Made{}, false
	}
	e := p.exports(file)
	if e == nil {
		return syntax.Made{}, false
	}
	if m, ok := e.Names[name]; ok {
		return m, true
	}
	if fn, ok := e.Imports[name]; ok {
		if fn.Name == "*" {
			return syntax.Made{}, false
		}
		if p.file(file, fn.Pkg) == "" && !strings.HasPrefix(fn.Pkg, ".") { // a library, handed on
			return syntax.Made{Func: fn}, true
		}
		return p.made(file, fn.Pkg, fn.Name, depth+1)
	}
	for _, s := range e.Stars {
		if m, ok := p.made(file, s, name, depth+1); ok {
			return m, true
		}
	}
	return syntax.Made{}, false
}

// class finds a class by its name in a file, "Base" or "views.Base".
func (p *pyModules) class(file, name string, depth int) analyzer.SymbolID {
	if depth > maxImports {
		return ""
	}
	e := p.exports(file)
	if e == nil {
		return ""
	}
	if object, rest, dotted := strings.Cut(name, "."); dotted {
		fn, ok := e.Imports[object]
		if !ok {
			return ""
		}
		module := fn.Pkg
		if fn.Name != "*" { // from shop import views
			module = strings.TrimSuffix(fn.Pkg, ".") + "." + fn.Name
			if strings.Trim(fn.Pkg, ".") == "" {
				module = fn.Pkg + fn.Name
			}
		} else if strings.HasPrefix(fn.Pkg, object+".") { // import shop.views, then shop.views.Base
			full := object + "." + rest
			i := strings.LastIndexByte(full, '.')
			module, rest = full[:i], full[i+1:]
		}
		if f := p.file(file, module); f != "" {
			return p.class(f, rest, depth+1)
		}
		return ""
	}
	for _, d := range p.a.Decls.Files[file].Decls {
		if d.Sym.Name == name && d.Sym.Kind == analyzer.KindType {
			return d.Sym.ID
		}
	}
	if fn, ok := e.Imports[name]; ok && fn.Name != "*" {
		if f := p.file(file, fn.Pkg); f != "" {
			return p.class(f, fn.Name, depth+1)
		}
		return ""
	}
	for _, s := range e.Stars {
		if f := p.file(file, s); f != "" {
			if id := p.class(f, name, depth+1); id != "" {
				return id
			}
		}
	}
	return ""
}

// inherited finds a method of a class or of those it is made from, in the order in which
// Python asks them, as long as no class is a base twice.
func (p *pyModules) inherited(typ analyzer.SymbolID, name string, depth int) analyzer.SymbolID {
	if id := p.a.method(typ, name); id != "" || depth > maxImports {
		return id
	}
	bases, ok := p.bases[typ]
	if t := p.a.Decls.Syms[typ]; !ok && t != nil {
		if e := p.exports(t.Sym.Loc.Path); e != nil {
			for _, b := range e.Bases[t.Sym.Name] {
				if id := p.class(t.Sym.Loc.Path, b, 0); id != "" && id != typ {
					bases = append(bases, id)
				}
			}
		}
		p.bases[typ] = bases
	}
	for _, b := range bases {
		if id := p.inherited(b, name, depth+1); id != "" {
			return id
		}
	}
	return ""
}
