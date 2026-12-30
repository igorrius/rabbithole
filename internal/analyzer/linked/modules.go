package linked

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/lsp"
	"github.com/igorrius/rabbithole/internal/syntax"
)

// mods are the entry point modules for the language.
func (a *Analyzer) mods() []entries.Module {
	return slices.DeleteFunc(slices.Clone(a.cfg.Modules), func(m entries.Module) bool { return !m.Info().For(a.lang.ID) })
}

// found is an entry point a module has found; what it runs is not known yet.
type found struct {
	entries.Found
	info entries.Info
	at   entries.Place
	run  analyzer.SymbolID // a handler written in place
}

// detect lets the modules find entry points. A handler written in place, such as
// app.get("/x", (req, res) => …), becomes a declaration of its own, so that the calls
// in it are its calls.
func (a *Analyzer) detect() []found {
	mods := a.mods()
	if len(mods) == 0 {
		return nil
	}
	facts := make([][]entries.Fact, len(mods))
	sources := map[string][]byte{}
	from := newPyModules(a).from
	if a.lang.ID == "rs" {
		from = newRustModules(a).from
	}
	for _, path := range slices.Sorted(maps.Keys(a.Decls.Files)) {
		g, ok := syntax.For(path)
		if !ok || a.Decls.Files[path].Test {
			continue // routes made up for a test are no pages of the application
		}
		src, err := os.ReadFile(filepath.Join(a.root, filepath.FromSlash(path)))
		if err != nil {
			continue
		}
		sources[path] = src
		for i, m := range mods {
			list, err := g.FactsFrom(path, src, m.Interests(), from(path))
			if err == nil {
				facts[i] = append(facts[i], list...)
			}
		}
	}
	var all []found
	for i, m := range mods {
		if len(facts[i]) == 0 {
			continue
		}
		places := map[string]entries.Place{}
		for _, f := range facts[i] {
			places[f.ID] = f.At
		}
		list, err := m.Detect(entries.Facts{Version: entries.Version, Facts: facts[i]})
		if err != nil {
			if a.Status.Failed == nil {
				a.Status.Failed = map[analyzer.EntryKind]string{}
			}
			a.Status.Failed[analyzer.EntryKind(m.Info().ID)] = err.Error()
			continue
		}
		for _, f := range list {
			all = append(all, found{Found: f, info: m.Info(), at: places[f.Fact]})
		}
	}
	for i, f := range all {
		path, off, ok := splitID(f.Run.Value)
		g, known := syntax.For(path)
		if !ok || !known {
			continue
		}
		// The name of a declaration is no function in place; reading the file for each of
		// hundreds of routes takes long.
		if _, line, col, ok := a.placeOf(f.Run.Value); ok && a.Decls.Named(path, line, col) != nil {
			continue
		}
		span, ok := g.FunctionAt(path, sources[path], off)
		if !ok {
			continue
		}
		all[i].run = a.handler(path, span, f.Label)
	}
	return all
}

// handler adds a declaration for a function written in place.
func (a *Analyzer) handler(path string, s syntax.Span, label string) analyzer.SymbolID {
	file := a.Decls.Files[path]
	for _, d := range file.Decls {
		if d.Sym.Kind == analyzer.KindHandler && d.Start == s.Start && d.End == s.End {
			return d.Sym.ID // registered twice
		}
	}
	in := a.top(path)
	if d := a.Decls.Enclosing(path, s.Start); d != nil {
		in = d.Sym.ID
	}
	id := analyzer.SymbolID(string(in) + codeindex.HandlerMark + label)
	for n := 2; a.Decls.Syms[id] != nil; n++ {
		id = analyzer.SymbolID(fmt.Sprintf("%s%s%s~%d", in, codeindex.HandlerMark, label, n))
	}
	d := &codeindex.Decl{Start: s.Start, End: s.End, Sym: analyzer.Symbol{ID: id, Name: label, Pkg: file.Pkg, Kind: analyzer.KindHandler,
		Signature: "handler of " + label, Test: file.Test, Loc: analyzer.Location{Path: path, Line: s.Line, Col: s.Col, StartLine: s.Line, EndLine: s.LastLine}}}
	file.Decls = append(file.Decls, d)
	a.Decls.Syms[id] = d
	return id
}

