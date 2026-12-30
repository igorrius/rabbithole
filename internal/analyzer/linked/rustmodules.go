package linked

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/cargo"
	"github.com/igorrius/rabbithole/internal/syntax"
)

// rustModules follows paths of Rust, such as crate::api::router, as they are written. The
// server could tell where each leads, but routes are read before it has started. Files
// are read when they are needed.
type rustModules struct {
	a     *Analyzer
	files map[string]*syntax.Exports // nil for one that cannot be read
	libs  map[string]string          // the files of the libraries of the repository by name
}

func newRustModules(a *Analyzer) *rustModules {
	m := &rustModules{a: a, files: map[string]*syntax.Exports{}, libs: map[string]string{}}
	seen := map[string]bool{}
	for f := range a.Decls.Files {
		for dir := path.Dir(f); !seen[dir]; dir = path.Dir(dir) {
			seen[dir] = true
			if name, lib := cargo.Library(filepath.Join(a.root, filepath.FromSlash(dir), "Cargo.toml")); name != "" {
				if lib = path.Join(dir, lib); a.Decls.Files[lib] != nil {
					m.libs[name] = lib
				}
			}
		}
	}
	return m
}

// from answers for the paths in a file.
func (m *rustModules) from(file string) syntax.Elsewhere {
	return func(module, name string) (syntax.Made, bool) {
		s := rustSearch{m, map[string]bool{}}
		if module != "" {
			name = module + "::" + name
		}
		return s.find(file, strings.Split(strings.TrimPrefix(name, "::"), "::"))
	}
}

func (m *rustModules) exports(file string) *syntax.Exports {
	if e, ok := m.files[file]; ok {
		return e
	}
	m.files[file] = nil
	g, ok := syntax.For(file)
	if !ok {
		return nil
	}
	src, err := os.ReadFile(filepath.Join(m.a.root, filepath.FromSlash(file)))
	if err != nil {
		return nil
	}
	if e, err := g.Made(file, src, nil); err == nil {
		m.files[file] = &e
	}
	return m.files[file]
}

func (m *rustModules) existing(files ...string) []string {
	return slices.DeleteFunc(files, func(f string) bool { return m.a.Decls.Files[f] == nil })
}

// below is the file of a module declared in another file, "" if there is none.
func (m *rustModules) below(file, name string) string {
	dir := path.Dir(file)
	switch path.Base(file) {
	case "lib.rs", "main.rs", "mod.rs":
	default:
		if path.Base(dir) != "bin" {
			dir = strings.TrimSuffix(file, ".rs")
		}
	}
	for _, f := range m.existing(path.Join(dir, name+".rs"), path.Join(dir, name, "mod.rs")) {
		if f != file {
			return f
		}
	}
	return ""
}

// above are the files that may declare the module of a file: a library and a program may
// share theirs. None for the root of a crate.
func (m *rustModules) above(file string) []string {
	dir := path.Dir(file)
	switch path.Base(file) {
	case "lib.rs", "main.rs":
		return nil
	case "mod.rs":
		dir = path.Dir(dir)
	}
	return m.existing(path.Join(dir, "mod.rs"), path.Join(dir, "lib.rs"), path.Join(dir, "main.rs"), dir+".rs")
}

func (m *rustModules) roots(file string) []string {
	for range 20 {
		up := m.above(file)
		if len(up) == 0 {
			break
		}
		if m.above(up[0]) == nil {
			return up
		}
		file = up[0]
	}
	return []string{file}
}

// rustSearch looks for one path and asks nothing twice, as modules may use each other.
type rustSearch struct {
	*rustModules
	seen map[string]bool
}

// find looks for a path as it is written in a file.
func (s rustSearch) find(file string, segments []string) (syntax.Made, bool) {
	if len(segments) < 2 {
		return s.item(file, segments)
	}
	rest := segments[1:]
	files := []string{file}
	switch first := segments[0]; {
	case first == "crate":
		files = s.roots(file)
	case first == "self":
	case first == "super":
		files = s.above(file)
	case s.below(file, first) == "" && s.libs[first] != "":
		files = []string{s.libs[first]}
	default:
		rest = segments
	}
	for _, f := range files {
		look := s.item
		if rest[0] == "super" {
			look = s.find
		}
		if m, ok := look(f, rest); ok {
			return m, true
		}
	}
	return syntax.Made{}, false
}

// item looks for a path that begins in the module of a file.
func (s rustSearch) item(file string, segments []string) (syntax.Made, bool) {
	name := strings.Join(segments, "::")
	if len(segments) == 0 || s.seen[file+" "+name] || len(s.seen) > 200 {
		return syntax.Made{}, false
	}
	s.seen[file+" "+name] = true
	e := s.exports(file)
	if e == nil {
		return syntax.Made{}, false
	}
	if m, ok := e.Names[name]; ok {
		return m, true
	}
	if len(segments) > 1 {
		if f := s.below(file, segments[0]); f != "" {
			if m, ok := s.item(f, segments[1:]); ok {
				return m, true
			}
		}
	}
	if fn, ok := e.Imports[segments[0]]; ok {
		full := fn.Name
		if fn.Pkg != "" {
			full = fn.Pkg + "::" + fn.Name
		}
		return s.find(file, append(strings.Split(full, "::"), segments[1:]...))
	}
	for _, star := range e.Stars {
		path := strings.Split(star, "::")
		if first := path[0]; first != "crate" && first != "self" && first != "super" && s.libs[first] == "" && s.below(file, first) == "" {
			continue // of a library
		}
		if m, ok := s.find(file, append(path, segments...)); ok {
			return m, true
		}
	}
	return syntax.Made{}, false
}
