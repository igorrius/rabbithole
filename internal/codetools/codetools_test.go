package codetools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/analyzer/goanalyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/routes"
)

var head = map[string]string{
	"go.mod": "module example.com/shop\n\ngo 1.24\n",
	"cmd/main.go": `package main

import (
	"example.com/shop/repo"
	"example.com/shop/svc"
)

func main() {
	s := &svc.Service{Store: &repo.Repo{}}
	_ = s.Create(2)
}
`,
	"svc/svc.go": `package svc

type Store interface{ Save(qty int) error }

// Service takes orders.
type Service struct{ Store Store }

// Create saves an order.
func (s *Service) Create(qty int) error {
	return s.Store.Save(qty)
}
`,
	"repo/repo.go": `package repo

import "errors"

type Repo struct{}

// Save stores qty.
func (r *Repo) Save(qty int) error {
	if qty < 1 {
		return errors.New("qty")
	}
	return nil
}

func helper() {}
`,
	"README.md": "# Shop\nline two\n",
}

const diff = `diff --git a/repo/repo.go b/repo/repo.go
index 1..2 100644
--- a/repo/repo.go
+++ b/repo/repo.go
@@ -5,4 +7,7 @@ type Repo struct{}
 // Save stores qty.
 func (r *Repo) Save(qty int) error {
+	if qty < 1 {
+		return errors.New("qty")
+	}
 	return nil
 }
`

type source struct{}

