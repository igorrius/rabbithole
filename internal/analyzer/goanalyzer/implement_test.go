package goanalyzer

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
)

const storesFixture = `
-- go.mod --
module m

go 1.24
-- orders/orders.go --
package orders

import (
	"io"
	"net/http"
)

type Order struct{ ID int }

type Store interface {
	io.Closer
	Put(o Order) error
}

type Doer interface {
	Do(r *http.Request) (*http.Response, error)
}

type Repo[T any] interface {
	Get(id int) (T, error)
}

type Lonely interface{ Nobody() }

type Same = Store

type Service struct {
	Store  Store
	Client Doer
	Orders Repo[Order]
}

func (s *Service) Save(o Order) error {
	defer s.Store.Close()
	_, _ = s.Client.Do(nil)
	_, _ = s.Orders.Get(1)
	return s.Store.Put(o)
}

func Copy(w io.Writer) { _, _ = w.Write(nil) }
-- orders/orders_test.go --
package orders

type fake struct{}

func (fake) Put(Order) error { return nil }
func (fake) Close() error    { return nil }

var _ Store = fake{}
-- memory/memory.go --
package memory

import "m/orders"

type base struct{}

func (*base) Close() error { return nil }

type Memory struct{ base }

func (m *Memory) Put(o orders.Order) error { return nil }

// Logged passes everything on.
type Logged struct{ orders.Store }

// Almost has the name but not the type.
type Almost struct{ base }

func (Almost) Put(id int) error { return nil }

type Table[T any] struct{ rows map[int]T }

func (t *Table[T]) Get(id int) (T, error) { return t.rows[id], nil }

type Buffer struct{}

func (Buffer) Write(p []byte) (int, error) { return len(p), nil }
-- main.go --
package main

import (
	"net/http"

	"m/memory"
	"m/orders"
)

func main() {
	s := orders.Service{Store: &memory.Memory{}, Client: http.DefaultClient, Orders: &memory.Table[orders.Order]{}}
	_ = s.Save(orders.Order{})
}
`

// implementations lists what implements what a name stands for.
func implementations(t *testing.T, a *Analyzer, archive, file, code, name string) string {
	t.Helper()
	for i, l := range strings.Split(files(archive)[file], "\n") {
		if !strings.Contains(l, code) {
			continue
		}
		s, ok := a.Definition(file, i+1, strings.Index(l, code)+strings.Index(code, name)+1)
		if !ok {
			t.Fatalf("no definition of %s in %q", name, l)
		}
		list, err := a.Implementations(s.ID)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, x := range list {
			out = append(out, strings.TrimPrefix(string(x.ID), "m/"))
		}
		return strings.Join(out, ", ")
	}
	t.Fatalf("%s has no %q", file, code)
	return ""
}

func TestImplementations(t *testing.T) {
	a, st := load(t, storesFixture)
	if st.Mode != analyzer.ModeFull {
		t.Fatalf("%+v", st)
	}
	const file = "orders/orders.go"
	for _, tt := range []struct{ about, code, name, want string }{
		{"a call through an interface", "s.Store.Put(o)", "Put", "memory.(Memory).Put, orders.(fake).Put"},
		{"its declaration", "Put(o Order) error", "Put", "memory.(Memory).Put, orders.(fake).Put"},
		{"the interface", "type Store interface", "Store", "memory.Memory, memory.Logged, orders.fake"},
		{"an alias of it", "type Same = Store", "Same", "memory.Memory, memory.Logged, orders.fake"},
		{"a method from an embedded struct", "s.Store.Close()", "Close", "memory.(base).Close, orders.(fake).Close"},
		{"a type of a library", "s.Client.Do(nil)", "Do", "(*net/http.Client).Do"},
		{"a generic type", "s.Orders.Get(1)", "Get", "memory.(Table).Get"},
		{"a generic interface", "type Repo[T any]", "Repo", "memory.Table"},
		{"an interface of a library", "w.Write(nil)", "Write", "memory.(Buffer).Write"},
		{"nobody", "type Lonely interface", "Lonely", ""},
		{"no interface", "type Service struct", "Service", ""},
	} {
		if got := implementations(t, a, storesFixture, file, tt.code, tt.name); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.about, got, tt.want)
		}
	}

	var marks []string
	for _, x := range a.Implemented(file) {
		marks = append(marks, fmt.Sprintf("%d %s %d", x.Symbol.Loc.Line, x.Symbol.Name, len(x.By)))
	}
	if want := []string{"10 Store 3", "12 Put 2", "15 Doer 1", "16 Do 1", "19 Repo 1", "20 Get 1"}; !slices.Equal(marks, want) {
		t.Errorf("marks %q", marks)
	}

	data, err := a.Encode()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := codeindex.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := saved.Implementations("m/orders.Store"); len(got) != 3 || len(saved.Implemented(file)) != len(marks) {
		t.Errorf("lost when saved: %+v", got)
	}
}
