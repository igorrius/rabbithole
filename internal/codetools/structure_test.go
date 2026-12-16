package codetools

import (
	"context"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/analyzer/several"
	"github.com/igorrius/rabbithole/internal/analyzer/structure"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/routes"
)

type pySource struct{ source }

func (pySource) Files(context.Context, func(string) bool) (map[string][]byte, error) {
	return map[string][]byte{"svc/orders.py": []byte("def save(o):\n    return o\n")}, nil
}

// Where calls are not known, the model must not take that for an answer.
func TestLanguageWithoutCalls(t *testing.T) {
	files, err := diffparse.Parse([]byte("diff --git a/svc/orders.py b/svc/orders.py\n--- a/svc/orders.py\n+++ b/svc/orders.py\n@@ -2 +2 @@\n-    return 1\n+    return o\n"))
	if err != nil {
		t.Fatal(err)
	}
	py, _ := lang.Of("a.py")
	a := several.New(several.Part{Language: py, Analyzer: structure.New(py)})
	if _, err := a.Load(t.Context(), pySource{}, nil); err != nil {
		t.Fatal(err)
	}
	changed, err := a.ChangedSymbols(t.Context(), files)
	if err != nil || len(changed) != 1 {
		t.Fatalf("%+v %v", changed, err)
	}
	an := &Analysis{Analyzer: a, Changed: changed, Tree: routes.Build(a, changed, func(analyzer.Symbol) bool { return false })}
	if len(an.Tree.Routes) != 0 || len(an.Tree.Apart) != 1 {
		t.Errorf("%+v", an.Tree)
	}
	x := &Tools{Files: files, Analysis: func() *Analysis { return an }}
	if got := x.Languages(); len(got) != 1 || got[0].ID != "py" {
		t.Errorf("%+v", got)
	}
	for name, want := range map[string]string{"change": "Of Python only declarations are known", "callers": "says nothing about svc.save", "routes_to": "not known in Python code", "symbol": "def" /* no such word */} {
		got, err := x.Call(t.Context(), name, Input{Symbol: "save"})
		if err != nil || strings.Contains(got, want) != (name != "symbol") || strings.Contains(got, "Nothing in the repository") {
			t.Errorf("%s: %s %v", name, got, err)
		}
	}
}
