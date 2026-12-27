package linked

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/inputs"
	"github.com/igorrius/rabbithole/internal/syntax"
)

// Traces reports whether Flows can tell anything: the language has to be known well
// enough, and the calls have to be there.
func (a *Analyzer) Traces() bool {
	return inputs.Knows(a.lang.ID) && a.Status.Mode != analyzer.ModeStructure
}

// trace follows what requests bring into SQL. When it fails, only that is missing.
func (a *Analyzer) trace(ctx context.Context) (flows []analyzer.Flow, err error) {
	defer func() {
		if r := recover(); r != nil {
			flows, err = nil, fmt.Errorf("the way of what users send could not be followed: %v", r)
		}
	}()
	c := &code{Analyzer: a, ctx: ctx, files: map[string]*inputs.File{}, calls: map[analyzer.Location][]analyzer.SymbolID{}}
	follower := inputs.New(a.lang.ID, c)
	if follower == nil {
		return nil, nil
	}
	for _, list := range a.Out {
		for _, e := range list {
			c.calls[e.Site] = append(c.calls[e.Site], e.To)
		}
	}
	for _, d := range a.Decls.Syms {
		if d.Sym.Kind == analyzer.KindType {
			c.types = append(c.types, d)
		}
	}
	slices.SortFunc(c.types, func(x, y *codeindex.Decl) int { return strings.Compare(string(x.Sym.ID), string(y.Sym.ID)) })
	done := map[analyzer.SymbolID]bool{}
	for _, e := range a.Entries {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		if e.Kind == analyzer.EntryTest || e.Kind == analyzer.EntryMain || done[e.Symbol] {
			continue
		}
		done[e.Symbol] = true
		fn := c.function(e.Symbol)
		if fn == nil {
			continue
		}
		for _, f := range follower.Follow(fn, c.ruled(e, fn)) {
			out := analyzer.Flow{Entry: e.Symbol, Value: f.Name, Kind: f.Kind, Text: f.Text, SQL: f.SQL, Ruled: f.Ruled, InPath: f.InPath, Checks: []analyzer.Check{}}
			for _, p := range f.Steps {
				if s, ok := c.spot(p); ok && (len(out.Steps) == 0 || out.Steps[len(out.Steps)-1] != s) {
					out.Steps = append(out.Steps, s)
				}
			}
			for _, k := range f.Checks {
				if s, ok := c.spot(k.Pos); ok {
					if x := (analyzer.Check{Spot: s, Text: k.Text, Weak: k.Weak}); !slices.Contains(out.Checks, x) {
						out.Checks = append(out.Checks, x)
					}
				}
			}
			if len(out.Steps) > 0 {
				flows = append(flows, out)
			}
		}
	}
	return flows, nil
}

// code answers questions about the repository; files are read when they are needed.
type code struct {
	*Analyzer
	ctx   context.Context
	files map[string]*inputs.File
	calls map[analyzer.Location][]analyzer.SymbolID // by their place
	types []*codeindex.Decl
}

func (c *code) file(path string) *inputs.File {
	f, ok := c.files[path]
	if ok {
		return f
	}
	if g, known := syntax.For(path); known {
		if src, err := c.source(c.ctx, path); err == nil {
			f, _ = g.Code(path, src) //nolint:errcheck // what cannot be read leads nowhere
		}
	}
	c.files[path] = f
	return f
}

// function returns the code of a declaration.
func (c *code) function(id analyzer.SymbolID) *inputs.Func {
	d := c.Decls.Syms[id]
	if d == nil || d.Sym.Kind == analyzer.KindType {
		return nil
	}
	f := c.file(d.Sym.Loc.Path)
	if f == nil {
		return nil
	}
	for _, fn := range f.Funcs {
		if d.Start <= fn.Start && fn.End <= d.End {
			return fn
		}
	}
	// One that is written within another, such as a route in a function.
	return inside(f, d.Start, d.End)
}

