package goanalyzer

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// A function can change what it promises while the code that relies on it stays as
// it was. To notice that, facts about declarations are compared with the base.

var contractKind = analyzer.MarkerKind{ID: "contract", Name: "Contract",
	About: "A changed function that promises something else now, with the places that still use it as before: another signature, parameters in another order, a new nil or panic, an error that is gone. Also names in JSON and other formats."}

// fact is something other code can rely on.
type fact struct {
	kind, text string
	line       int
}

const (
	factParam  = "param"  // "name type"
	factResult = "result" // type
	factError  = "error"  // a named error it returns
	factNil    = "nil"    // it returns nil and no error
	factStop   = "stop"   // it ends the goroutine or the program
	factName   = "name"   // "json id": a field in a format
)

func (b *declBuilder) line(p token.Pos) int { return b.fset.PositionFor(p, false).Line }

var namedError = regexp.MustCompile(`^(Err[A-Z]\w*|EOF)$`)

func (b *declBuilder) funcFacts(d *ast.FuncDecl) []fact {
	var out []fact
	list := func(kind string, l *ast.FieldList, named bool) (types []ast.Expr) {
		if l == nil {
			return nil
		}
		for _, f := range l.List {
			for i := range max(len(f.Names), 1) {
				text := b.text(f.Type.Pos(), f.Type.End())
				if named {
					name := "_"
					if i < len(f.Names) {
						name = f.Names[i].Name
					}
					text = name + " " + text
				}
				out = append(out, fact{kind, text, b.line(f.Type.Pos())})
				types = append(types, f.Type)
			}
		}
		return types
	}
	list(factParam, d.Type.Params, true)
	results := list(factResult, d.Type.Results, false)
	if d.Body == nil {
		return out
	}
	for _, t := range b.touches(d) {
		out = append(out, fact{factTouch, t, b.line(d.Pos())})
	}
	branches := 0
	ast.Inspect(d.Body, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.CaseClause, *ast.CommClause:
			branches++
		}
		return true
	})
	if branches > 0 {
		out = append(out, fact{factBranches, strconv.Itoa(branches), b.line(d.Pos())})
	}
	seen := map[string]bool{}
	add := func(kind, text string, at token.Pos) {
		if !seen[kind+text] {
			seen[kind+text] = true
			out = append(out, fact{kind, text, b.line(at)})
		}
	}
	ast.Inspect(d.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			if returnsNil(n, results) {
				add(factNil, "", n.Pos())
			}
			ast.Inspect(n, func(x ast.Node) bool {
				if id, ok := x.(*ast.Ident); ok && namedError.MatchString(id.Name) {
					add(factError, id.Name, n.Pos())
				}
				return true
			})
		case *ast.CallExpr:
			switch f := n.Fun.(type) {
			case *ast.Ident:
				if f.Name == "panic" {
					add(factStop, "panic", n.Pos())
				}
			case *ast.SelectorExpr:
				if x, ok := f.X.(*ast.Ident); ok && (x.Name == "os" && f.Sel.Name == "Exit" || x.Name == "log" && strings.HasPrefix(f.Sel.Name, "Fatal")) {
					add(factStop, "end the program", n.Pos())
				}
			}
		}
		return true
	})
	return out
}

// returnsNil reports whether a function gives its caller a nil pointer and nothing that tells why.
func returnsNil(r *ast.ReturnStmt, results []ast.Expr) bool {
	if len(r.Results) != len(results) || len(results) == 0 || len(results) > 2 {
		return false
	}
	if _, ok := results[0].(*ast.StarExpr); !ok {
		return false
	}
	if len(results) == 2 {
		if id, ok := results[1].(*ast.Ident); !ok || id.Name != "error" {
			return false
		}
	}
	for _, e := range r.Results {
		if id, ok := e.(*ast.Ident); !ok || id.Name != "nil" {
			return false
		}
	}
	return true
}

// formats are struct tags that name a field for other programs or for stored data.
var formats = []string{"json", "yaml", "xml", "db", "bson", "toml"}

func (b *declBuilder) typeFacts(s *ast.TypeSpec) []fact {
	st, ok := s.Type.(*ast.StructType)
	if !ok {
		return nil
	}
	var out []fact
	for _, f := range st.Fields.List {
		if f.Tag == nil {
			continue
		}
		raw, err := strconv.Unquote(f.Tag.Value)
		if err != nil {
			continue
		}
		for _, format := range formats {
			name, _, _ := strings.Cut(reflect.StructTag(raw).Get(format), ",")
			if name != "" && name != "-" {
				out = append(out, fact{factName, format + " " + name, b.line(f.Pos())})
			}
		}
	}
	return out
}

func (d *decl) factsOf(kind string) []fact {
	var out []fact
	for _, f := range d.facts {
		if f.kind == kind {
			out = append(out, f)
		}
	}
	return out
}

func texts(facts []fact) []string {
	var out []string
	for _, f := range facts {
		out = append(out, f.text)
	}
	return out
}

