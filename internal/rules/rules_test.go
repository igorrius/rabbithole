package rules

import (
	"errors"
	"strings"
	"testing"
)

var change = Facts{Functions: []Function{
	{Name: "Create", Pkg: "m/domain/orders", Path: "domain/orders/o.go", Line: 3, EndLine: 9, Change: "added", Uses: []Use{{Pkg: "time", Name: "Now", Kind: "func", Line: 5}}},
	{Name: "TestCreate", Pkg: "m/domain/orders", Path: "domain/orders/o_test.go", Line: 3, EndLine: 9, Test: true, Uses: []Use{{Pkg: "time", Name: "Now", Kind: "func", Line: 5}}},
}, Files: []File{{Path: "domain/orders/o.go", Status: "added"}}}

func TestExample(t *testing.T) {
	r, err := New(t.Context(), Example)
	if err != nil {
		t.Fatal(err)
	}
	if r.Info().Name != "Clock" || r.Info().Description == "" {
		t.Errorf("%+v", r.Info())
	}
	got, err := r.Check(t.Context(), change, nil)
	if err != nil || len(got) != 1 || got[0] != (Found{"domain/orders/o.go", 5, "Create takes the time from time.Now instead of the clock"}) {
		t.Errorf("%+v %v", got, err)
	}
	if !strings.Contains(Guide(), "export function check") {
		t.Error("the guide has no example")
	}
}

func TestBadRules(t *testing.T) {
	const info = `export const info = () => ({name: "x", description: "y"});`
	for name, code := range map[string]string{
		"syntax":         "export function info( {",
		"no check":       info,
		"no name":        `export const info = () => ({description: "y"}); export const check = () => [];`,
		"no description": `export const info = () => ({name: "x"}); export const check = () => [];`,
	} {
		if _, err := New(t.Context(), code); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, code := range map[string]string{
		"throws":       `export const check = () => { throw new Error("oops"); };`,
		"not a list":   `export const check = () => 1;`,
		"never ends":   `export const check = () => { for (;;); };`,
		"far too many": `export const check = () => Array.from({length: 5000}, () => ({path: "domain/orders/o.go", line: 1, text: "x"}));`,
	} {
		r, err := New(t.Context(), info+code)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got, err := r.Check(t.Context(), change, nil); err == nil {
			t.Errorf("%s: no error, %d found", name, len(got))
		}
	}
}

func TestFindingsAreMadeFit(t *testing.T) {
	r, err := New(t.Context(), `export const info = () => ({name: "x".repeat(99), description: "y"});
export const check = () => { console.log("hello"); return [
  {path: "domain/orders/o.go", line: 2, text: "a\nb"}, {path: "elsewhere.go", line: 1, text: "x"},
  {path: "domain/orders/o.go", line: 0, text: "x"}, {path: "domain/orders/o.go", line: 1, text: " "}]; };`)
	if err != nil {
		t.Fatal(err)
	}
	var log []string
	got, err := r.Check(t.Context(), change, func(l string) { log = append(log, l) })
	if err != nil || len(got) != 1 || got[0].Text != "a b" || len(log) != 1 || len([]rune(r.Info().Name)) != maxName {
		t.Errorf("%+v %v %q %q", got, err, log, r.Info().Name)
	}
}

func TestStore(t *testing.T) {
	s := NewStore(t.TempDir())
	id, err := s.Add(t.Context(), Example, "Claude")
	if err != nil || id != "clock" {
		t.Fatalf("%q %v", id, err)
	}
	if err := s.Change(t.Context(), id, strings.Replace(Example, `"Clock"`, `"Time"`, 1), "you"); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(t.Context())
	if err != nil || len(list) != 1 || list[0].Rule.Info().Name != "Time" || list[0].Version != 2 || !list[0].Previous || list[0].By != "you" {
		t.Errorf("%+v %v", list, err)
	}
	if _, err := s.Add(t.Context(), "nonsense(", "you"); !errors.Is(err, ErrInvalid) {
		t.Error(err)
	}
	if err := s.Delete(id); err != nil {
		t.Error(err)
	}
	if list, _ := s.List(t.Context()); len(list) != 0 {
		t.Errorf("%+v", list)
	}
}

func TestLargeChangesComeInParts(t *testing.T) {
	f := Facts{Files: []File{{Path: "a"}, {Path: "big", Added: []Line{{1, strings.Repeat("x", 3000)}}}, {Path: "b", Added: []Line{{1, "x"}}}}}
	for range 10 {
		f.Functions = append(f.Functions, Function{Code: strings.Repeat("x", 600)})
	}
	n := 0
	list := parts(f, 2500)
	for _, p := range list {
		n += len(p.Functions)
	}
	if len(list) != 6 || n != 10 || len(list[0].Files) != 3 || len(list[0].Files[1].Added) != 0 || len(list[0].Files[2].Added) != 1 || len(list[1].Files) != 0 {
		t.Errorf("%d parts with %d functions: %+v", len(list), n, list[0].Files)
	}
}

func TestLanguages(t *testing.T) {
	const each = `export const check = ({functions}) => functions.map((f) => ({path: f.path, line: f.line, text: f.language || "go"}));`
	facts := Facts{Functions: []Function{
		{Name: "Create", Path: "o.go", Line: 3},
		{Name: "load", Path: "api.ts", Line: 4, Language: "ts"},
	}}
	for info, want := range map[string]string{
		`({name: "x", description: "y"})`:                         "go",
		`({name: "x", description: "y", languages: ["ts"]})`:      "ts",
		`({name: "x", description: "y", languages: ["go","ts"]})`: "go ts",
	} {
		r, err := New(t.Context(), "export const info = () => "+info+";\n"+each)
		if err != nil {
			t.Fatal(err)
		}
		got, err := r.Check(t.Context(), facts, nil)
		var text []string
		for _, f := range got {
			text = append(text, f.Text)
		}
		if err != nil || strings.Join(text, " ") != want {
			t.Errorf("%s: %q %v", info, text, err)
		}
	}
}