func inside(f *inputs.File, start, end int) *inputs.Func {
	var find func(n *inputs.Node) *inputs.Func
	find = func(n *inputs.Node) *inputs.Func {
		if n == nil {
			return nil
		}
		if n.Fn != nil {
			if start <= n.Fn.Start && n.Fn.End <= end {
				return n.Fn
			}
			if n.Fn.Start <= start && end <= n.Fn.End {
				return find(n.Fn.Body)
			}
			return nil
		}
		for _, x := range n.X {
			if fn := find(x); fn != nil {
				return fn
			}
		}
		return nil
	}
	for _, fn := range f.Funcs {
		if fn.Start <= start && end <= fn.End {
			return find(fn.Body)
		}
	}
	return nil
}

// Callees returns what a call leads to.
func (c *code) Callees(path string, line, col int) []*inputs.Func {
	var out []*inputs.Func
	for _, id := range c.calls[analyzer.Location{Path: path, Line: line, Col: col}] {
		if fn := c.function(id); fn != nil && !slices.Contains(out, fn) {
			out = append(out, fn)
		}
	}
	return out
}

// class finds the types of a name.
func (c *code) class(name string) []*codeindex.Decl {
	var out []*codeindex.Decl
	for _, d := range c.types {
		if lastName(d.Sym.Name) == name {
			out = append(out, d)
		}
	}
	return out
}

// Parent returns what a class extends.
func (c *code) Parent(class string) (string, bool) {
	for _, d := range c.class(class) {
		if f := c.file(d.Sym.Loc.Path); f != nil && f.Parents[class] != "" {
			return f.Parents[class], true
		}
	}
	return "", false
}

// Method returns a method of a class, also of one it extends.
func (c *code) Method(class, name string) *inputs.Func {
	for range 5 {
		for _, d := range c.class(class) {
			if fn := c.function(d.Sym.ID + analyzer.SymbolID("."+name)); fn != nil {
				return fn
			}
		}
		up, ok := c.Parent(class)
		if !ok || up == class {
			return nil
		}
		class = up
	}
	return nil
}

// Global returns a constant of a file, or that of a class wherever it is.
func (c *code) Global(path, name string) *inputs.Node {
	if f := c.file(path); f != nil && f.Globals[name] != nil {
		return f.Globals[name]
	}
	class, _, ok := strings.Cut(name, "::")
	if !ok {
		return nil
	}
	for _, d := range c.class(class) {
		if f := c.file(d.Sym.Loc.Path); f != nil && f.Globals[name] != nil {
			return f.Globals[name]
		}
	}
	return nil
}

func (c *code) spot(p inputs.Pos) (analyzer.Spot, bool) {
	d := c.Decls.Enclosing(p.Path, p.Off)
	if d == nil {
		return analyzer.Spot{}, false
	}
	return analyzer.Spot{Symbol: d.Sym.ID, Path: p.Path, Line: p.Line}, true
}

var (
	validates = regexp.MustCompile(`(?i)valid|schema|sanitiz|celebrate|\b(body|check|param|query)\(`)
	quoted    = regexp.MustCompile("'[^']*'|\"[^\"]*\"|`[^`]*`")
)

const maxRoute = 2000 // bytes of what stands before a handler

// ruled reports whether the route has something before its handler that says what is
// allowed, as in app.post("/orders", validate(order), save).
func (c *code) ruled(e analyzer.Entry, fn *inputs.Func) bool {
	if c.lang.ID != "ts" {
		return false
	}
	src, err := c.source(c.ctx, e.Site.Path)
	if err != nil {
		return false
	}
	from := 0
	for range e.Site.Line - 1 {
		i := strings.IndexByte(string(src[from:]), '\n')
		if i < 0 {
			return false
		}
		from += i + 1
	}
	from = min(from+max(e.Site.Col-1, 0), len(src))
	to := min(from+maxRoute, len(src))
	if fn.Path == e.Site.Path && fn.Start >= from {
		to = min(to, fn.Start)
	}
	text := quoted.ReplaceAllString(string(src[from:to]), "")
	if i := strings.IndexByte(text, ';'); i >= 0 {
		text = text[:i]
	}
	return validates.MatchString(text)
}
