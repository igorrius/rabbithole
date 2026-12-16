package several

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/analyzer/structure"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/lang"
)

type files map[string]string

func (files) Export(context.Context, string) error { return nil }
func (f files) Files(_ context.Context, want func(string) bool) (map[string][]byte, error) {
	out := map[string][]byte{}
	for p, text := range f {
		if want(p) {
			out[p] = []byte(text)
		}
	}
	return out, nil
}
func (files) BaseFiles(context.Context, string, func(string) bool) (map[string][]byte, error) {
	return nil, nil
}

func language(t *testing.T, id string) lang.Language {
	t.Helper()
	for _, l := range lang.All() {
		if l.ID == id {
			return l
		}
	}
	t.Fatal(id)
	return lang.Language{}
}

func part(t *testing.T, id string) Part {
	l := language(t, id)
	return Part{l, structure.New(l)}
}

// broken is a language that does not work.
type broken struct {
	analyzer.Analyzer
	crash bool
}

func (b broken) Load(context.Context, analyzer.Source, func(analyzer.Progress)) (analyzer.Status, error) {
	if b.crash {
		panic("oh")
	}
	return analyzer.Status{}, errors.New("no compiler")
}

var both = files{"web/a.ts": "export function save() {\n  return 1;\n}\n", "srv/a.py": "def save():\n    return 1\n\ndef save_all():\n    return 2\n"}

func diff(t *testing.T, paths ...string) []diffparse.FileDiff {
	t.Helper()
	var b strings.Builder
	for _, p := range paths {
		b.WriteString("diff --git a/" + p + " b/" + p + "\nnew file mode 100644\n--- /dev/null\n+++ b/" + p + "\n@@ -0,0 +1 @@\n+x\n")
	}
	out, err := diffparse.Parse([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func quiet(analyzer.Progress) {}

func TestEveryQuestionGoesToItsLanguage(t *testing.T) {
	a := New(part(t, "ts"), part(t, "py"))
	change := diff(t, "web/a.ts", "srv/a.py")
	a.Touched(change)
	st, err := a.Load(t.Context(), both, quiet)
	if err != nil || len(st.Languages) != 2 || st.Mode != analyzer.ModeStructure {
		t.Fatalf("%+v %v", st, err)
	}
	if s, ok := a.Symbol("py:srv/a.py#save"); !ok || s.Loc.Path != "srv/a.py" {
		t.Errorf("%+v", s)
	}
	if s, ok := a.At("web/a.ts", 2); !ok || s.ID != "ts:web/a.ts#save" {
		t.Errorf("%+v", s)
	}
	if _, ok := a.At("a.rb", 1); ok {
		t.Error("a file of an unknown language has declarations")
	}
	if _, ok := a.Symbol("example.com/x.Save"); ok {
		t.Error("there is no Go here")
	}
	if l := a.Find("save", 2); len(l) != 2 || l[0].Name != "save" || l[1].Name != "save" {
		t.Errorf("the closest matches of both languages come first: %+v", l)
	}
	if l := a.Resolve("save", "py:srv/a.py#save_all"); len(l) != 1 || l[0].Pkg != "srv" {
		t.Errorf("the language of the text comes first: %+v", l)
	}
	if l := a.Resolve("save", ""); len(l) != 2 {
		t.Errorf("%+v", l)
	}
	list, err := a.ChangedSymbols(t.Context(), change)
	if err != nil || len(list) != 2 || list[0].Pkg != "srv" || list[1].Pkg != "web" {
		t.Errorf("%+v %v", list, err)
	}
	if m := a.Measures(list); len(m) != 2 {
		t.Errorf("%+v", m)
	}
	if len(a.Functions()) != 3 || a.Effects("ts:web/a.ts#save") != nil || a.Mentions("a.rb", 1, 9) != nil {
		t.Error("optional questions")
	}
}

func TestOnlyTouchedLanguagesAreRead(t *testing.T) {
	a := New(part(t, "ts"), part(t, "py"))
	a.Touched(diff(t, "web/a.ts", "README.md"))
	st, err := a.Load(t.Context(), both, quiet)
	if err != nil || len(st.Languages) != 1 || st.Languages[0].ID != "ts" {
		t.Errorf("%+v %v", st, err)
	}
	if f := a.Fragments("srv/a.py", []byte("save()"), analyzer.Place{Line: 1, Col: 1}, analyzer.Place{Line: 1, Col: 1}); len(f) == 0 {
		t.Error("picking code needs no analysis")
	}
}

func TestOneLanguageDoesNotSpoilTheOthers(t *testing.T) {
	for _, crash := range []bool{false, true} {
		a := New(Part{lang.Go, broken{crash: crash}}, part(t, "ts"))
		st, err := a.Load(t.Context(), both, quiet)
		if err != nil || len(st.Languages) != 2 || st.Languages[0].Error == "" || st.Languages[1].Error != "" || st.Mode != analyzer.ModeAST || len(st.Problems) != 1 {
			t.Fatalf("%+v %v", st, err)
		}
		if _, ok := a.At("web/a.ts", 1); !ok {
			t.Error("TypeScript does not answer")
		}
		if _, ok := a.Symbol("example.com/x.Save"); ok {
			t.Error("a language that failed answers")
		}
	}
	if _, err := New(Part{lang.Go, broken{}}).Load(t.Context(), both, quiet); err == nil {
		t.Error("nothing is left, and nobody is told")
	}
}

func TestModes(t *testing.T) {
	for _, tt := range []struct{ a, b, want analyzer.Mode }{
		{analyzer.ModeStructure, analyzer.ModeFull, analyzer.ModeFull},
		{analyzer.ModeFull, analyzer.ModePartial, analyzer.ModePartial},
		{analyzer.ModeAST, analyzer.ModeStructure, analyzer.ModeAST},
		{analyzer.ModeStructure, analyzer.ModeStructure, analyzer.ModeStructure},
	} {
		if got := worse(tt.a, tt.b); got != tt.want {
			t.Errorf("%s and %s: %s", tt.a, tt.b, got)
		}
	}
}
