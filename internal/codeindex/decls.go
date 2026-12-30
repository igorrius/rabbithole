package codeindex

import (
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// Module is a part of the repository with a name of its own, such as a Go module;
// Dir is repo-relative ("." for the root).
type Module struct{ Dir, Path string }

// Decl is a declaration with its byte span, doc comment included.
type Decl struct {
	Sym        analyzer.Symbol
	Start, End int
	Features   []uint32 // of functions, see Features
	Facts      []Fact
	// Exported: its name may be used outside of its package. Public: also by code
	// outside of the repository.
	Exported, Public bool
}

// HandlerMark separates the ID of the declaration a handler is written in from the
// name of the handler.
const HandlerMark = "$"

// File is what one file declares.
type File struct {
	Pkg   string
	Test  bool
	Decls []*Decl // in source order; handlers follow

	offsets, lines atomic.Pointer[spans]
}

// Symbols returns the declarations without what else is known of them.
func (f *File) Symbols() []analyzer.Symbol {
	out := make([]analyzer.Symbol, len(f.Decls))
	for i, d := range f.Decls {
		out[i] = d.Sym
	}
	return out
}

// Decls holds the declarations of one commit, built from syntax only.
type Decls struct {
	Mods  []Module // deepest first
	Files map[string]*File
	Syms  map[analyzer.SymbolID]*Decl
}

// Add puts a file into the index. A name may be declared more than once, such as once
// per platform; the first one wins, see Prefer.
func (ix *Decls) Add(p string, f *File) {
	ix.Files[p] = f
	for _, d := range f.Decls {
		if _, dup := ix.Syms[d.Sym.ID]; !dup {
			ix.Syms[d.Sym.ID] = d
		}
	}
}

// NewDecls returns an empty index of declarations.
func NewDecls(mods []Module) *Decls {
	mods = append([]Module(nil), mods...)
	sort.SliceStable(mods, func(i, j int) bool { return len(mods[i].Dir) > len(mods[j].Dir) })
	return &Decls{Mods: mods, Files: map[string]*File{}, Syms: map[analyzer.SymbolID]*Decl{}}
}

// PkgPath is the import path of the package in repo-relative dir. Without a
// module the directory itself is used.
func (ix *Decls) PkgPath(dir string) string {
	for _, m := range ix.Mods {
		if m.Dir == "." {
			return path.Join(m.Path, dir)
		}
		if dir == m.Dir || strings.HasPrefix(dir, m.Dir+"/") {
			return path.Join(m.Path, strings.TrimPrefix(dir, m.Dir))
		}
	}
	return dir
}

// Enclosing returns the innermost declaration around a byte offset.
func (ix *Decls) Enclosing(p string, off int) *Decl {
	f := ix.Files[p]
	if f == nil {
		return nil
	}
	return f.innermost(f.byOffset(), off, func(d *Decl) bool { return d.Start <= off && off < d.End })
}

// innermost returns the shortest declaration around a place that fits, the first of equal ones.
func (f *File) innermost(s *spans, place int, fits func(*Decl) bool) *Decl {
	best := -1
	s.around(place, func(i int) {
		d := f.Decls[i]
		if !fits(d) {
			return
		}
		if best >= 0 {
			if size, least := d.End-d.Start, f.Decls[best].End-f.Decls[best].Start; size > least || size == least && i > best {
				return
			}
		}
		best = i
	})
	if best < 0 {
		return nil
	}
	return f.Decls[best]
}

// Prefer makes IDs point to declarations in the given files. A name declared once
// per platform then means the one that was type-checked.
func (ix *Decls) Prefer(files map[string]bool) {
	for p := range files {
		if f := ix.Files[p]; f != nil {
			for _, d := range f.Decls {
				if !files[ix.Syms[d.Sym.ID].Sym.Loc.Path] {
					ix.Syms[d.Sym.ID] = d
				}
			}
		}
	}
}

// In returns the declaration of id in a particular file.
func (ix *Decls) In(p string, id analyzer.SymbolID) *Decl {
	if f := ix.Files[p]; f != nil {
		for _, d := range f.Decls {
			if d.Sym.ID == id {
				return d
			}
		}
	}
	return nil
}

// HandlerAt returns the innermost handler literal that covers all lines from..to.
func (ix *Decls) HandlerAt(p string, from, to int) *Decl {
	f := ix.Files[p]
	if f == nil {
		return nil
	}
	return f.innermost(f.byLine(), from, func(d *Decl) bool {
		return d.Sym.Kind == analyzer.KindHandler && d.Sym.Loc.StartLine <= from && to <= d.Sym.Loc.EndLine
	})
}

// AtLine returns what a change of the line changes: the innermost handler, or
// the declarations that cover the line.
func (ix *Decls) AtLine(p string, line int) []*Decl {
	if h := ix.HandlerAt(p, line, line); h != nil {
		return []*Decl{h}
	}
	f := ix.Files[p]
	if f == nil {
		return nil
	}
	var around []int
	f.byLine().around(line, func(i int) { around = append(around, i) })
	slices.Sort(around)
	var out []*Decl
	for _, i := range around {
		if d := f.Decls[i]; d.Sym.Loc.StartLine <= line && line <= d.Sym.Loc.EndLine {
			// A method says more than the class it is written in.
			out = slices.DeleteFunc(out, func(o *Decl) bool { return o.holds(d) })
			out = append(out, d)
		}
	}
	return out
}

// holds reports whether another declaration is a part of this one.
func (d *Decl) holds(o *Decl) bool {
	return d.Start <= o.Start && o.End <= d.End && o.End-o.Start < d.End-d.Start
}

// Named returns the declaration whose name is at the given position.
func (ix *Decls) Named(file string, line, col int) *Decl {
	f := ix.Files[file]
	if f == nil {
		return nil
	}
	i := sort.Search(len(f.Decls), func(i int) bool {
		d := f.Decls[i]
		return d.Sym.Kind == analyzer.KindHandler || d.Sym.Loc.Line > line || (d.Sym.Loc.Line == line && d.Sym.Loc.Col >= col)
	})
	if i < len(f.Decls) && f.Decls[i].Sym.Kind != analyzer.KindHandler && f.Decls[i].Sym.Loc.Line == line && f.Decls[i].Sym.Loc.Col == col {
		return f.Decls[i]
	}
	return nil
}

// Fact is something known about a declaration that its signature does not tell.
type Fact struct {
	Kind, Text string
	Line       int
}

// Kinds of facts. All are optional: what a language does not say is not judged.
const (
	// What other code can rely on, see Contract.
	FactParam   = "param"   // "name type", or "name? type" if calls may leave it out
	FactKeyword = "keyword" // a parameter calls may give by its name; "**" takes any
	FactResult  = "result"  // type
	FactError   = "error"   // a named error it returns
	FactNil     = "nil"     // it returns nil and no error; the text is how the language calls it
	FactStop    = "stop"    // it ends more than itself, such as the program: "panic"
	FactName    = "name"    // "json id": a field in a format

	FactInterface = "iface"    // a method that some interface asks for, so its callers may be out of sight
	FactBranches  = "branches" // how many a function has
	FactTouch     = "touch"    // a sensitive subject, in words for people
	FactAsync     = "async"    // it returns a promise, which its callers may forget to wait for
	FactEntry     = "entry"    // something outside of the code runs it: "test" or "main"
	FactStandard  = "std"      // of a type: "interface\nmethods" of one everyone knows, such as error
)

// FactsOf returns the facts of one kind.
func (d *Decl) FactsOf(kind string) []Fact {
	var out []Fact
	for _, f := range d.Facts {
		if f.Kind == kind {
			out = append(out, f)
		}
	}
	return out
}

// Texts returns the texts of facts.
func Texts(facts []Fact) []string {
	var out []string
	for _, f := range facts {
		out = append(out, f.Text)
	}
	return out
}

func (d *Decl) branches() int {
	for _, f := range d.FactsOf(FactBranches) {
		if n, err := strconv.Atoi(f.Text); err == nil {
			return n
		}
	}
	return 0
}
