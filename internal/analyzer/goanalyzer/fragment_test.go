package goanalyzer

import (
	"bytes"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

const fragmentSrc = `package p

// Provider builds handlers.
func Provider() Maker[*handlers.Orders] {
	return func(i *Injector) (*handlers.Orders, error) {
		return handlers.NewOrders(Must[app.Service](i)), nil // why
	}
}

func (s *S) run(ctx context.Context, name string) {
	a := s.d.store.Load(ctx, "їжак", name)
	b := a + 1
	if b > 2 {
		stop()
	}

}

type T struct{ Size int }
`

// place finds the only occurrence of a marked text: "app.|Service" is the place of "|".
func place(t *testing.T, src, marked string) analyzer.Place {
	t.Helper()
	text := strings.ReplaceAll(marked, "|", "")
	if strings.Count(src, text) != 1 {
		t.Fatalf("%q is there %d times", text, strings.Count(src, text))
	}
	off := strings.Index(src, text) + strings.Index(marked, "|")
	before := src[:off]
	return analyzer.Place{Line: strings.Count(before, "\n") + 1, Col: off - strings.LastIndexByte(before, '\n')}
}

func cut(src string, f analyzer.Fragment) string {
	at := func(p analyzer.Place) int {
		lines := strings.SplitAfter(src, "\n")
		return len(strings.Join(lines[:p.Line-1], "")) + p.Col - 1
	}
	return src[at(f.From):at(f.To)]
}

func TestFragments(t *testing.T) {
	a := New("")
	for _, tt := range []struct {
		from, to string   // "" as to: a click
		want     []string // the beginning of the ladder
	}{
		// A click takes the whole name with what it belongs to.
		{"Must[app.Ser|vice]", "", []string{"app.Service", "Must[app.Service]", "Must[app.Service](i)", "handlers.NewOrders(Must[app.Service](i))"}},
		{"Must[|app.Service]", "", []string{"app", "app.Service"}},
		{"Must[app.Service|]", "", []string{"app.Service"}},
		{"handlers.NewOr|ders(", "", []string{"handlers.NewOrders", "handlers.NewOrders(Must[app.Service](i))", "return handlers.NewOrders(Must[app.Service](i)), nil"}},
		{"s.d.sto|re.Load", "", []string{"s.d.store", "s.d.store.Load", `s.d.store.Load(ctx, "їжак", name)`, `a := s.d.store.Load(ctx, "їжак", name)`}},
		{`"їж|ак"`, "", []string{`"їжак"`, `s.d.store.Load(ctx, "їжак", name)`}},
		{"b |:= a", "", []string{"b := a + 1"}},
		{"i|f b > 2", "", []string{"if b > 2 {\n\t\tstop()\n\t}"}},
		{"Si|ze int", "", []string{"Size", "Size int"}},
		// A selection that cuts something in half grows to whole pieces.
		{"handlers.NewOr|ders(", "Must[app.Ser|vice]", []string{"handlers.NewOrders(Must[app.Service](i))"}},
		{"s.d.store.Lo|ad(", "s.d.store.Loa|d(", []string{"s.d.store.Load"}},
		{"a := s.d|.store", "b := a |+ 1", []string{"a := s.d.store.Load(ctx, \"їжак\", name)\n\tb := a + 1"}},
		{"|\ta := s", "name)|\n\tb", []string{`a := s.d.store.Load(ctx, "їжак", name)`}},
		// Nothing is there.
		{"// wh|y", "", nil},
		{"// Prov|ider builds", "", nil},
		{"\t}\n|\n}", "", nil},
	} {
		t.Run(tt.from+" "+tt.to, func(t *testing.T) {
			from := place(t, fragmentSrc, tt.from)
			to := from
			if tt.to != "" {
				to = place(t, fragmentSrc, tt.to)
			}
			got := a.Fragments("a.go", []byte(fragmentSrc), from, to)
			if tt.want == nil && len(got) != 0 {
				t.Fatalf("got %q", cut(fragmentSrc, got[0]))
			}
			if len(got) < len(tt.want) {
				t.Fatalf("only %d levels", len(got))
			}
			for i, w := range tt.want {
				if s := cut(fragmentSrc, got[i]); s != w {
					t.Errorf("level %d: got %q, want %q", i, s, w)
				}
			}
		})
	}
}

func TestFragmentNames(t *testing.T) {
	a := New("")
	at := place(t, fragmentSrc, "Must[app.|Service]")
	l := a.Fragments("a.go", []byte(fragmentSrc), at, at)
	// What "definition" means for each level.
	if l[0].Name != at {
		t.Errorf("selector: %+v", l[0])
	}
	if want := place(t, fragmentSrc, "handlers.|NewOrders("); l[3].Name != want {
		t.Errorf("call: %+v, want %+v", l[3].Name, want)
	}
	last := l[len(l)-1]
	if last.Kind != "function" || last.Name != place(t, fragmentSrc, "func |Provider()") {
		t.Errorf("function: %+v", last)
	}
}

func TestFragmentsOfBrokenCode(t *testing.T) {
	a := New("")
	src := "package p\n\nfunc f() {\n\tx := foo.Bar(1\n}\n"
	at := place(t, src, "foo.B|ar")
	if l := a.Fragments("a.go", []byte(src), at, at); len(l) == 0 || cut(src, l[0]) != "foo.Bar" {
		t.Errorf("%+v", l)
	}
	for _, p := range []analyzer.Place{{}, {Line: 99, Col: 1}, {Line: 1, Col: 999}, {Line: -1, Col: -1}} {
		a.Fragments("a.go", []byte(src), p, p)
		a.Fragments("a.go", bytes.Repeat([]byte("{"), 10), p, at)
	}
	a.Fragments("a.go", nil, at, at)
}
