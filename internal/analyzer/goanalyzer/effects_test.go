package goanalyzer

import (
	"reflect"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
)

func TestSQLEffects(t *testing.T) {
	for sql, want := range map[string]string{
		"SELECT id FROM orders o JOIN users u ON u.id = o.user_id":                                    "reads orders, reads users",
		"-- name: CreateOrder :one\nINSERT INTO orders (id) VALUES ($1) RETURNING id":                 "writes orders",
		"update \"shop\".orders as o set total = $1 where id in (select id from drafts)":              "writes shop.orders, reads drafts",
		"DELETE FROM orders WHERE id = $1":                                                            "writes orders",
		"WITH late AS (SELECT id FROM orders), x AS (SELECT 1) SELECT * FROM late JOIN users ON true": "reads orders, reads users",
		"SELECT id FROM orders FOR UPDATE":                                                            "reads orders",
		"INSERT INTO %s (id) VALUES (1)":                                                              "writes a table chosen at run time",
		"ALTER TABLE orders ADD COLUMN x int":                                                         "changes the schema",
		"Update the order":                                                                            "",
		"orders":                                                                                      "",
	} {
		if got := strings.Join(codeindex.SQLEffects(sql), ", "); got != want {
			t.Errorf("%s: %q, want %q", sql, got, want)
		}
	}
}

const effectsRepo = `
-- go.mod --
module m

go 1.24

require (
	github.com/IBM/sarama v1.0.0
	example.org/team/rates v1.0.0
)
-- vendor/modules.txt --
# example.org/team/rates v1.0.0
## explicit
example.org/team/rates
# github.com/IBM/sarama v1.0.0
## explicit
github.com/IBM/sarama
-- vendor/example.org/team/rates/r.go --
package rates

import "context"

type Desk struct{}

func (Desk) Ask(context.Context) {}
func (Desk) Name() string        { return "" }
-- vendor/github.com/IBM/sarama/s.go --
package sarama

type ProducerMessage struct{ Topic string }
type SyncProducer interface{ SendMessage(*ProducerMessage) (int32, int64, error) }
-- main.go --
package main

import (
	"context"
	"database/sql"
	"net/http"
	"os"
	"os/exec"

	"example.org/team/rates"
	"github.com/IBM/sarama"
)

const insert = "INSERT INTO orders (id) VALUES ($1)"

var byID = "SELECT id FROM orders WHERE id = $1"

type store interface{ save(context.Context) error }

type db struct{ *sql.DB }

func (d db) save(ctx context.Context) error {
	_, err := d.ExecContext(ctx, insert)
	return err
}

type app struct {
	s store
	p sarama.SyncProducer
}

func (a *app) create(w http.ResponseWriter, r *http.Request) {
	_ = a.s.save(r.Context())
	notify(a.p)
}

func notify(p sarama.SyncProducer) {
	_, _, _ = p.SendMessage(&sarama.ProducerMessage{Topic: "orders.created"})
}

func (a *app) show(w http.ResponseWriter, r *http.Request) {
	_, _ = http.Get("https://rates.example.com/usd?x=1")
	_ = os.Getenv("RATES")
	_ = exec.Command("convert", "x").Run()
	_ = os.Remove("x")
	rates.Desk{}.Ask(r.Context())
	println(rates.Desk{}.Name())
}

func query(d *sql.DB, table string) {
	_, _ = d.Query(byID)
	_, _ = d.Query("SELECT" + " 1 FROM " + table)
}

func main() {
	a := &app{s: db{}}
	http.HandleFunc("POST /orders", a.create)
	http.HandleFunc("GET /orders", a.show)
	query(nil, "x")
}
`

func TestEffects(t *testing.T) {
	a, st := load(t, effectsRepo)
	if st.Mode != analyzer.ModeFull {
		t.Fatalf("%+v", st)
	}
	get := func(id analyzer.SymbolID) (out []string) {
		for _, e := range a.Effects(id) {
			out = append(out, e.Kind+": "+e.Text+" in "+e.At.Name)
		}
		return out
	}
	for id, want := range map[analyzer.SymbolID][]string{
		"m.(app).create": {"database: writes orders in db.save", "message: sends messages to orders.created in notify"},
		"m.(app).show":   {"service: calls https://rates.example.com/usd in app.show", "setting: reads the environment variable RATES in app.show", "program: runs convert in app.show", "file: deletes files in app.show", "library: calls rates.Desk.Ask in app.show"},
		"m.main":         {"database: reads orders in query", "database: runs SQL that is put together at run time in query"},
	} {
		if got := get(id); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", id, got, want)
		}
	}
}

func TestEffectsOfTheSavedIndex(t *testing.T) {
	st := &memStore{m: map[string][]byte{}}
	const code = "-- go.mod --\nmodule m\n\ngo 1.24\n-- a.go --\npackage m\n\nimport \"os\"\n\nfunc A() { b() }\nfunc b() { _ = os.Remove(\"x\") }\n"
	launch(t, st, "t", code)
	b, status, _ := launch(t, st, "t", code)
	if got := b.Effects("m.A"); !status.Cached || len(got) != 1 || got[0].Line != 6 {
		t.Errorf("cached %v, %+v", status.Cached, got)
	}
}
