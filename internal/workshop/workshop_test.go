package workshop

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/modules"
	"github.com/igorrius/rabbithole/internal/store"
)

type fakeProbe struct{ facts []entries.Fact }

func (p fakeProbe) Facts(in entries.Interests) entries.Facts {
	if len(in.Calls) == 0 {
		return entries.Facts{}
	}
	return entries.Facts{Version: entries.Version, Facts: p.facts}
}

func (p fakeProbe) Try(m entries.Module) (found, unseen []analyzer.Entry, err error) {
	l, err := m.Detect(p.Facts(m.Interests()))
	for _, f := range l {
		found = append(found, analyzer.Entry{Label: f.Label, Symbol: "m.H", Site: analyzer.Location{Path: "a.go", Line: 3}})
	}
	return found, nil, err
}

func TestWritingAModule(t *testing.T) {
	st, _, err := store.Open(filepath.Join(t.TempDir(), "r.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	topic := "orders.created"
	opened := 0
	key := store.ReviewKey{BaseRef: "main", HeadRef: "work"}
	w := &Workshop{
		Open: func(context.Context) (analyzer.Probe, error) {
			opened++
			return fakeProbe{[]entries.Fact{{ID: "f1", Kind: entries.FactCall, Call: &entries.Call{
				Func: entries.Func{Pkg: "github.com/IBM/sarama", Recv: "ConsumerGroup", Name: "Consume"}, Args: []entries.Value{{ID: "v1"}, {ID: "v2", Const: &topic}, {ID: "v3"}}}}}}, nil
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
	if out, err := call("module_facts", map[string]any{"interests": map[string]any{"calls": []map[string]string{{"pkg": "x", "name": "y"}}}}); err != nil || !strings.Contains(out, `"const":"orders.created"`) {
		t.Errorf("%s, %v", out, err)
	}
	if out, err := call("module_facts", map[string]any{"interests": map[string]any{}}); err != nil || !strings.Contains(out, "Nothing") {
		t.Errorf("%s, %v", out, err)
	}
	if _, err := call("module_test", map[string]string{"code": "export function ("}); err == nil {
		t.Error("broken code was accepted")
	}
	code := strings.Replace(modules.Example, "const found = [];", `const found = []; console.log("facts: " + facts.length);`, 1)
	out, err := call("module_test", map[string]string{"code": code})
	if err != nil || !strings.Contains(out, "1 entry points") || !strings.Contains(out, "consume orders.created → m.H (a.go:3)") || !strings.Contains(out, "facts: 1") {
		t.Fatalf("%s, %v", out, err)
	}
	if opened != 1 {
		t.Errorf("the code was checked %d times", opened)
	}
	if l, _ := st.ProposedDrafts(t.Context(), key); len(l) != 0 {
		t.Error("a draft that was only tried is shown")
	}
	id := strings.Fields(strings.TrimPrefix(out, "Draft "))[0]
	if _, err := call("module_propose", map[string]string{"draft": "d_nothing"}); err == nil {
		t.Error("proposed a draft that does not exist")
	}
	if _, err := call("module_propose", map[string]string{"draft": strings.TrimSuffix(id, ":")}); err != nil {
		t.Fatal(err)
	}
	l, err := st.ProposedDrafts(t.Context(), key)
	var f Found
	if err != nil || len(l) != 1 || l[0].Code != code || l[0].By != "Claude" || json.Unmarshal(l[0].Found, &f) != nil || f.Total != 1 || f.Info.Tag != "kafka" {
		t.Errorf("%+v, %v", l, err)
	}
	// There is no tool that turns a module on.
	for _, x := range w.Tools() {
		if x.Name != "module_facts" && x.Name != "module_test" && x.Name != "module_propose" {
			t.Errorf("unexpected tool %s", x.Name)
		}
	}
}