func (source) Export(_ context.Context, dir string) error {
	for name, text := range head {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (source) Files(context.Context, func(string) bool) (map[string][]byte, error) {
	return nil, nil
}

func (source) BaseFiles(_ context.Context, dir string, _ func(string) bool) (map[string][]byte, error) {
	if dir != "repo" {
		return nil, nil
	}
	return map[string][]byte{"repo/repo.go": []byte("package repo\n\ntype Repo struct{}\n\n// Save stores qty.\nfunc (r *Repo) Save(qty int) error {\n\treturn nil\n}\n\nfunc helper() {}\n")}, nil
}

func tools(t *testing.T, analyzed bool) *Tools {
	t.Helper()
	files, err := diffparse.Parse([]byte(diff))
	if err != nil {
		t.Fatal(err)
	}
	x := &Tools{Files: files, Read: func(_ context.Context, p string) ([]string, error) {
		text, ok := head[path.Clean(p)]
		if !ok {
			return nil, errors.New("no such file")
		}
		return strings.Split(strings.TrimSuffix(text, "\n"), "\n"), nil
	}, Analysis: func() *Analysis { return nil }}
	if analyzed {
		a := goanalyzer.New(t.TempDir())
		if _, err := a.Load(t.Context(), source{}, nil); err != nil {
			t.Fatal(err)
		}
		changed, err := a.ChangedSymbols(t.Context(), files)
		if err != nil {
			t.Fatal(err)
		}
		an := &Analysis{Analyzer: a, Changed: changed, Tree: routes.Build(a, changed, nil)}
		x.Analysis = func() *Analysis { return an }
	}
	return x
}

func has(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
}

const (
	save   = "example.com/shop/repo.(Repo).Save"
	create = "example.com/shop/svc.(Service).Create"
)

func TestTools(t *testing.T) {
	x := tools(t, true)
	ctx := t.Context()
	call := func(name string, in Input) string {
		t.Helper()
		out, err := x.Call(ctx, name, in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return out
	}
	t.Run("change", func(t *testing.T) {
		has(t, call("change", Input{}), "modified repo/repo.go +3 -0", "modified method "+save+" repo/repo.go:8", "main cmd: cmd.main → svc.Service.Create → repo.Repo.Save*")
	})
	t.Run("symbol", func(t *testing.T) {
		got := call("symbol", Input{Symbol: save})
		has(t, got, "func (r *Repo) Save(qty int) error", "repo/repo.go:8-13", "modified in this change", "called by", create+" (dynamic) svc/svc.go:10")
		got = call("symbol", Input{Symbol: create})
		has(t, got, "not changed", "calls", save)
	})
	t.Run("short names", func(t *testing.T) {
		has(t, call("symbol", Input{Symbol: "Service.Create"}), create)
		has(t, call("symbol", Input{Symbol: "svc.Service.Create"}), create)
		has(t, call("symbol", Input{Symbol: "save"}), "No symbol is called exactly", save)
		has(t, call("symbol", Input{Symbol: "Nope"}), "Nothing is called")
	})
	t.Run("source", func(t *testing.T) {
		has(t, call("source", Input{Symbol: save}), "repo/repo.go", "7   // Save stores qty.", "9 + \tif qty < 1 {", "13   }")
	})
	t.Run("callers and callees", func(t *testing.T) {
		has(t, call("callers", Input{Symbol: create}), "example.com/shop/cmd.main (call) cmd/main.go:10")
		has(t, call("callees", Input{Symbol: create}), save+" (dynamic)")
		has(t, call("callers", Input{Symbol: "example.com/shop/repo.helper"}), "Nothing in the repository")
	})
	t.Run("routes", func(t *testing.T) {
		has(t, call("routes_to", Input{Symbol: save}), "main cmd: cmd.main → svc.Service.Create → repo.Repo.Save")
		has(t, call("routes_to", Input{Symbol: "example.com/shop/repo.helper"}), "No entry point")
	})
	t.Run("diff", func(t *testing.T) {
		for _, in := range []Input{{Path: "repo/repo.go"}, {Symbol: save}} {
			has(t, call("diff", in), "@@ -5,4 +7,7 @@", "+\tif qty < 1 {", " \treturn nil")
		}
		has(t, call("diff", Input{Symbol: create}), "not part of the change")
		has(t, call("diff", Input{Path: "README.md"}), "not part of the change")
	})
	t.Run("find", func(t *testing.T) {
		has(t, call("find", Input{Query: "serv"}), "example.com/shop/svc.Service", create)
		has(t, call("find", Input{Query: "zzz"}), "Nothing")
	})
	t.Run("file", func(t *testing.T) {
		has(t, call("file", Input{Path: "README.md", From: 2}), "2   line two")
		has(t, call("file", Input{Path: "nope.go"}), "cannot be read")
		has(t, call("file", Input{Path: "README.md", From: 99}), "2 lines")
	})
}

func TestToolsWithoutAnalysis(t *testing.T) {
	x := tools(t, false)
	for name, in := range map[string]Input{"symbol": {Symbol: save}, "find": {Query: "x"}, "callers": {Symbol: save}} {
		out, err := x.Call(t.Context(), name, in)
		if err != nil || !strings.Contains(out, "not ready") {
			t.Errorf("%s: %q, %v", name, out, err)
		}
	}
	out, err := x.Call(t.Context(), "change", Input{})
	if err != nil {
		t.Fatal(err)
	}
	has(t, out, "repo/repo.go")
	if _, err := x.Call(t.Context(), "rm", Input{}); err == nil {
		t.Error("unknown tool accepted")
	}
}

func TestEveryToolIsDescribed(t *testing.T) {
	x := tools(t, false)
	for _, s := range Specs {
		if s.Description == "" {
			t.Errorf("%s has no description", s.Name)
		}
		if _, err := x.Call(t.Context(), s.Name, Input{}); err != nil {
			t.Errorf("%s: %v", s.Name, err)
		}
	}
}

func TestBigFileIsLimited(t *testing.T) {
	x := tools(t, false)
	x.Read = func(context.Context, string) ([]string, error) { return make([]string, 5000), nil }
	out, err := x.Call(t.Context(), "file", Input{Path: "x", To: 4000})
	if err != nil || strings.Count(out, "\n") > maxLines+5 {
		t.Errorf("%d lines, %v", strings.Count(out, "\n"), err)
	}
	has(t, out, "5000 lines")
	_ = analyzer.KindFunc
}

// crowd is a graph with many tests and many symbols of the same name.
type crowd struct{ analyzer.Analyzer }

func (crowd) Similar(analyzer.SymbolID, int) []analyzer.Similar { return nil }

func (crowd) Symbol(id analyzer.SymbolID) (analyzer.Symbol, bool) {
	s := string(id)
	if !strings.HasPrefix(s, "m/") {
		return analyzer.Symbol{}, false
	}
	return analyzer.Symbol{ID: id, Name: s[strings.LastIndex(s, ".")+1:], Pkg: s[:strings.LastIndex(s, ".")], Kind: analyzer.KindFunc, Test: strings.Contains(s, "Test")}, true
}
func (crowd) EntryPoints() []analyzer.Entry {
	out := []analyzer.Entry{}
	for i := range 30 {
		out = append(out, analyzer.Entry{Symbol: analyzer.SymbolID(fmt.Sprintf("m/p.Test%d", i)), Kind: analyzer.EntryTest, Label: fmt.Sprintf("Test%d", i)})
	}
	return append(out, analyzer.Entry{Symbol: "m/p.Create", Kind: "http", Label: "POST /order"})
}
func (c crowd) Callers(id analyzer.SymbolID) (out []analyzer.Edge) {
	if id != "m/p.Save" {
		return nil
	}
	for _, e := range c.EntryPoints() {
		out = append(out, analyzer.Edge{From: e.Symbol, To: id, Kind: analyzer.EdgeCall})
	}
	return out
}
func (crowd) Find(q string, limit int) (out []analyzer.Symbol) {
	for i := range 300 {
		out = append(out, analyzer.Symbol{ID: analyzer.SymbolID(fmt.Sprintf("m/p%d.New", i)), Name: "New", Pkg: fmt.Sprintf("m/p%d", i), Kind: analyzer.KindFunc, Signature: "func New()"})
	}
	return out[:min(limit, len(out))]
}
func (crowd) Callees(analyzer.SymbolID) []analyzer.Edge { return nil }

func TestProductionRoutesAreNotLostBehindTests(t *testing.T) {
	x := &Tools{Analysis: func() *Analysis { return &Analysis{Analyzer: crowd{}} }}
	out, err := x.Call(t.Context(), "routes_to", Input{Symbol: "m/p.Save"})
	if err != nil {
		t.Fatal(err)
	}
	has(t, out, "POST /order: p.Create → p.Save", "30 tests reach it")
}

func TestCommonNamesAreFoundByPackage(t *testing.T) {
	x := &Tools{Analysis: func() *Analysis { return &Analysis{Analyzer: crowd{}} }}
	out, err := x.Call(t.Context(), "symbol", Input{Symbol: "p240.New"})
	if err != nil {
		t.Fatal(err)
	}
	has(t, out, "m/p240.New")
}
