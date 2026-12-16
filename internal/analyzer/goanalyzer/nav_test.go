package goanalyzer

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

const navFixture = `
-- go.mod --
module m

go 1.24
-- a/a.go --
package a

import (
	"strings"

	"m/b"
)

type Saver interface{ Save(q int) error }

func Run(s Saver, cfg b.Config) {
	total := cfg.Max + b.Add(1, 2)
	_ = s.Save(total)
	_ = strings.ToUpper("кількість") + b.Name
}
-- b/b.go --
package b

type Config struct {
	Max int
}

var Name = "x"

func Add(x, y int) int { return x + y }

func (c *Config) Save(q int) error { return nil }

func use() { _ = Add(Add(1, 2), 3) }
-- b/b_test.go --
package b

import "testing"

func TestAdd(t *testing.T) { _ = Add(1, 1) }
-- c/c.go --
package c

import (
	"m/a"
	"m/b"
)

func Wire() { a.Run(&b.Config{}, b.Config{}) }
`

// at finds the byte column of the n-th occurrence of needle on a line.
func at(t *testing.T, archive, file string, line int, needle string) int {
	t.Helper()
	i := strings.Index(strings.Split(files(archive)[file], "\n")[line-1], needle)
	if i < 0 {
		t.Fatalf("%s:%d has no %q", file, line, needle)
	}
	return i + 1
}

func TestDefinition(t *testing.T) {
	a, _ := load(t, navFixture)
	tests := []struct {
		name, file string
		line       int
		needle     string
		shift      int
		want       string
	}{
		{"call across packages", "a/a.go", 12, "Add", 0, "func m/b.Add b/b.go:9"},
		{"last byte", "a/a.go", 12, "Add", 2, "func m/b.Add b/b.go:9"},
		{"just after", "a/a.go", 12, "Add", 3, "func m/b.Add b/b.go:9"},
		{"package qualifier", "a/a.go", 12, "b.Add", 0, "package a/a.go:6:b a/a.go:6"},
		{"interface method", "a/a.go", 13, "Save", 0, "method a/a.go:9:Save a/a.go:9"},
		{"struct field", "a/a.go", 12, "Max", 0, "field b/b.go:4:Max b/b.go:4"},
		{"local variable", "a/a.go", 13, "total", 0, "local a/a.go:12:total a/a.go:12"},
		{"parameter", "a/a.go", 13, "s.Save", 0, "local a/a.go:11:s a/a.go:11"},
		{"type in signature", "a/a.go", 11, "Config", 0, "type m/b.Config b/b.go:3"},
		{"after non-ASCII text", "a/a.go", 14, "Name", 0, "var m/b.Name b/b.go:7"},
		{"declaration itself", "b/b.go", 9, "Add", 0, "func m/b.Add b/b.go:9"},
		{"method declaration", "b/b.go", 11, "Save", 0, "method m/b.(Config).Save b/b.go:11"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, ok := a.Definition(tt.file, tt.line, at(t, navFixture, tt.file, tt.line, tt.needle)+tt.shift)
			if got := fmt.Sprintf("%s %s %s:%d", s.Kind, s.ID, s.Loc.Path, s.Loc.Line); !ok || got != tt.want {
				t.Errorf("got %q (%v), want %q", got, ok, tt.want)
			}
		})
	}
	for name, p := range map[string][2]int{"whitespace": {12, 1}, "blank line": {10, 1}, "keyword": {11, 2}, "past the end": {999, 1}} {
		if s, ok := a.Definition("a/a.go", p[0], p[1]); ok {
			t.Errorf("%s: found %+v", name, s)
		}
	}
	if _, ok := a.Definition("nope.go", 1, 1); ok {
		t.Error("unknown file resolved")
	}
}

func TestDefinitionStdlib(t *testing.T) {
	a, _ := load(t, navFixture)
	s, ok := a.Definition("a/a.go", 14, at(t, navFixture, "a/a.go", 14, "ToUpper"))
	if !ok || !s.Loc.External || s.Loc.Path != "lib:std/strings/strings.go" || s.Loc.Line == 0 || s.Signature != "func strings.ToUpper(s string) string" {
		t.Errorf("got %+v, %v", s, ok)
	}
	if s, ok := a.Definition("b/b.go", 11, at(t, navFixture, "b/b.go", 11, "error")); !ok || !s.Loc.External {
		t.Errorf("error: %+v, %v", s, ok)
	}
}

