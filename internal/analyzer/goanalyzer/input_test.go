package goanalyzer

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/entries"
)

const inputRepo = `
-- go.mod --
module m

go 1.24
-- store.go --
package main

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
)

const insertOrder = "INSERT INTO orders (name, note, total) VALUES ($1, $2, $3)"

type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

type repo struct{ db querier }

func (r *repo) Insert(ctx context.Context, o Order) error {
	_, err := r.db.ExecContext(ctx, insertOrder, o.Name, o.Note, o.Total)
	return err
}

func (r *repo) List(ctx context.Context, f Filter) error {
	var where []string
	var args []any
	if f.Name != "" {
		args = append(args, "%"+f.Name+"%")
		where = append(where, "name LIKE $"+strconv.Itoa(len(args)))
	}
	q := "SELECT id FROM orders WHERE " + strings.Join(where, " AND ") + " ORDER BY " + f.Sort
	q += fmt.Sprintf(" LIMIT %d", f.Limit)
	_, err := r.db.QueryContext(ctx, q, args...)
	return err
}

func (r *repo) Find(ctx context.Context, id string) error {
	return inTx(ctx, func(ctx context.Context) error {
		_, err := r.db.ExecContext(ctx, "DELETE FROM orders WHERE id = $1", id)
		return err
	})
}

func inTx(ctx context.Context, f func(context.Context) error) error { return f(ctx) }
-- main.go --
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

type Order struct {
	Name  string
	Note  string
	Total int
}

type Filter struct {
	Name, Sort string
	Limit      int
}

type store interface {
	Insert(context.Context, Order) error
	List(context.Context, Filter) error
	Find(context.Context, string) error
}

type service struct{ s store }

func (s *service) Create(ctx context.Context, o Order) error {
	name := strings.TrimSpace(o.Name)
	if name == "" || len(name) > 100 {
		return errors.New("name")
	}
	o.Name = name
	return s.s.Insert(ctx, o)
}

type app struct {
	svc *service
	s   store
}

func decode(r *http.Request, to any) error { return json.NewDecoder(r.Body).Decode(to) }

func number(r *http.Request, name string) int {
	n, _ := strconv.Atoi(r.URL.Query().Get(name))
	return n
}

func (a *app) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title string ` + "`json:\"title\"`" + `
		Note  string ` + "`json:\"note\"`" + `
		Total int    ` + "`json:\"total\"`" + `
	}
	if err := decode(r, &in); err != nil {
		return
	}
	_ = a.svc.Create(r.Context(), Order{Name: in.Title, Note: in.Note, Total: in.Total})
}

func (a *app) list() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		_ = a.s.List(r.Context(), Filter{Name: q.Get("q"), Sort: q.Get("sort"), Limit: number(r, "limit")})
	}
}

var allowed = map[string]bool{"name": true}

func (a *app) sorted(w http.ResponseWriter, r *http.Request) {
	sort := r.FormValue("sort")
	if !allowed[sort] {
		sort = "name"
	}
	_ = a.s.List(r.Context(), Filter{Sort: sort})
}

func (a *app) remove(w http.ResponseWriter, r *http.Request) {
	_ = a.s.Find(r.Context(), r.PathValue("id"))
}

func main() {
	var db *sql.DB
	re := &repo{db: db}
	a := &app{svc: &service{re}, s: re}
	http.HandleFunc("POST /orders", a.create)
	http.HandleFunc("GET /orders", a.list())
	http.HandleFunc("GET /sorted", a.sorted)
	http.HandleFunc("DELETE /orders/{id}", a.remove)
}
`

