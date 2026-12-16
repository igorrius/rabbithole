package goanalyzer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"golang.org/x/tools/txtar"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// fakeSource serves files from memory.
type fakeSource struct{ head, base map[string]string }

func (s fakeSource) Export(_ context.Context, dir string) error {
	for name, src := range s.head {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (s fakeSource) Files(context.Context, func(string) bool) (map[string][]byte, error) {
	return nil, nil
}

func (s fakeSource) BaseFiles(_ context.Context, dir string, _ func(string) bool) (map[string][]byte, error) {
	m := map[string][]byte{}
	for p, src := range s.base {
		if path.Dir(p) == dir {
			m[p] = []byte(src)
		}
	}
	return m, nil
}

func files(archive string) map[string]string {
	m := map[string]string{}
	for _, f := range txtar.Parse([]byte(archive)).Files {
		m[f.Name] = string(f.Data)
	}
	return m
}

func load(t *testing.T, archive string) (*Analyzer, analyzer.Status) {
	t.Helper()
	a := New(t.TempDir())
	st, err := a.Load(t.Context(), fakeSource{head: files(archive)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return a, st
}

// edges formats outgoing edges as "kind target", without the common package prefix.
func edges(a *Analyzer, from analyzer.SymbolID) string {
	var s []string
	for _, e := range a.Callees(from) {
		s = append(s, fmt.Sprintf("%s %s", e.Kind, strings.TrimPrefix(string(e.To), "m/")))
	}
	sort.Strings(s)
	return strings.Join(slices.Compact(s), ", ")
}

func wantEdges(t *testing.T, a *Analyzer, from analyzer.SymbolID, want string) {
	t.Helper()
	if got := edges(a, from); got != want {
		t.Errorf("%s → %q, want %q", from, got, want)
	}
}

const serviceFixture = `
-- go.mod --
module m

go 1.24
-- cmd/main.go --
package main

import (
	"m/api"
	"m/svc"
)

func main() {
	h := &api.H{S: svc.New()}
	h.Create()
}
-- api/api.go --
package api

import "sync"

type Saver interface{ Save(q int) error }
type H struct{ S Saver }

func (h *H) Create() { _ = h.S.Save(1) }
func (h *H) Get() {
	var o sync.Once
	o.Do(func() { _ = h.S.Save(2) })
}
-- svc/svc.go --
package svc

const MaxQty = 5

type S struct{}
type Other struct{}

func New() *S                     { return &S{} }
func (s *S) Save(q int) error     { return Map([]int{q}, check) }
func (o *Other) Save(q int) error { return nil }
func check(q int) error {
	if q > MaxQty {
		return check(q - 1)
	}
	return nil
}
func Names() error { return Map([]string{"a"}, func(string) error { return check(0) }) }
func Map[T any](x []T, f func(T) error) error {
	for _, v := range x {
		if err := f(v); err != nil {
			return err
		}
	}
	return nil
}

var initial = New()
-- svc/svc_test.go --
package svc

import "testing"

func TestSave(t *testing.T) { _ = New().Save(3) }
`

func TestGraph(t *testing.T) {
	a, st := load(t, serviceFixture)
	if st.Mode != analyzer.ModeFull || len(st.Problems) != 0 {
		t.Errorf("status = %+v", st)
	}
	t.Run("InterfaceCallResolved", func(t *testing.T) {
		wantEdges(t, a, "m/api.(H).Create", "dynamic svc.(S).Save, use api.Saver")
	})
	t.Run("ClosureFolded", func(t *testing.T) {
		wantEdges(t, a, "m/api.(H).Get", "dynamic svc.(S).Save, use api.Saver")
	})
	t.Run("GenericCollapsedAndFuncValueRef", func(t *testing.T) {
		wantEdges(t, a, "m/svc.(S).Save", "call svc.Map, ref svc.check")
		wantEdges(t, a, "m/svc.Names", "call svc.Map, call svc.check")
		wantEdges(t, a, "m/svc.Map", "dynamic svc.check")
	})
	t.Run("UseEdgeAndRecursion", func(t *testing.T) {
		wantEdges(t, a, "m/svc.check", "call svc.check, use svc.MaxQty")
	})
	t.Run("VarInitializer", func(t *testing.T) {
		wantEdges(t, a, "m/svc.initial", "call svc.New")
	})
	t.Run("TestVariantMerged", func(t *testing.T) {
		wantEdges(t, a, "m/svc.TestSave", "call svc.(S).Save, call svc.New")
		if s, ok := a.Symbol("m/svc.TestSave"); !ok || !s.Test {
			t.Errorf("TestSave = %+v, %v", s, ok)
		}
		if s, _ := a.Symbol("m/svc.New"); s.Test {
			t.Error("New is marked as test")
		}
	})
	t.Run("CallersAndSite", func(t *testing.T) {
		var got []string
		for _, e := range a.Callers("m/svc.(S).Save") {
			got = append(got, fmt.Sprintf("%s %s:%d", e.From, e.Site.Path, e.Site.Line))
		}
		want := []string{"m/api.(H).Create api/api.go:8", "m/api.(H).Get api/api.go:11", "m/svc.TestSave svc/svc_test.go:5"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("callers = %q, want %q", got, want)
		}
	})
}

func TestPromotedMethodContracted(t *testing.T) {
	a, _ := load(t, `
-- go.mod --
module m
-- a.go --
package m

type Base struct{}

func (Base) Run() {}

type Runner interface{ Run() }
type Outer struct{ Base }

func Go() { do(Outer{}) }
func do(r Runner) { r.Run() }
`)
	wantEdges(t, a, "m.do", "dynamic m.(Base).Run, use m.Runner")
}

func TestMultiModule(t *testing.T) {
	const mods = `
-- go.mod --
module m
-- a.go --
package m

func A() { b() }
func b() {}
-- tools/go.mod --
module example.com/tools
-- tools/t.go --
package tools

func T() { u() }
func u() {}
`
	for name, archive := range map[string]string{
		"without go.work": mods,
		"with go.work":    mods + "-- go.work --\ngo 1.24\n\nuse (\n\t.\n\t./tools\n)\n",
		"partial go.work": mods + "-- go.work --\ngo 1.24\n\nuse .\n",
	} {
		t.Run(name, func(t *testing.T) {
			a, st := load(t, archive)
			if st.Mode != analyzer.ModeFull {
				t.Errorf("status = %+v", st)
			}
			wantEdges(t, a, "m.A", "call m.b")
			wantEdges(t, a, "example.com/tools.T", "call example.com/tools.u")
		})
	}
}

func TestBrokenPackageFallsBackToStatic(t *testing.T) {
	a, st := load(t, serviceFixture+`
-- broken/b.go --
package broken

import (
	"m/api"
	"m/svc"
)

func Bad(s api.Saver) int {
	svc.New().Save(1)
	s.Save(2)
	return undefinedThing
}
`)
	if st.Mode != analyzer.ModePartial || len(st.Problems) != 1 {
		t.Fatalf("status = %+v", st)
	}
	p := st.Problems[0]
	if p.Package != "m/broken" || !strings.Contains(p.Message, "undefinedThing") || !strings.HasPrefix(p.Message, "broken/b.go:11") {
		t.Errorf("problem = %+v", p)
	}
	wantEdges(t, a, "m/broken.Bad", "call svc.(S).Save, call svc.New, dynamic svc.(Other).Save, dynamic svc.(S).Save, use api.Saver")
	wantEdges(t, a, "m/api.(H).Create", "dynamic svc.(S).Save, use api.Saver")
}

func TestMissingDependency(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOFLAGS", "-mod=mod")
	src := strings.Replace(serviceFixture, "const MaxQty = 5", "import \"example.org/private/lib\"\n\nvar _ = lib.X\n\nconst MaxQty = 5", 1)
	a, st := load(t, src)
	if st.Mode != analyzer.ModePartial || len(st.Problems) == 0 || !strings.Contains(st.Problems[0].Message, "example.org/private/lib") {
		t.Fatalf("status = %+v", st)
	}
	wantEdges(t, a, "m/cmd.main", "call api.(H).Create, call svc.New, use api.H")
	// Nothing proves which implementation is injected, so every one is offered.
	wantEdges(t, a, "m/api.(H).Create", "dynamic svc.(Other).Save, dynamic svc.(S).Save, use api.Saver")
}

func TestNoGoMod(t *testing.T) {
	a, st := load(t, "-- a/a.go --\npackage a\n\nfunc A() {}\n")
	if st.Mode != analyzer.ModeAST {
		t.Errorf("status = %+v", st)
	}
	if _, ok := a.Symbol("a.A"); !ok {
		t.Error("declaration is missing")
	}
}

func TestNoGoToolchain(t *testing.T) {
	gitOnly := t.TempDir()
	t.Setenv("PATH", gitOnly)
	a, st := load(t, serviceFixture)
	if st.Mode != analyzer.ModeAST || len(st.Problems) == 0 {
		t.Errorf("status = %+v", st)
	}
	if _, ok := a.Symbol("m/svc.New"); !ok {
		t.Error("declaration is missing")
	}
}

func TestExportRemoved(t *testing.T) {
	empty := func(cache string) {
		t.Helper()
		ents, err := os.ReadDir(filepath.Join(cache, "export"))
		if err != nil || len(ents) != 0 {
			t.Errorf("export dir: %v, %v", ents, err)
		}
	}
	cache := t.TempDir()
	if _, err := New(cache).Load(t.Context(), fakeSource{head: files(serviceFixture)}, nil); err != nil {
		t.Fatal(err)
	}
	empty(cache)

	ctx, cancel := context.WithCancel(t.Context())
	_, err := New(cache).Load(ctx, fakeSource{head: files(serviceFixture)}, func(p analyzer.Progress) {
		if p.Stage == analyzer.StageLoad {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	empty(cache)
}

func TestChangedSymbolsThroughAnalyzer(t *testing.T) {
	old := map[string]string{"go.mod": "module m\n", "p/a.go": "package p\n\nfunc A() int { return 1 }\n"}
	new := map[string]string{"go.mod": "module m\n", "p/a.go": "package p\n\nfunc A() int { return 2 }\n"}
	a := New(t.TempDir())
	if _, err := a.Load(t.Context(), fakeSource{head: new, base: old}, nil); err != nil {
		t.Fatal(err)
	}
	got, err := a.ChangedSymbols(t.Context(), diffOf(t, old, new))
	if err != nil || summary(got) != "modified m/p.A" {
		t.Errorf("got %q, %v", summary(got), err)
	}
}

func TestLoadReportsProgress(t *testing.T) {
	var stages []string
	last := analyzer.Progress{}
	_, err := New(t.TempDir()).Load(t.Context(), fakeSource{head: files(serviceFixture)}, func(p analyzer.Progress) {
		if p.Stage != last.Stage {
			stages = append(stages, p.Stage)
		} else if p.Done != last.Done+1 || p.Total != last.Total {
			t.Errorf("%+v after %+v", p, last)
		}
		if p.Stage == analyzer.StageGraph && (last.Done == 0 || last.Done != last.Total) {
			t.Errorf("checking ended at %+v", last)
		}
		last = p
	})
	if want := []string{"export", "load", "check", "graph"}; err != nil || !slices.Equal(stages, want) {
		t.Errorf("stages %v, %v; want %v", stages, err, want)
	}
}
