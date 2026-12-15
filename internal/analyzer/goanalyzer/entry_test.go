package goanalyzer

import (
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

const stubs = `
-- go.mod --
module m

go 1.24

require (
	github.com/go-chi/chi/v5 v5.0.0
	github.com/spf13/cobra v1.0.0
)

replace (
	github.com/go-chi/chi/v5 => ./testdata/chi
	github.com/spf13/cobra => ./testdata/cobra
)
-- testdata/chi/go.mod --
module github.com/go-chi/chi/v5
-- testdata/chi/chi.go --
package chi

import "net/http"

type Router interface {
	Get(pattern string, h http.HandlerFunc)
	Post(pattern string, h http.HandlerFunc)
	Method(method, pattern string, h http.Handler)
	MethodFunc(method, pattern string, h http.HandlerFunc)
	Handle(pattern string, h http.Handler)
	Route(pattern string, fn func(r Router)) Router
	Group(fn func(r Router)) Router
}

type Mux struct{}

func NewRouter() *Mux                                              { return &Mux{} }
func (m *Mux) Get(pattern string, h http.HandlerFunc)                {}
func (m *Mux) Post(pattern string, h http.HandlerFunc)               {}
func (m *Mux) Method(method, pattern string, h http.Handler)         {}
func (m *Mux) MethodFunc(method, pattern string, h http.HandlerFunc) {}
func (m *Mux) Handle(pattern string, h http.Handler)                 {}
func (m *Mux) Route(pattern string, fn func(r Router)) Router        { return m }
func (m *Mux) Group(fn func(r Router)) Router                        { return m }
-- testdata/cobra/go.mod --
module github.com/spf13/cobra
-- testdata/cobra/cobra.go --
package cobra

type Command struct {
	Use  string
	Run  func(cmd *Command, args []string)
	RunE func(cmd *Command, args []string) error
}
`

const handlers = `
-- h/h.go --
package h

import "net/http"

type H struct{}

func (h *H) Create(w http.ResponseWriter, r *http.Request) {}
func (h *H) Get(w http.ResponseWriter, r *http.Request)    {}
func (h *H) Make() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { Do() }
}
func (h *H) ServeHTTP(w http.ResponseWriter, r *http.Request) {}
func New() *H                                                 { return &H{} }
func Wrap(n http.Handler) http.Handler                        { return n }
func Do()                                                     {}
func Undo()                                                   {}
`

// entryList formats entry points as "kind label → symbol", leaving out uncalled exported functions.
func entryList(a *Analyzer) string {
	var s []string
	for _, e := range a.EntryPoints() {
		if e.Kind != analyzer.EntryExported {
			s = append(s, string(e.Kind)+" "+e.Label+" → "+strings.TrimPrefix(string(e.Symbol), "m/"))
		}
	}
	return strings.Join(s, "\n")
}

func TestEntryPatterns(t *testing.T) {
	tests := []struct{ name, imports, body, want string }{
		{"net/http package funcs", `"net/http"`, `x := &h.H{}; http.HandleFunc("/a", x.Create); http.Handle("/b", http.HandlerFunc(x.Get))`,
			"http /a → h.(H).Create\nhttp /b → h.(H).Get"},
		{"net/http mux", `"net/http"`, `x := &h.H{}; mux := http.NewServeMux(); mux.HandleFunc("POST /order", x.Create)`,
			"http POST /order → h.(H).Create"},
		{"wrapped handler", `"net/http"`, `x := &h.H{}; http.Handle("/a", h.Wrap(http.HandlerFunc(x.Get)))`, "http /a → h.(H).Get"},
		{"handler constructor", `"net/http"`, `x := &h.H{}; http.Handle("/a", h.Wrap(x.Make()))`, "http /a → h.(H).Make"},
		{"ServeHTTP value", `"net/http"`, `x := &h.H{}; http.Handle("/a", x); http.Handle("/b", h.Wrap(h.New()))`, "http /a → h.(H).ServeHTTP\nhttp /b → h.(H).ServeHTTP"},
		{"constant and dynamic path", `"net/http"`, `const p = "/v1"; x := &h.H{}; q := p; http.HandleFunc(p+"/a", x.Get); http.HandleFunc(q+"/b", x.Create)`,
			"http /v1/a → h.(H).Get\nhttp q+\"/b\" → h.(H).Create"},
		{"chi verbs", `"net/http"; "github.com/go-chi/chi/v5"`, `x := &h.H{}; r := chi.NewRouter(); r.Get("/a", x.Get); r.Post("/a", x.Create); r.Method(http.MethodPut, "/b", x); r.MethodFunc("DELETE", "/c", x.Get); r.Handle("/d", x)`,
			"http GET /a → h.(H).Get\nhttp POST /a → h.(H).Create\nhttp PUT /b → h.(H).ServeHTTP\nhttp DELETE /c → h.(H).Get\nhttp /d → h.(H).ServeHTTP"},
		{"chi nested prefix", `"github.com/go-chi/chi/v5"`, `x := &h.H{}; chi.NewRouter().Route("/api", func(r chi.Router) { r.Post("/y", x.Create); r.Group(func(r chi.Router) { r.Route("/v1", func(r chi.Router) { r.Get("/x", x.Get) }) }) })`,
			"http POST /api/y → h.(H).Create\nhttp GET /api/v1/x → h.(H).Get"},
		{"route table", `"net/http"`, `x := &h.H{}; t := map[string]http.HandlerFunc{"GET /a": x.Get, "POST /a": x.Create}; t["PUT /b"] = x.Get; t["name"] = x.Get; for p, f := range t { http.Handle(p, h.Wrap(f)) }`,
			"http GET /a → h.(H).Get\nhttp POST /a → h.(H).Create\nhttp PUT /b → h.(H).Get"},
		{"route table with extra parameters", `"net/http"`, `x := func(w http.ResponseWriter, r *http.Request, user int) { h.Do() }; _ = x; _ = map[string]func(http.ResponseWriter, *http.Request, int){"GET /a": func(w http.ResponseWriter, r *http.Request, user int) { h.Undo() }}`,
			"http GET /a → a.routes$GET /a"},
		{"map that is not a route table", `"net/http"`, `_ = http.MethodGet; _ = map[string]func(){"/a": h.Do}`, ""},
		{"cobra literal", `"github.com/spf13/cobra"`, `_ = &cobra.Command{Use: "serve [flags]", RunE: run}`, "cmd serve → a.run"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			extra := ""
			if strings.Contains(tt.body, "run}") {
				extra = "\nfunc run(*cobra.Command, []string) error { return nil }\n"
			}
			imports := tt.imports + `; "m/h"`
			a, st := load(t, stubs+handlers+"-- a/a.go --\npackage a\n\nimport ("+imports+")\n\nvar _ = h.Do\n\nfunc routes() {\n"+strings.ReplaceAll(tt.body, "; ", "\n")+"\n}\n"+extra)
			if st.Mode != analyzer.ModeFull {
				t.Fatalf("status = %+v", st)
			}
			if got := entryList(a); got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

func TestInlineHandlersSeparate(t *testing.T) {
	a, _ := load(t, stubs+handlers+`
-- a/a.go --
package a

import (
	"net/http"

	"m/h"
)

func routes() {
	http.HandleFunc("/do", func(w http.ResponseWriter, r *http.Request) { h.Do() })
	http.HandleFunc("/undo", func(w http.ResponseWriter, r *http.Request) { h.Undo() })
}
-- a/a_test.go --
package a

import "testing"

func TestRoutes(t *testing.T) { routes() }
`)
	want := "http /do → a.routes$/do\nhttp /undo → a.routes$/undo\ntest TestRoutes → a.TestRoutes"
	if got := entryList(a); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	wantEdges(t, a, "m/a.routes$/do", "call h.Do")
	wantEdges(t, a, "m/a.routes$/undo", "call h.Undo")
	wantEdges(t, a, "m/a.routes", "")
	s, ok := a.Symbol("m/a.routes$/do")
	if !ok || s.Kind != analyzer.KindHandler || s.Name != "/do" || s.Loc.Line != 10 || s.Loc.EndLine != 10 {
		t.Errorf("symbol = %+v, %v", s, ok)
	}
}

func TestCobraPackageVar(t *testing.T) {
	a, _ := load(t, stubs+handlers+`
-- cmd/app/main.go --
package main

import (
	"github.com/spf13/cobra"

	"m/h"
)

var serveCmd = &cobra.Command{
	Use: "serve",
	RunE: func(cmd *cobra.Command, args []string) error {
		h.Do()
		return nil
	},
}

func main() { _ = serveCmd }
`)
	if got, want := entryList(a), "cmd serve → cmd/app.serveCmd$serve\nmain main cmd/app → cmd/app.main"; got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	wantEdges(t, a, "m/cmd/app.serveCmd$serve", "call h.Do")
}

func TestMainTestsAndExported(t *testing.T) {
	a, _ := load(t, `
-- go.mod --
module example.com/app
-- main.go --
package main

func main() {}
-- lib/lib.go --
package lib

type T struct{}
type hidden struct{}

func Uncalled()     {}
func Called()       {}
func OnlyTested()   {}
func unexported()   { Called() }
func (T) M()        {}
func (hidden) M()   {}
-- lib/lib_test.go --
package lib

import "testing"

func TestA(t *testing.T)      { OnlyTested() }
func BenchmarkB(b *testing.B) {}
func FuzzC(f *testing.F)      {}
func ExampleT()               {}
func Testing()                {}
func Helper()                 {}
-- internal/in/in.go --
package in

func Uncalled() {}
`)
	var got []string
	for _, e := range a.EntryPoints() {
		got = append(got, string(e.Kind)+" "+e.Label)
	}
	want := "exported lib.Uncalled|exported lib.OnlyTested|exported lib.T.M|test TestA|test BenchmarkB|test FuzzC|test ExampleT|main main app"
	if s := strings.Join(got, "|"); s != want {
		t.Errorf("got  %s\nwant %s", s, want)
	}
}

func TestMainEntryWithoutGraph(t *testing.T) {
	a, _ := load(t, "-- cmd/x/main.go --\npackage main\n\nfunc main() {}\n\nfunc Exported() {}\n")
	if got := a.EntryPoints(); len(got) != 1 || got[0].Label != "main cmd/x" {
		t.Errorf("entries = %+v", got)
	}
}
