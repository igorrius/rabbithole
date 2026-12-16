package goanalyzer

import (
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

const refusedCode = `
-- main.go --
package main

import (
	"net/http"

	"corp.invalid/kafka"
	"m/svc"
)

func main() {
	http.HandleFunc("GET /orders", svc.Orders)
	kafka.Run()
}
-- svc/svc.go --
package svc

import (
	"net/http"
	"strconv"
)

func Orders(w http.ResponseWriter, r *http.Request) { count(r.URL.Path) }

func count(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}
-- svc/other_windows.go --
package svc

func count(s string) int { return 0 }
-- svc/svc_test.go --
package svc

import "testing"

func TestCount(t *testing.T) {
	if count("1") != 1 {
		t.Fatal()
	}
}
`

// When go refuses the module, its code is analyzed all the same.
func TestModuleThatGoRefuses(t *testing.T) {
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOPROXY", "off")
	for name, tt := range map[string]struct{ mod, problem string }{
		"newer go":       {"\n-- go.mod --\nmodule m\n\ngo 1.99\n", "1.99"},
		"broken go.mod":  {"\n-- go.mod --\nmodule m\n\ngo 1.24\n\nrequire (\n", "go.mod"},
		"strange vendor": {"\n-- go.mod --\nmodule m\n\ngo 1.24\n\nrequire corp.invalid/kafka v1.0.0\n-- vendor/modules.txt --\n# wrong/mod v1.0.0\n", "vendor"},
	} {
		t.Run(name, func(t *testing.T) {
			a, st := load(t, tt.mod+refusedCode[1:])
			if st.Mode != analyzer.ModePartial || len(st.Problems) == 0 || !strings.Contains(st.Problems[0].Message, tt.problem) {
				t.Errorf("%s: %+v", st.Mode, st.Problems)
			}
			if len(a.Found) == 0 || a.Found[0].Kind != "errors" {
				t.Errorf("markers: %+v", a.Found)
			}
			wantEdges(t, a, "m/svc.Orders", "call svc.count")
			if got := len(a.Callers("m/svc.count")); got != 2 {
				t.Errorf("callers of count: %d", got)
			}
			if !strings.Contains(entriesText(a), "GET /orders") {
				t.Errorf("entries: %s", entriesText(a))
			}
		})
	}
}

func entriesText(a *Analyzer) string {
	var out []string
	for _, e := range a.EntryPoints() {
		out = append(out, e.Label)
	}
	return strings.Join(out, ", ")
}

func TestImportCycleWithoutGo(t *testing.T) {
	t.Setenv("GOTOOLCHAIN", "local")
	a, _ := load(t, `
-- go.mod --
module m

go 1.99
-- a/a.go --
package a

import "m/b"

func A() { b.B() }
-- b/b.go --
package b

import "m/a"

func B() { a.A() }
`)
	if _, ok := a.Symbol("m/a.A"); !ok {
		t.Error("nothing is known")
	}
}
