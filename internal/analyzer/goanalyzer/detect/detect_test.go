package detect

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"regexp"
	"strings"
	"testing"
)

var (
	fset = token.NewFileSet()
	std  = importer.ForCompiler(fset, "source", nil)
)

// find runs all detectors over a file and returns "kind: text" by the code of the line.
func find(t *testing.T, name, src string) []string {
	t.Helper()
	f, err := parser.ParseFile(fset, name, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	pkg, err := (&types.Config{Importer: std}).Check("example.com/p", fset, []*ast.File{f}, info)
	if err != nil {
		t.Fatal(err)
	}
	comments := map[int]bool{}
	for _, c := range f.Comments {
		comments[fset.Position(c.End()).Line] = true
	}
	p := &Pass{Fset: fset, Pkg: pkg, Info: info, File: f, Package: &Package{Files: []*ast.File{f}}, Test: strings.HasSuffix(name, "_test.go"), Explained: func(from, to int) bool {
		for l := from; l <= to; l++ {
			if comments[l] {
				return true
			}
		}
		return false
	}}
	lines := strings.Split(src, "\n")
	var out []string
	for _, x := range Run(p) {
		out = append(out, fmt.Sprintf("%s | %s: %s", strings.TrimSpace(lines[fset.Position(x.Pos).Line-1]), x.Kind, x.Text))
	}
	return out
}

type example struct {
	name, code string
	want       string // part of the line and of the text, "" for nothing
}

// check puts every example into a function of its own.
func check(t *testing.T, kind, imports, decls string, examples []example) {
	t.Helper()
	for _, e := range examples {
		t.Run(e.name, func(t *testing.T) {
			var b strings.Builder
			b.WriteString("package p\n\nimport (\n")
			for _, i := range strings.Fields(imports) {
				if base := i[strings.LastIndex(i, "/")+1:]; regexp.MustCompile(`\b` + base + `\.`).MatchString(e.code + decls) {
					fmt.Fprintf(&b, "\t%q\n", i)
				}
			}
			b.WriteString(")\n\n" + decls + "\n" + e.code + "\n")
			var got []string
			for _, f := range find(t, "p.go", b.String()) {
				if strings.Contains(f, "| "+kind+":") {
					got = append(got, f)
				}
			}
			switch {
			case e.want == "" && len(got) > 0:
				t.Errorf("found %q", got)
			case e.want != "":
				line, text, _ := strings.Cut(e.want, " => ")
				if len(got) != 1 || !strings.HasPrefix(got[0], line) || !strings.Contains(got[0], text) {
					t.Errorf("found %q, want %q", got, e.want)
				}
			}
		})
	}
}
