package workshop

import (
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/rules"
	"github.com/igorrius/rabbithole/internal/store"
)

func TestWritingARule(t *testing.T) {
	st, _, err := store.Open(filepath.Join(t.TempDir(), "r.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	key := store.ReviewKey{BaseRef: "main", HeadRef: "work"}
	function := func(name string) rules.Function {
		return rules.Function{Name: name, Recv: "Orders", Pkg: "m/domain/x", Path: name + ".go", Line: 1, EndLine: 9, Uses: []rules.Use{{Pkg: "time", Name: "Now", Kind: "func", Line: 4}}}
	}
	w := &RuleShop{
		Change: func(context.Context) (rules.Facts, error) {
			return rules.Facts{Functions: []rules.Function{function("Create")}}, nil
		},
		All: func(context.Context) (rules.Facts, error) {
			return rules.Facts{Functions: []rules.Function{function("Create"), function("Cancel")}}, nil
		},
		Drafts: st, Review: key, By: func() string { return "Claude" },
	}
	call := func(tool string, args any) (string, error) {
		t.Helper()
		raw, _ := json.Marshal(args)
		for _, x := range w.Tools() {
			if x.Name == tool {
				return x.Run(t.Context(), raw)
			}
		}
		t.Fatalf("no tool %s", tool)
		return "", nil
	}
	if out, err := call("rule_facts", map[string]string{"name": "orders.cancel"}); err != nil || !strings.Contains(out, "1 of 1") || !strings.Contains(out, `"name":"Cancel"`) {
		t.Errorf("%q %v", out, err)
	}
	if _, err := call("rule_test", map[string]string{"code": "nonsense("}); err == nil {
		t.Error("no error for broken code")
	}
	out, err := call("rule_test", map[string]string{"code": rules.Example, "rule": "clock"})
	if err != nil || !strings.Contains(out, "In the change: 1\nCreate.go:4 ") || !strings.Contains(out, "In the whole code: 2\n") {
		t.Fatalf("%q %v", out, err)
	}
	id := regexp.MustCompile(`r_\w+`).FindString(out)
	if l, err := st.ProposedDrafts(t.Context(), key); err != nil || len(l) != 0 {
		t.Errorf("shown before it is proposed: %v %v", l, err)
	}
	if _, err := call("rule_propose", map[string]string{"draft": "d_1"}); err == nil {
		t.Error("a module was proposed as a rule")
	}
	if _, err := call("rule_propose", map[string]string{"draft": id}); err != nil {
		t.Fatal(err)
	}
	l, err := st.ProposedDrafts(t.Context(), key)
	if err != nil || len(l) != 1 || l[0].Module != RulePrefix+"clock" || l[0].By != "Claude" {
		t.Errorf("%+v %v", l, err)
	}
}