// news returns the facts of a kind that only head has.
func news(base, head *decl, kind string) []fact {
	old := texts(base.factsOf(kind))
	return slices.DeleteFunc(head.factsOf(kind), func(f fact) bool { return slices.Contains(old, f.text) })
}

// contract compares the changed declarations with the base.
func (a *Analyzer) contract(base *index, changed []analyzer.ChangedSymbol, added addedLines) []analyzer.Marker {
	exported := map[analyzer.SymbolID]bool{}
	for _, e := range a.entries {
		if e.Kind == analyzer.EntryExported {
			exported[e.Symbol] = true
		}
	}
	var out []analyzer.Marker
	for _, c := range changed {
		old, now := base.syms[c.ID], a.ix.syms[c.ID]
		if c.Change != analyzer.Modified || c.Test || old == nil || now == nil {
			continue
		}
		mark := func(line int, places []analyzer.Edge, format string, args ...any) {
			out = append(out, analyzer.Marker{Kind: contractKind.ID, Path: now.sym.Loc.Path, Line: line, Places: places, Text: fmt.Sprintf(format, args...)})
		}
		if c.Kind == analyzer.KindType {
			for _, n := range renamed(old, now) {
				mark(cmp.Or(n.line, now.sym.Loc.Line), nil, "%s", n.text)
			}
			continue
		}
		if c.Kind != analyzer.KindFunc && c.Kind != analyzer.KindMethod {
			continue
		}
		places := a.leftAsTheyWere(c.ID, added)
		line := now.sym.Loc.Line
		switch how := signatureChange(old, now); {
		case how == "":
		case len(places) > 0:
			mark(line, places, "%s. It was: %s", how, old.sym.Signature)
		case exported[c.ID]:
			mark(line, nil, "%s, and code outside this repository may use it. It was: %s", how, old.sym.Signature)
		}
		if len(places) == 0 {
			continue
		}
		for _, f := range news(old, now, factNil) {
			if len(now.factsOf(factResult)) == 2 {
				mark(f.line, places, "%s can now return nil without an error", now.sym.Name)
			} else {
				mark(f.line, places, "%s can now return nil", now.sym.Name)
			}
		}
		for _, f := range news(old, now, factStop) {
			mark(f.line, places, "%s can now %s", now.sym.Name, f.text)
		}
		if gone := news(now, old, factError); len(gone) > 0 {
			mark(line, places, "%s does not return %s itself any more", now.sym.Name, strings.Join(texts(gone), ", "))
		}
	}
	return out
}

// leftAsTheyWere lists the places outside of tests that use a declaration and are
// not written by the change.
func (a *Analyzer) leftAsTheyWere(id analyzer.SymbolID, added addedLines) []analyzer.Edge {
	var out []analyzer.Edge
	for _, e := range a.callers[id] {
		if from, ok := a.Symbol(e.From); ok && !from.Test && e.From != id && !added[e.Site.Path][e.Site.Line] {
			out = append(out, e)
		}
	}
	return out
}

// signatureChange tells how the parameters and results differ, or "".
func signatureChange(old, now *decl) string {
	split := func(d *decl) (names, types []string) {
		for _, p := range d.factsOf(factParam) {
			name, typ, _ := strings.Cut(p.text, " ")
			names, types = append(names, name), append(types, typ)
		}
		return names, types
	}
	oldNames, oldTypes := split(old)
	names, types := split(now)
	if !slices.Equal(oldTypes, types) || !slices.Equal(texts(old.factsOf(factResult)), texts(now.factsOf(factResult))) {
		return "The signature has changed"
	}
	if slices.Equal(oldNames, names) {
		return ""
	}
	slices.Sort(oldNames)
	slices.Sort(names)
	if slices.Equal(oldNames, names) {
		return "Parameters of the same type have changed places, so old calls still compile"
	}
	return "" // a better name
}

// renamed tells which names in formats are gone. A field often has the same name in
// several formats: that is one fact.
func renamed(old, now *decl) []fact {
	type change struct {
		what string
		line int
	}
	var order []change
	in := map[change][]string{} // formats
	gained := news(old, now, factName)
	for _, gone := range news(now, old, factName) {
		format, name, _ := strings.Cut(gone.text, " ")
		to := change{fmt.Sprintf("name %q is gone", name), 0}
		// One name for another is a new name; more of them cannot be told apart.
		same := slices.DeleteFunc(slices.Clone(gained), func(f fact) bool { return !strings.HasPrefix(f.text, format+" ") })
		if len(same) == 1 {
			to = change{fmt.Sprintf("name %q is now %q", name, strings.TrimPrefix(same[0].text, format+" ")), same[0].line}
		}
		if in[to] == nil {
			order = append(order, to)
		}
		in[to] = append(in[to], format)
	}
	var out []fact
	for _, c := range order {
		out = append(out, fact{factName, fmt.Sprintf("The %s %s: stored data and other programs may still use the old one", strings.Join(in[c], " and "), c.what), c.line})
	}
	return out
}