// resolve asks the server what the entry points run that are no handlers in place.
func (a *Analyzer) resolve(ctx context.Context, c *lsp.Client, all []found) {
	runs := make([]lsp.At, len(all))
	for i, f := range all {
		// A name that is declared there needs no question; some servers do not answer it.
		if path, line, col, ok := a.placeOf(f.Run.Value); ok && f.run == "" {
			if d := a.Decls.Named(path, line, col); d != nil {
				all[i].run = d.Sym.ID
			}
		}
		if all[i].run == "" {
			runs[i] = a.atID(f.Run.Value)
		}
	}
	answers, _ := lsp.Many(ctx, runs, func(ctx context.Context, at lsp.At) ([]lsp.Location, error) {
		if at.Path == "" {
			return nil, nil
		}
		return c.Definition(ctx, at)
	})
	seen := map[analyzer.Entry]bool{}
	py := newPyModules(a)
	inherited := func(d analyzer.SymbolID, name string) analyzer.SymbolID {
		if a.lang.ID == "py" {
			return py.inherited(d, name, 0)
		}
		return a.inherited(ctx, d, name)
	}
	unseen := map[[2]string]bool{} // classes, by the place that names them
	for i, f := range all {
		site := analyzer.Location{Path: f.at.Path, Line: f.at.Line, Col: f.at.Col}
		e := analyzer.Entry{Kind: analyzer.EntryKind(f.info.ID), Tag: f.info.Tag, Label: f.Label, Site: site}
		d := f.run
		if d == "" {
			d = a.runs(answers[i])
		}
		if len(f.Run.Types) > 0 {
			d = a.typeOf(ctx, f.Run.Types)
		}
		if d != "" && f.Run.Method != "" {
			if f.Run.Unless != "" && inherited(d, f.Run.Unless) != "" {
				continue
			}
			d = inherited(d, f.Run.Method)
			if d == "" && f.Run.Optional {
				continue
			}
		}
		if d == "" {
			if class := [2]string{f.Fact, f.Run.Value}; f.Run.Optional && f.Run.Value != "" {
				if unseen[class] {
					continue // it is the class that is missing, not each of its methods
				}
				unseen[class] = true
			}
			a.Status.Unseen = append(a.Status.Unseen, e)
			continue
		}
		e.Symbol = d
		if !seen[e] {
			seen[e] = true
			a.Entries = append(a.Entries, e)
		}
	}
}

// typeOf finds a class of the repository by its qualified names, see entries.Run.Types.
func (a *Analyzer) typeOf(ctx context.Context, names []string) analyzer.SymbolID {
	last := names[len(names)-1]
	var ending []analyzer.SymbolID
	found := map[string]analyzer.SymbolID{}
	for id, d := range a.Decls.Syms {
		if d.Sym.Kind != analyzer.KindType || !slices.ContainsFunc(names, func(n string) bool { return n[strings.LastIndexByte(n, '\\')+1:] == d.Sym.Name }) {
			continue
		}
		src, err := a.source(ctx, d.Sym.Loc.Path)
		if err != nil {
			continue
		}
		full := d.Sym.Name
		if m := namespace.FindSubmatch(src); m != nil {
			full = string(m[1]) + `\` + full
		}
		found[full] = id
		if strings.HasSuffix(`\`+full, `\`+last) {
			ending = append(ending, id)
		}
	}
	for _, n := range names {
		if id, ok := found[n]; ok {
			return id
		}
	}
	if len(ending) == 1 {
		return ending[0]
	}
	return ""
}

var namespace = regexp.MustCompile(`(?m)^[ \t]*(?:<\?php\s+)?namespace\s+([\w\\]+)`)

// inherited returns a method of a type or of what it extends.
func (a *Analyzer) inherited(ctx context.Context, typ analyzer.SymbolID, name string) analyzer.SymbolID {
	for range 5 {
		if d := a.method(typ, name); d != "" {
			return d
		}
		t := a.Decls.Syms[typ]
		if t == nil {
			return ""
		}
		g, ok := syntax.For(t.Sym.Loc.Path)
		if !ok {
			return ""
		}
		src, err := a.source(ctx, t.Sym.Loc.Path)
		if err != nil {
			return ""
		}
		f, err := g.Code(t.Sym.Loc.Path, src)
		if err != nil || f == nil || f.Parents[t.Sym.Name] == "" {
			return ""
		}
		up := a.typeOf(ctx, []string{f.Parents[t.Sym.Name]})
		if up == "" || up == typ {
			return ""
		}
		typ = up
	}
	return ""
}

// method returns a method of a type, by its name, or "".
func (a *Analyzer) method(typ analyzer.SymbolID, name string) analyzer.SymbolID {
	t := a.Decls.Syms[typ]
	if t == nil {
		return ""
	}
	for _, d := range a.Decls.Files[t.Sym.Loc.Path].Decls {
		if d.Sym.Name == t.Sym.Name+"."+name && d.Sym.Kind == analyzer.KindMethod {
			return d.Sym.ID
		}
	}
	return ""
}

// runs returns the declaration the server has led to, if it is one of the repository.
func (a *Analyzer) runs(list []lsp.Location) analyzer.SymbolID {
	for _, l := range list {
		if d := a.declAt(l); d != nil {
			return d.Sym.ID
		}
	}
	return ""
}

// splitID splits an ID of a value, "path:offset".
func splitID(id string) (path string, off int, ok bool) {
	i := strings.LastIndexByte(id, ':')
	if i < 0 {
		return "", 0, false
	}
	// Offsets of files that can be read fit into 32 bits.
	n, err := strconv.ParseUint(id[i+1:], 10, 31)
	return id[:i], int(n), err == nil
}

// placeOf turns an ID of a value into a place of a file.
func (a *Analyzer) placeOf(id string) (path string, line, col int, ok bool) {
	path, off, ok := splitID(id)
	if !ok {
		return "", 0, 0, false
	}
	a.lineOf(path, 1) // reads the file
	v, ok := a.lines.Load(path)
	if !ok {
		return "", 0, 0, false
	}
	for n, text := range v.([]string) {
		if off <= len(text) {
			return path, n + 1, off + 1, true
		}
		off -= len(text) + 1
	}
	return "", 0, 0, false
}

// atID turns an ID of a value into a place to ask about.
func (a *Analyzer) atID(id string) lsp.At {
	path, line, col, ok := a.placeOf(id)
	if !ok {
		return lsp.At{}
	}
	return a.at(path, line, col)
}
