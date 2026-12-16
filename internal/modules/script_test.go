package modules

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/entries/saramamod"
)

func call(pkg, recv, name, id string, args ...entries.Value) entries.Fact {
	return entries.Fact{ID: id, Kind: entries.FactCall, Call: &entries.Call{Func: entries.Func{Pkg: pkg, Recv: recv, Name: name}, Args: args}}
}

// One module, two implementations: the example finds what the built-in one does.
func TestExampleIsLikeTheBuiltinModule(t *testing.T) {
	js, err := NewScript(t.Context(), "example", Example)
	if err != nil {
		t.Fatal(err)
	}
	topic, pkg := "orders.created", "github.com/IBM/sarama"
	facts := entries.Facts{Version: entries.Version, Facts: []entries.Fact{
		call(pkg, "ConsumerGroup", "Consume", "f1", entries.Value{ID: "v1"}, entries.Value{ID: "v2", Text: "x", Items: []entries.Value{{Text: `"a"`, Const: &topic}, {Text: "cfg.Topic"}}}, entries.Value{ID: "v3"}),
		call(pkg, "ConsumerGroup", "Consume", "f2", entries.Value{ID: "v1"}, entries.Value{ID: "v2", Text: "topics"}, entries.Value{ID: "v4"}),
		call(pkg, "Consumer", "ConsumePartition", "f3", entries.Value{ID: "v5", Const: &topic}, entries.Value{}, entries.Value{}),
	}}
	want, err := saramamod.Module{}.Detect(facts)
	if err != nil {
		t.Fatal(err)
	}
	got, err := js.Detect(facts)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v\nwant %+v", got, err, want)
	}
}

const tiny = `export const info = () => ({name: "Cron jobs", tag: "cron", description: "Jobs."});
export const interests = () => ({calls: [{pkg: "p", name: "Add"}]});
export const detect = ({facts}) => facts.map((f) => ({fact: f.id, label: "job\n\u0007 1", run: {around: true}}));`

func TestScriptsAreNotTrusted(t *testing.T) {
	s, err := NewScript(t.Context(), "mine", strings.Replace(tiny, `{name:`, `{id: "http", name:`, 1))
	if err != nil || s.Info().ID != "mine" {
		t.Fatalf("%+v, %v", s, err)
	}
	got, err := s.Detect(entries.Facts{Facts: []entries.Fact{{ID: "f1"}}})
	if err != nil || got[0].Label != "job 1" {
		t.Errorf("%+v, %v", got, err)
	}
	for name, code := range map[string]string{
		"syntax":       "export function (",
		"no detect":    strings.Replace(tiny, "const detect", "const other", 1),
		"no name":      strings.Replace(tiny, `"Cron jobs"`, `""`, 1),
		"no interests": strings.Replace(tiny, `[{pkg: "p", name: "Add"}]`, "[]", 1),
		"not JSON":     strings.Replace(tiny, `({calls`, `"x" + ({calls`, 1),
	} {
		if _, err := NewScript(t.Context(), "x", code); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, body := range map[string]string{"throws": `{ throw new Error("boom") }`, "not a list": `"hello"`, "too many": `Array.from({length: 3000}, () => ({fact: "f", label: "x", run: {}}))`} {
		s, err := NewScript(t.Context(), "x", tiny[:strings.Index(tiny, "export const detect")]+"export const detect = () => "+body)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := s.Detect(entries.Facts{}); err == nil {
			t.Errorf("%s: %d found", name, len(got))
		}
	}
}

func TestStore(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "modules")
	s := NewStore(dir)
	if l, err := s.List(ctx); err != nil || len(l) != 0 {
		t.Fatalf("%v, %v", l, err)
	}
	id, err := s.Add(ctx, tiny, "you")
	if err != nil || id != "cron-jobs" {
		t.Fatalf("%q, %v", id, err)
	}
	if second, err := s.Add(ctx, tiny, "you"); err != nil || second != "cron-jobs-2" {
		t.Errorf("%q, %v", second, err)
	}
	if err := s.Delete("cron-jobs-2"); err != nil {
		t.Fatal(err)
	}
	if http, err := s.Add(ctx, strings.Replace(tiny, "Cron jobs", "HTTP", 1), "you"); err != nil || http != "http-2" {
		t.Errorf("an ID of a built-in module: %q, %v", http, err)
	}
	newer := strings.Replace(tiny, "Jobs.", "Better.", 1)
	if err := s.Change(ctx, id, newer, "Claude"); err != nil {
		t.Fatal(err)
	}
	if err := s.Change(ctx, id, "broken(", "Claude"); !errors.Is(err, ErrInvalid) {
		t.Errorf("broken code: %v", err)
	}
	get := func() Own {
		t.Helper()
		l, err := s.List(ctx)
		if err != nil || len(l) != 2 || l[0].ID != id {
			t.Fatalf("%+v, %v", l, err)
		}
		return l[0]
	}
	if o := get(); o.Code != newer || o.Version != 2 || o.By != "Claude" || !o.Previous || o.Module.Info().Description != "Better." {
		t.Errorf("%+v", o)
	}
	if err := s.Restore(ctx, id); err != nil || get().Code != tiny || get().Version != 3 {
		t.Errorf("restored: %+v, %v", get(), err)
	}
	if n := len(Usable([]Own{get()})); n != len(Builtin())+1 {
		t.Errorf("%d usable", n)
	}
	// Facts of another version: the module stays, but does not run.
	meta := filepath.Join(dir, id, "module.json")
	raw, _ := json.Marshal(Meta{Facts: 99, Version: 1})
	if err := os.WriteFile(meta, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if o := get(); o.Module != nil || o.Problem == "" {
		t.Errorf("%+v", o)
	}
	for _, bad := range []string{"../modules", "", "http", "nope", "a/b"} {
		if err := s.Delete(bad); !errors.Is(err, ErrNotFound) {
			t.Errorf("delete %q: %v", bad, err)
		}
	}
}
