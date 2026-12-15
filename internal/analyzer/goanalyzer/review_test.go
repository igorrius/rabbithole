package goanalyzer

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// Regressions found in the review of M1.

func changedAfterLoad(t *testing.T, old, new map[string]string) (*Analyzer, []analyzer.ChangedSymbol) {
	t.Helper()
	a := New(t.TempDir())
	if _, err := a.Load(t.Context(), fakeSource{head: new, base: old}, nil); err != nil {
		t.Fatal(err)
	}
	got, err := a.ChangedSymbols(t.Context(), diffOf(t, old, new))
	if err != nil {
		t.Fatal(err)
	}
	return a, got
}

func TestChangeInsideInlineHandler(t *testing.T) {
	src := func(registration, first, second string) map[string]string {
		return map[string]string{"go.mod": "module m\n", "m.go": `package main

import "net/http"

func main() {
	mux := http.NewServeMux()
	` + registration + `
	mux.HandleFunc("POST /order", func(w http.ResponseWriter, r *http.Request) {
		println(1)
		` + first + `
		println(2)
	})
	mux.HandleFunc("/other", func(w http.ResponseWriter, r *http.Request) {
		println(3)
		` + second + `
	})
}
`}
	}
	base := src("println(0)", "println(10)\n\t\tprintln(11)", "println(20)")
	for name, tt := range map[string]struct {
		head map[string]string
		want string
	}{
		"added line":     {src("println(0)", "println(10)\n\t\tprintln(11)\n\t\tprintln(12)", "println(20)"), "modified m.main$POST /order"},
		"replaced line":  {src("println(0)", "println(10)\n\t\tprintln(99)", "println(20)"), "modified m.main$POST /order"},
		"deleted line":   {src("println(0)", "println(10)", "println(20)"), "modified m.main$POST /order"},
		"other handler":  {src("println(0)", "println(10)\n\t\tprintln(11)", "println(21)"), "modified m.main$/other"},
		"outside of any": {src("println(5)", "println(10)\n\t\tprintln(11)", "println(20)"), "modified m.main"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, got := changedAfterLoad(t, base, tt.head); summary(got) != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", summary(got), tt.want)
			}
		})
	}
	t.Run("new handler", func(t *testing.T) {
		head := map[string]string{"go.mod": "module m\n", "m.go": strings.Replace(base["m.go"], "\tmux.HandleFunc(\"/other\"", "\tmux.HandleFunc(\"/new\", func(w http.ResponseWriter, r *http.Request) {\n\t\tprintln(7)\n\t})\n\tmux.HandleFunc(\"/other\"", 1)}
		if _, got := changedAfterLoad(t, base, head); !strings.Contains(summary(got), "added m.main$/new") {
			t.Errorf("got:\n%s", summary(got))
		}
	})
}

const replacedModules = `
-- svc/go.mod --
module example.com/svc

go 1.24

require example.com/lib v0.0.0

replace example.com/lib => ../lib
-- svc/main.go --
package main

import "example.com/lib"

type saver interface{ Save() }

func main() {
	lib.Do()
	var t lib.T
	t.Run()
	save(&t)
	_ = lib.Max
}

func save(s saver) { s.Save() }
-- lib/go.mod --
module example.com/lib

go 1.24
-- lib/l.go --
package lib

const Max = 1

type T struct{}

func (t *T) Run()  {}
func (t *T) Save() {}
func Do()          {}
`

func TestCallsBetweenReplacedModules(t *testing.T) {
	a, st := load(t, replacedModules)
	if st.Mode != analyzer.ModeFull {
		t.Fatalf("status = %+v", st)
	}
	lib := func(s string) string { return strings.ReplaceAll(s, "lib.", "example.com/lib.") }
	wantEdges(t, a, "example.com/svc.main", lib("call lib.(T).Run, call lib.Do, call ")+"example.com/svc.save, "+lib("use lib.Max, use lib.T"))
	wantEdges(t, a, "example.com/svc.save", lib("dynamic lib.(T).Save, use ")+"example.com/svc.saver")
	s, ok := a.Definition("svc/main.go", 10, 4)
	if !ok || s.ID != "example.com/lib.(T).Run" || s.Loc.Path != "lib/l.go" {
		t.Errorf("definition = %+v, %v", s, ok)
	}
	if locs, _ := a.References("example.com/lib.(T).Run", 10); len(locs) != 1 {
		t.Errorf("references = %+v", locs)
	}
}

