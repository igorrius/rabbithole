package goanalyzer

import (
	"go/types"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// Compiling the repository and its tests made the first analysis take most of a minute.
func TestLoadDoesNotCompile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	tool := filepath.Join(dir, "tool")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\necho \"$*\" >> '"+log+"'\nexec \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOFLAGS", "-toolexec="+tool)
	t.Setenv("GOCACHE", filepath.Join(dir, "cache"))
	if _, st := load(t, serviceFixture); st.Mode != analyzer.ModeFull {
		t.Fatalf("status = %+v", st)
	}
	b, _ := os.ReadFile(log)
	for _, line := range strings.Split(string(b), "\n") {
		tool, args, _ := strings.Cut(line, " ")
		if filepath.Base(tool) == "compile" && !strings.HasPrefix(args, "-V") { // -V only asks for the version
			t.Fatalf("the compiler ran: %.300s", args)
		}
	}
}

func TestMissingImportReasonIsShown(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	_, st := load(t, "-- go.mod --\nmodule m\n\ngo 1.24\n-- a.go --\npackage m\n\nimport \"example.org/private/lib\"\n\nvar X = lib.X\n")
	if len(st.Problems) == 0 || !strings.Contains(st.Problems[0].Message, "no required module provides package example.org/private/lib") {
		t.Errorf("problems = %+v", st.Problems)
	}
}

const vendored = `
-- go.mod --
module m

go 1.24

require example.org/dep v1.0.0
-- a.go --
package m

import "example.org/dep"

type runner interface{ Run() }

func A() { b(dep.New()) }
func b(r runner) { r.Run() }
func B() { dep.New().Run(); c() }
func c() {}
-- vendor/modules.txt --
# example.org/dep v1.0.0
## explicit; go 1.24
example.org/dep
-- vendor/example.org/dep/dep.go --
package dep

import "fmt"

type T struct{}

func New() *T     { fmt.Println("only used in a body"); return &T{} }
func (t *T) Run() {}
`

func TestVendoredDependency(t *testing.T) {
	a, st := load(t, vendored)
	if st.Mode != analyzer.ModeFull {
		t.Fatalf("status = %+v", st)
	}
	wantEdges(t, a, "m.B", "call m.c")
	s, ok := a.Definition("a.go", 9, 22)
	if !ok || s.Name != "Run" {
		t.Errorf("definition = %+v, %v", s, ok)
	}
}

func TestBrokenDependencyIsNamed(t *testing.T) {
	a, st := load(t, strings.Replace(vendored, "func New() *T ", "var bad undefinedType\n\nfunc New() *T ", 1))
	if st.Mode != analyzer.ModePartial || len(st.Problems) != 1 || st.Problems[0].Package != "example.org/dep" {
		t.Fatalf("status = %+v", st)
	}
	wantEdges(t, a, "m.B", "call m.c")
}

// The language version of the module decides what the code means.
func TestModuleGoVersionIsUsed(t *testing.T) {
	_, st := load(t, "-- go.mod --\nmodule m\n\ngo 1.21\n-- a.go --\npackage m\n\nfunc F() {\n\tfor i := range 3 {\n\t\t_ = i\n\t}\n}\n")
	if st.Mode != analyzer.ModePartial || !strings.Contains(st.Problems[0].Message, "go1.22") {
		t.Errorf("range over int needs go1.22: %+v", st)
	}
}

// Every module of a repository is loaded on its own; their common dependencies
// must not be checked again for each of them.
func TestModulesShareDependencies(t *testing.T) {
	a := New(t.TempDir())
	a.root = t.TempDir()
	src := fakeSource{head: files(`
-- one/go.mod --
module example.com/one
-- one/a.go --
package one

import "strings"

var A = strings.ToUpper("a")
-- two/go.mod --
module example.com/two
-- two/a.go --
package two

import "strings"

var A = strings.ToUpper("a")
`)}
	if err := src.Export(t.Context(), a.root); err != nil {
		t.Fatal(err)
	}
	c := newChecker()
	var seen []*types.Package
	for _, dir := range []string{"one", "two"} {
		pkgs, err := a.loadPackages(t.Context(), c, loadGroup{dir: dir, patterns: []string{"./..."}, gowork: "off"})
		if err != nil || pkgs[0].IllTyped {
			t.Fatalf("%s: %v %+v", dir, err, pkgs)
		}
		seen = append(seen, pkgs[0].Imports["strings"].Types)
	}
	if seen[0] == nil || seen[0] != seen[1] {
		t.Error("strings was checked twice")
	}
}