func flowTexts(a *Analyzer) (out []string) {
	for _, f := range a.Flows() {
		s := strings.TrimPrefix(string(f.Entry), "m.") + ": " + f.Value
		if f.Kind != "" {
			s += " (" + f.Kind + ")"
		}
		if f.Text {
			s += " in the text"
		}
		if f.Ruled {
			s += " with a rule"
		}
		s += ", " + f.SQL + " via"
		for _, x := range f.Steps {
			s += " " + x.Path[:1] + fmt.Sprint(x.Line)
		}
		for _, c := range f.Checks {
			s += "; " + c.Text
			if c.Weak {
				s += "?"
			}
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

func TestFlows(t *testing.T) {
	a, st := load(t, inputRepo)
	if st.Mode != analyzer.ModeFull || len(st.Problems) > 0 {
		t.Fatalf("%+v", st)
	}
	want := []string{
		"(app).create: note, writes orders via m59 m62 m38 s21",
		"(app).create: title, writes orders via m59 m62 m38 s21; name == \"\"?; len(name) > 100",
		"(app).create: total (number), writes orders via m59 m62 m38 s21",
		"(app).list: q, reads orders via m68 s34; f.Name != \"\"?",
		"(app).list: sort in the text, reads orders via m68 s32 s34",
		"(app).remove: id, writes orders via m83 s40",
		"(app).sorted: sort in the text, reads orders via m75 m79 s32 s34; allowed[sort]",
	}
	got := flowTexts(a)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestInputMarkers(t *testing.T) {
	head := inputRepo
	base := strings.NewReplacer(` + " ORDER BY " + f.Sort`, "", "Note: in.Note, ", "").Replace(head)
	var got []string
	for _, m := range markers(t, base, head) {
		if strings.Contains(m, "request") {
			got = append(got, m)
		}
	}
	want := []string{
		"input main.go:62 `note` from the request: the code writes orders, and nothing on the way checks it.",
		"input store.go:32 `sort` from the request becomes a part of the SQL text, and nothing on the way compares it with what is allowed.",
	}
	if len(got) != len(want) {
		t.Fatalf("got\n%s", strings.Join(got, "\n"))
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("got  %s\nwant %s", got[i], want[i])
		}
	}
}

func TestFlowsOfTheSavedIndex(t *testing.T) {
	st := &memStore{m: map[string][]byte{}}
	a, _, _ := launch(t, st, "t", inputRepo)
	b, status, _ := launch(t, st, "t", inputRepo)
	if !status.Cached || len(b.Flows()) == 0 || !reflect.DeepEqual(a.Flows(), b.Flows()) {
		t.Errorf("cached %v\n%+v\n%+v", status.Cached, a.Flows(), b.Flows())
	}
}

const frameworkRepo = `
-- go.mod --
module m

go 1.24

require (
	github.com/go-chi/chi/v5 v5.0.0
	github.com/gin-gonic/gin v1.0.0
	google.golang.org/grpc v1.0.0
)
-- vendor/modules.txt --
# github.com/go-chi/chi/v5 v5.0.0
## explicit
github.com/go-chi/chi/v5
# github.com/gin-gonic/gin v1.0.0
## explicit
github.com/gin-gonic/gin
# google.golang.org/grpc v1.0.0
## explicit
google.golang.org/grpc
-- vendor/github.com/go-chi/chi/v5/c.go --
package chi

import "net/http"

type Router interface {
	Post(pattern string, h http.HandlerFunc)
}

func URLParam(r *http.Request, key string) string { return "" }
func NewRouter() Router                            { return nil }
-- vendor/github.com/gin-gonic/gin/g.go --
package gin

type Context struct{}
type Engine struct{}

func (*Engine) POST(path string, h func(*Context)) {}

func (c *Context) Param(key string) string            { return "" }
func (c *Context) GetString(key string) string        { return "" }
func (c *Context) ShouldBindJSON(obj any) error       { return nil }
-- vendor/google.golang.org/grpc/g.go --
package grpc

type ServiceRegistrar interface{ RegisterService() }
type Server struct{}

func (*Server) RegisterService() {}
-- main.go --
package main

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/go-chi/chi/v5"
	"google.golang.org/grpc"
)

var db *sql.DB

func chiHandler(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		return
	}
	db.Exec("UPDATE a SET x = 1 WHERE id = $1", id)
	var stored string
	db.QueryRow("SELECT s FROM a WHERE id = $1", chi.URLParam(r, "slug")).Scan(&stored)
	db.Exec("DELETE FROM b WHERE s = $1", stored)
}

type in struct {
	Email string ` + "`json:\"email\" binding:\"required,email\"`" + `
	Bio   string ` + "`json:\"bio\"`" + `
}

func ginHandler(c *gin.Context) {
	var x in
	if err := c.ShouldBindJSON(&x); err != nil {
		return
	}
	db.Exec("INSERT INTO people (id, email, bio) VALUES ($1, $2, $3)", c.GetString("user"), x.Email, x.Bio)
}

type AddRequest struct{ Title string ` + "`json:\"title,omitempty\"`" + ` }

func (r *AddRequest) GetTitle() string { return r.Title }

type ShopServer interface{ Add(context.Context, *AddRequest) (*AddRequest, error) }

func RegisterShopServer(s grpc.ServiceRegistrar, srv ShopServer) {}

type shop struct{}

func (shop) Add(ctx context.Context, r *AddRequest) (*AddRequest, error) {
	_, err := db.ExecContext(ctx, "INSERT INTO goods (t) VALUES ($1)", r.GetTitle())
	return nil, err
}

func main() {
	r := chi.NewRouter()
	r.Post("/a/{id}", chiHandler)
	(&gin.Engine{}).POST("/gin", ginHandler)
	RegisterShopServer(&grpc.Server{}, shop{})
}
`

// ginRoutes is what a module of a user for gin would be.
type ginRoutes struct{}

func (ginRoutes) Info() entries.Info { return entries.Info{ID: "gin", Name: "gin", Tag: "http"} }
func (ginRoutes) Interests() entries.Interests {
	return entries.Interests{Calls: []entries.Func{{Pkg: "github.com/gin-gonic/gin", Recv: "Engine", Name: "POST"}}}
}
func (ginRoutes) Detect(facts entries.Facts) (out []entries.Found, _ error) {
	for _, f := range facts.Facts {
		out = append(out, entries.Found{Fact: f.ID, Label: "POST /gin", Run: entries.Run{Value: f.Call.Args[1].ID}})
	}
	return out, nil
}

func TestFlowsOfFrameworks(t *testing.T) {
	a := New(t.TempDir())
	a.Modules = append(a.Modules, ginRoutes{})
	st, err := a.Load(t.Context(), fakeSource{head: files(frameworkRepo)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode != analyzer.ModeFull || len(st.Problems) > 0 {
		t.Fatalf("%+v", st)
	}
	want := []string{
		"(shop).Add: title, writes goods via m50 m51",
		"chiHandler: id (number), writes a via m17 m21; strconv.Atoi(chi.URLParam(r, \"id\"))",
		"chiHandler: slug, reads a via m23",
		"ginHandler: bio, writes people via m34 m37",
		"ginHandler: email with a rule, writes people via m34 m37",
	}
	got := flowTexts(a)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