func TestVendoredChangesAreNotSymbols(t *testing.T) {
	file := func(n string) map[string]string {
		return map[string]string{"go.mod": "module m\n", "a.go": "package m\n", "vendor/x/x.go": "package x\n\nfunc X() int { return " + n + " }\n", "p/testdata/t.go": "package t\n\nfunc T() int { return " + n + " }\n"}
	}
	if _, got := changedAfterLoad(t, file("1"), file("2")); len(got) != 0 {
		t.Errorf("got:\n%s", summary(got))
	}
}

func TestPlatformFiles(t *testing.T) {
	file := func(linux, other string) map[string]string {
		return map[string]string{
			"go.mod":          "module m\n",
			"open_linux.go":   "package m\n\n// linux\n\nfunc Open() int { return " + linux + " }\n",
			"open_darwin.go":  "package m\n\nfunc Open() int { return " + other + " }\n",
			"open_windows.go": "package m\n\nfunc Open() int { return 0 }\n",
			"use.go":          "package m\n\nfunc Use() { Open() }\n",
		}
	}
	a, got := changedAfterLoad(t, file("1", "1"), file("2", "1"))
	if len(got) != 1 || got[0].Loc.Path != "open_linux.go" {
		t.Errorf("changed = %+v", got)
	}
	// The other platform's file is changed: its own declaration must be shown.
	if _, got := changedAfterLoad(t, file("1", "1"), file("1", "2")); len(got) != 1 || got[0].Loc.Path != "open_darwin.go" {
		t.Errorf("changed = %+v", got)
	}
	if testing.Short() {
		return
	}
	s, ok := a.Definition("use.go", 3, 14)
	if want := "open_" + runtime.GOOS + ".go"; !ok || s.Loc.Path != want {
		t.Errorf("definition = %+v, want %s", s.Loc, want)
	}
}

func TestDeferAndGoThroughInterface(t *testing.T) {
	a, _ := load(t, `
-- go.mod --
module m
-- a.go --
package m

type closer interface{ Close() }
type A struct{}
type B struct{}

func (A) Close() {}
func (B) Close() {}

func Run()         { d(A{}); g(A{}) }
func d(c closer)   { defer c.Close() }
func g(c closer)   { go c.Close() }
`)
	wantEdges(t, a, "m.d", "dynamic m.(A).Close, use m.closer")
	wantEdges(t, a, "m.g", "dynamic m.(A).Close, use m.closer")
	if n := len(a.Callers("m.(A).Close")); n != 2 {
		t.Errorf("callers = %+v", a.Callers("m.(A).Close"))
	}
}

func TestRegistrationIsNotACall(t *testing.T) {
	a, _ := load(t, stubs+handlers+`
-- a/a.go --
package a

import (
	"net/http"

	"m/h"
)

func routes() {
	x := &h.H{}
	http.Handle("/make", x.Make())
	x.Make()
}
`)
	var kinds []string
	for _, e := range a.Callers("m/h.(H).Make") {
		kinds = append(kinds, string(e.Kind))
	}
	if got := strings.Join(kinds, " "); got != "ref call" {
		t.Errorf("edges to the handler constructor: %s", got)
	}
}

func TestExportRemovedBeforeGraph(t *testing.T) {
	cache := t.TempDir()
	checked := false
	_, err := New(cache).Load(t.Context(), fakeSource{head: files(serviceFixture)}, func(p analyzer.Progress) {
		if p.Stage != analyzer.StageGraph {
			return
		}
		checked = true
		if ents, _ := os.ReadDir(filepath.Join(cache, "export")); len(ents) != 0 {
			t.Errorf("the export is still there while the graph is built: %v", ents)
		}
	})
	if err != nil || !checked {
		t.Errorf("err %v, checked %v", err, checked)
	}
}

func TestCgoIsReported(t *testing.T) {
	_, st := load(t, "-- go.mod --\nmodule m\n-- c/c.go --\npackage c\n\n// int one() { return 1; }\nimport \"C\"\n\nfunc One() int { return int(C.one()) }\n")
	if st.Mode != analyzer.ModePartial || len(st.Problems) == 0 || !strings.Contains(st.Problems[len(st.Problems)-1].Message, "cgo") {
		t.Errorf("status = %+v", st)
	}
}

func TestExternalFieldIsNotTheTypeOfTheSameName(t *testing.T) {
	const src = "-- go.mod --\nmodule m\n-- a.go --\npackage m\n\nimport \"net/http\"\n\nvar H http.Handler\nvar S = http.Server{Handler: H}\n"
	a, _ := load(t, src)
	s, ok := a.Definition("a.go", 6, at(t, src, "a.go", 6, "Handler"))
	if !ok || !strings.HasPrefix(s.Signature, "field Handler") {
		t.Errorf("got %+v, %v", s, ok)
	}
}