func TestDefinitionInBrokenPackage(t *testing.T) {
	broken := navFixture + "-- d/d.go --\npackage d\n\nimport \"m/b\"\n\nfunc D() int { b.Add(1, 2); return nope }\n"
	a, _ := load(t, broken)
	if s, ok := a.Definition("d/d.go", 5, at(t, broken, "d/d.go", 5, "Add")); !ok || s.ID != "m/b.Add" {
		t.Errorf("got %+v, %v", s, ok)
	}
	if s, ok := a.Definition("d/d.go", 5, at(t, broken, "d/d.go", 5, "nope")); ok {
		t.Errorf("unresolved identifier found %+v", s)
	}
}

func refs(a *Analyzer, id analyzer.SymbolID, limit int) ([]string, int) {
	locs, total := a.References(id, limit)
	var out []string
	for _, l := range locs {
		out = append(out, fmt.Sprintf("%s:%d", l.Path, l.Line))
	}
	return out, total
}

func TestReferences(t *testing.T) {
	a, _ := load(t, navFixture)
	for id, want := range map[analyzer.SymbolID][]string{
		"m/b.Add":           {"a/a.go:12", "b/b.go:13", "b/b_test.go:5"},
		"m/b.(Config).Save": {"a/a.go:13"}, // through the interface
		"b/b.go:4:Max":      {"a/a.go:12"},
		"a/a.go:12:total":   {"a/a.go:13"},
		"a/a.go:9:Save":     {"a/a.go:13"},
		"m/does/not.Exist":  nil,
	} {
		got, total := refs(a, id, 10)
		if !reflect.DeepEqual(got, want) || total != len(want) {
			t.Errorf("%s: %q total %d, want %q", id, got, total, want)
		}
	}
	if got, total := refs(a, "m/b.Add", 1); len(got) != 1 || total != 3 {
		t.Errorf("limited: %q, total %d", got, total)
	}
	if s, ok := a.Symbol("b/b.go:4:Max"); !ok || s.Kind != analyzer.KindField || s.Name != "Max" {
		t.Errorf("field symbol = %+v, %v", s, ok)
	}
}

const aliasFixture = `
-- go.mod --
module m

go 1.24
-- guardrail/service.go --
package guardrail

type Service struct{}

type List[T any] struct{}
-- app/app.go --
package app

import (
	"strings"

	"m/guardrail"
)

type Service = guardrail.Service

type Same = Service

type Names = guardrail.List[string]

type Builder = strings.Builder

type ID = string

type Own struct{}
-- use/use.go --
package use

import (
	core "m/app"
	"m/guardrail"
)

func Run(a core.Service, b core.Same, c core.Names, d core.Builder, e core.ID, f core.Own, g guardrail.Service) {}
`

func TestDefinitionOfAlias(t *testing.T) {
	a, _ := load(t, aliasFixture)
	for needle, want := range map[string]string{
		"Service,": "m/app.Service -> m/guardrail.Service",
		"Same":     "m/app.Same -> m/guardrail.Service", // to the end of the chain
		"Names":    "m/app.Names -> m/guardrail.List",
		"Builder":  "m/app.Builder -> strings.Builder",
		"ID":       "m/app.ID -> string",
		"Own":      "m/app.Own -> ",
	} {
		s, ok := a.Definition("use/use.go", 8, at(t, aliasFixture, "use/use.go", 8, needle))
		if got := fmt.Sprintf("%s -> %s", s.ID, s.AliasOf); !ok || got != want {
			t.Errorf("%s: got %q (%v), want %q", needle, got, ok, want)
		}
		if s.AliasOf != "" {
			if _, ok := a.Symbol(s.AliasOf); !ok {
				t.Errorf("%s: no symbol for %s", needle, s.AliasOf)
			}
		}
	}
}

