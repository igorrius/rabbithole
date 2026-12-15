package goanalyzer

import (
	"fmt"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

const namesFixture = `
-- go.mod --
module m

go 1.24
-- app/app.go --
package app

import (
	"errors"
	"strings"

	"m/flags"
	"m/store"
)

var ErrSetup = errors.New("setup")

type Service struct {
	store *store.Client
	limit int
}

func (s *Service) Run(name string) error {
	total := s.limit + flags.Max
	if total == 0 {
		return ErrSetup
	}
	_ = strings.ToUpper(name)
	return s.store.Save(total)
}

func (s *Service) Close() {}
func helper()             {}
-- app/other.go --
package app

import (
	fl "m/flags"
	"m/wire/v2"
)

func other() int { return fl.Max + wire.Size }
-- wire/v2/wire.go --
package wire

const Size = 1
-- store/store.go --
package store

type Client struct{ limit int }

func New() *Client                  { return nil }
func (c *Client) Save(n int) error  { return nil }
func (c *Client) Close()            {}
func helper()                       {}
-- flags/flags.go --
package flags

const Max = 1

type Client struct{}

func New() *Client { return nil }
-- store/store_test.go --
package store

import "testing"

type Fake struct{}

func (Fake) Save(n int) error { return nil }
func TestSave(t *testing.T)   {}
`

func TestResolve(t *testing.T) {
	a, _ := load(t, namesFixture)
	const run = "m/app.(Service).Run"
	for _, tt := range []struct{ near, name, want string }{
		// What the code being explained mentions is meant, down to fields and locals.
		{run, "ErrSetup", "m/app.ErrSetup"},
		{run, "Max", "m/flags.Max"},
		{run, "flags.Max", "m/flags.Max"},
		{run, "limit", "app/app.go:15:limit"},
		{run, "s.limit", "app/app.go:15:limit"},
		{run, "total", "app/app.go:19:total"},
		{run, "Save", "m/store.(Client).Save"},
		{run, "s.store.Save(total)", "m/store.(Client).Save"},
		{run, "s.store", "app/app.go:14:store"}, // not the package
		{run, "strings.ToUpper", "strings.ToUpper"},
		{run, "Run", run},
		// An import may have a name of its own.
		{"m/app.other", "fl.Max", "m/flags.Max"},
		{"m/app.other", "wire.Size", "m/wire/v2.Size"},
		{"", "wire.Size", "m/wire/v2.Size"},
		{"", "flags", ""},
		// The forms people and models write.
		{"", "app.Service.Run", run},
		{"", "Service.Run()", run},
		{"", "(*Service).Run", run},
		{"", "*store.Client", "m/store.Client"},
		{"", "&app.Service{}", "m/app.Service"},
		{"", "[]*store.Client", "m/store.Client"},
		{"", "Client.limit", "store/store.go:3:limit"},
		// The same file and package come before the rest.
		{run, "Close", "m/app.(Service).Close"},
		{run, "helper", "m/app.helper"},
		{run, "Service.Close", "m/app.(Service).Close"},
		{run, "Client.Close", "m/store.(Client).Close"},
		// A private name of another package, when there is nothing closer.
		{"m/store.Client", "other", "m/app.other"},
		// Several equally good ones are all offered, production code first.
		{"", "New", "m/flags.New m/store.New"},
		{"", "Client", "m/flags.Client m/store.Client"},
		{"", "Save", "m/store.(Client).Save"},
		{"", "Fake", "m/store.Fake"},
		// Not names, unknown names, and names of something else.
		{run, "nope", ""}, {run, "", ""}, {run, "a + b", ""}, {run, "if err != nil", ""}, {run, "go test ./...", ""},
		{run, "os.Max", ""}, {run, "error", ""}, {run, "--tools", ""}, {run, "Max: 1", ""}, {"", "total", ""}, {"", "limit", ""},
		{"m/does/not.Exist", "Max", "m/flags.Max"},
	} {
		t.Run(tt.near+" "+tt.name, func(t *testing.T) {
			var got []string
			for _, s := range a.Resolve(tt.name, analyzer.SymbolID(tt.near)) {
				got = append(got, string(s.ID))
			}
			if strings.Join(got, " ") != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestResolveLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString("-- go.mod --\nmodule m\n")
	for i := range 60 {
		fmt.Fprintf(&b, "-- p%d/p.go --\npackage p%d\n\nfunc New() {}\n", i, i)
	}
	a, _ := load(t, b.String())
	if n := len(a.Resolve("New", "")); n != maxNames {
		t.Errorf("%d candidates", n)
	}
	if got := a.Resolve("p7.New", ""); len(got) != 1 || got[0].ID != "m/p7.New" {
		t.Errorf("%+v", got)
	}
}