func TestDefinitionOfPackageName(t *testing.T) {
	a, _ := load(t, aliasFixture)
	for needle, want := range map[string]string{
		"core":      `package core m/app: import core "m/app"`,
		"guardrail": `package guardrail m/guardrail: import "m/guardrail"`,
	} {
		s, ok := a.Definition("use/use.go", 8, at(t, aliasFixture, "use/use.go", 8, needle))
		if got := fmt.Sprintf("%s %s %s: %s", s.Kind, s.Name, s.Pkg, s.Signature); !ok || got != want {
			t.Errorf("%s: got %q (%v), want %q", needle, got, ok, want)
		}
	}
}

func TestTypeUses(t *testing.T) {
	const archive = `
-- go.mod --
module m

go 1.24
-- a/a.go --
package a

import "strings"

type Provider interface{ Name() string }

type Perm string

type Granting struct {
	inner Provider
	perms []Perm
	next  *Granting
	b     strings.Builder
}

func New(p Provider) *Granting { return nil }
`
	a, _ := load(t, archive)
	var got []string
	for _, e := range a.TypeUses("m/a.Granting") {
		got = append(got, fmt.Sprintf("%s %s:%d", e.To, e.Kind, e.Site.Line))
	}
	if want := []string{"m/a.Provider use:10", "m/a.Perm use:11"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	// Routes lead through code, not through declarations.
	if c := a.Callees("m/a.Granting"); len(c) != 0 {
		t.Errorf("a type calls %+v", c)
	}
	for _, e := range a.Callers("m/a.Provider") {
		if e.From == "m/a.Granting" {
			t.Errorf("a type is a caller: %+v", e)
		}
	}
}

func TestFind(t *testing.T) {
	a, _ := load(t, navFixture)
	var got []string
	for _, s := range a.Find("ADD", 10) {
		got = append(got, s.Name)
	}
	if strings.Join(got, " ") != "Add TestAdd" {
		t.Errorf("got %q", got)
	}
	if n := len(a.Find("", 2)); n != 2 {
		t.Errorf("limit: %d", n)
	}
}

func TestAt(t *testing.T) {
	a, _ := load(t, navFixture)
	if s, ok := a.At("a/a.go", 13); !ok || s.ID != "m/a.Run" {
		t.Errorf("%+v, %v", s, ok)
	}
	if s, ok := a.At("a/a.go", 1); ok {
		t.Errorf("found %+v", s)
	}
}

func TestOccurrences(t *testing.T) {
	src := "-- go.mod --\nmodule m\n\ngo 1.24\n-- a/a.go --\npackage a\n\nconst Max = 3\n\nfunc F(n int) int {\n\tif n > Max {\n\t\treturn Max\n\t}\n\tMax := n // another one\n\treturn Max\n}\n"
	a, _ := load(t, src)
	show := func(line, col int) string {
		var out []string
		for _, s := range a.Occurrences("a/a.go", line, col) {
			out = append(out, fmt.Sprintf("%d:%d-%d", s.Line, s.Col, s.End))
		}
		return strings.Join(out, " ")
	}
	for at, want := range map[[2]int]string{
		{3, 7}:  "3:7-10 6:9-12 7:10-13",
		{6, 10}: "3:7-10 6:9-12 7:10-13",
		{9, 2}:  "9:2-5 10:9-12", // the same name, but not the same thing
		{4, 1}:  "",
		{5, 1}:  "",
	} {
		if got := show(at[0], at[1]); got != want {
			t.Errorf("%v: %q, want %q", at, got, want)
		}
	}
}

func TestMentions(t *testing.T) {
	a, _ := load(t, `
-- go.mod --
module m

go 1.24
-- a.go --
package m

import "time"

type Clock struct{ at time.Time }

func (c *Clock) Now() time.Time {
	local := time.Now()
	return local.Add(1).Add(time.Since(c.at))
}
`)
	var got []string
	for _, u := range a.Mentions("a.go", 7, 10) {
		got = append(got, fmt.Sprintf("%d %s %s %s", u.Line, u.Symbol.Kind, u.Symbol.Pkg, u.Symbol.Name))
	}
	want := "7 type m Clock; 7 type time Time; 8 func time Now; 9 method time Add; 9 method time Add; 9 func time Since; 9 field m at"
	if strings.Join(got, "; ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, "; "), want)
	}
	if f := a.Functions(); len(f) != 1 || f[0].Name != "Clock.Now" {
		t.Errorf("%+v", f)
	}
}
