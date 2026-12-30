package goanalyzer

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
)

type memStore struct {
	m     map[string][]byte
	saves int
	err   error
}

func (s *memStore) Analysis(_ context.Context, key string) ([]byte, bool, error) {
	b, ok := s.m[key]
	return b, ok, nil
}

func (s *memStore) SaveAnalysis(_ context.Context, key string, data []byte) error {
	if s.err != nil {
		return s.err
	}
	s.m[key] = data
	s.saves++
	return nil
}

// treeSource has an identity, like a commit does.
type treeSource struct {
	fakeSource
	tree    string
	exports *int
}

func (s treeSource) Tree(context.Context) (string, error) { return s.tree, nil }

func (s treeSource) Export(ctx context.Context, dir string) error {
	*s.exports++
	return s.fakeSource.Export(ctx, dir)
}

const cachedRepo = `
-- go.mod --
module m
go 1.24
-- main.go --
package main

import "net/http"

// S is a service.
type S struct{ name string }

type Alias = S

type Doer interface{ Do() }

func (s *S) Do() { helper(s.name) }

func helper(x string) { _ = x }

func main() {
	var d Doer = &Alias{}
	d.Do()
	http.HandleFunc("/x", func(w http.ResponseWriter, r *http.Request) { helper("x") })
}
-- main_test.go --
package main

import "testing"

func TestHelper(t *testing.T) { helper("") }
`

const smallRepo = "-- go.mod --\nmodule m\ngo 1.24\n-- a.go --\npackage a\nfunc A() { b() }\nfunc b() {}\n"

// launch loads a tree like a new process would and keeps the result.
func launch(t *testing.T, st *memStore, tree, archive string) (*Analyzer, analyzer.Status, int) {
	t.Helper()
	exports := 0
	a := New(t.TempDir())
	a.Cache = &Cache{Store: st}
	status, err := a.Load(t.Context(), treeSource{fakeSource{head: files(archive), base: files(archive)}, tree, &exports}, nil)
	if err != nil {
		t.Fatal(err)
	}
	a.Keep(t.Context())
	return a, status, exports
}

// declared is the index of declarations without what is only there to be quicker.
func declared(a *Analyzer) []any {
	out := []any{a.Decls.Mods, a.Decls.Syms}
	for _, p := range slices.Sorted(maps.Keys(a.Decls.Files)) {
		f := a.Decls.Files[p]
		out = append(out, p, f.Pkg, f.Test, f.Decls)
	}
	return out
}

func TestSecondLaunchUsesTheSavedIndex(t *testing.T) {
	st := &memStore{m: map[string][]byte{}}
	a, sa, n := launch(t, st, "t1", cachedRepo)
	if n != 1 || sa.Cached || st.saves != 1 {
		t.Fatalf("first launch: %d exports, %+v, %d saves", n, sa, st.saves)
	}
	b, sb, n := launch(t, st, "t1", cachedRepo)
	if n != 0 || !sb.Cached || st.saves != 1 {
		t.Fatalf("second launch: %d exports, %+v, %d saves", n, sb, st.saves)
	}
	sb.Cached = false
	for name, pair := range map[string][2]any{
		"status": {sa, sb}, "index": {declared(a), declared(b)}, "nav": {a.Names.Idents, b.Names.Idents}, "extra": {a.Names.Extra, b.Names.Extra},
		"aliases": {a.Names.Aliases, b.Names.Aliases}, "callees": {a.Out, b.Out}, "callers": {a.In, b.In},
		"type uses": {a.Types, b.Types}, "found": {a.Found, b.Found}, "entries": {a.EntryPoints(), b.EntryPoints()},
	} {
		if !reflect.DeepEqual(pair[0], pair[1]) {
			t.Errorf("%s differ:\n%+v\n%+v", name, pair[0], pair[1])
		}
	}
	for id := range a.Names.Refs {
		la, ta := a.References(id, 100)
		lb, tb := b.References(id, 100)
		if ta != tb || !slices.Equal(la, lb) {
			t.Errorf("references of %s: %v, %v", id, la, lb)
		}
	}
	// The range is not a part of the index.
	diff := []diffparse.FileDiff{{OldPath: "main.go", NewPath: "main.go", Hunks: []diffparse.Hunk{{ID: "h", NewStart: 14, NewLines: 1,
		Lines: []diffparse.Line{{Kind: diffparse.KindAdd, NewNo: 14}}}}}}
	ca, err1 := a.ChangedSymbols(t.Context(), diff)
	cb, err2 := b.ChangedSymbols(t.Context(), diff)
	if err1 != nil || err2 != nil || len(ca) != 1 || !reflect.DeepEqual(ca, cb) {
		t.Errorf("changed symbols: %+v %v, %+v %v", ca, err1, cb, err2)
	}
}

func TestSavedIndexIsNotUsedForOtherCode(t *testing.T) {
	st := &memStore{m: map[string][]byte{}}
	launch(t, st, "t1", smallRepo)
	if _, s, _ := launch(t, st, "t2", smallRepo); s.Cached {
		t.Error("another tree")
	}
	t.Setenv("GOFLAGS", "-tags=lab")
	if _, s, _ := launch(t, st, "t1", smallRepo); s.Cached {
		t.Error("other build tags")
	}
	if _, s, _ := launch(t, st, "t1", smallRepo); !s.Cached {
		t.Error("the same build tags again")
	}
}

func TestSavedIndexIsNotUsedWithOtherModules(t *testing.T) {
	st := &memStore{m: map[string][]byte{}}
	launch(t, st, "t1", smallRepo)
	exports := 0
	a := New(t.TempDir())
	a.Cache, a.Modules = &Cache{Store: st}, nil
	if got, err := a.Load(t.Context(), treeSource{fakeSource{head: files(smallRepo), base: files(smallRepo)}, "t1", &exports}, nil); err != nil || got.Cached {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestDamagedIndexIsReplaced(t *testing.T) {
	st := &memStore{m: map[string][]byte{}}
	launch(t, st, "t1", smallRepo)
	for key, good := range st.m {
		for name, bad := range map[string][]byte{"garbage": []byte("garbage"), "cut": good[:len(good)/2], "no checksum": good[:len(good)-4], "empty": {}} {
			st.m[key] = bad
			exports, warned := 0, ""
			a := New(t.TempDir())
			a.Cache = &Cache{Store: st, Warn: func(err error) { warned += err.Error() }}
			s, err := a.Load(t.Context(), treeSource{fakeSource{head: files(smallRepo)}, "t1", &exports}, nil)
			if err != nil || s.Cached || exports != 1 || s.Mode != analyzer.ModeFull || warned == "" {
				t.Errorf("%s: %+v, %v, %d exports, warning %q", name, s, err, exports, warned)
			}
			a.Keep(t.Context())
			if string(st.m[key]) == string(bad) {
				t.Errorf("%s: not replaced", name)
			}
		}
	}
}

func TestResultsThatMayChangeAreNotSaved(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	for name, c := range map[string]struct {
		archive string
		saved   bool
	}{
		"missing module":   {"-- go.mod --\nmodule m\ngo 1.24\nrequire example.com/x v1.0.0\n-- a.go --\npackage a\nimport _ \"example.com/x\"\n", false},
		"outside replace":  {"-- go.mod --\nmodule m\ngo 1.24\nreplace example.com/x => /nowhere/x\n-- a.go --\npackage a\n", false},
		"sibling replace":  {"-- go.mod --\nmodule m\ngo 1.24\nreplace example.com/x => ../x\n-- a.go --\npackage a\n", false},
		"inside replace":   {"-- go.mod --\nmodule m\ngo 1.24\n-- a.go --\npackage a\n-- sub/go.mod --\nmodule s\ngo 1.24\nreplace m => ../\n-- sub/b.go --\npackage b\n", true},
		"outside use":      {"-- go.work --\ngo 1.24\nuse .\nuse /nowhere\n-- go.mod --\nmodule m\ngo 1.24\n-- a.go --\npackage a\n", false},
		"does not compile": {"-- go.mod --\nmodule m\ngo 1.24\n-- a.go --\npackage a\nvar x int = \"\"\n", true},
		"does not parse":   {"-- go.mod --\nmodule m\ngo 1.24\n-- a.go --\npackage a\nfunc {\n", true},
		"empty module":     {"-- go.mod --\nmodule m\ngo 1.24\n-- a.go --\npackage a\n-- tools/go.mod --\nmodule t\ngo 1.24\n", true},
		"no module":        {"-- a.go --\npackage a\n", true},
	} {
		st := &memStore{m: map[string][]byte{}}
		_, status, _ := launch(t, st, "t", c.archive)
		if (st.saves == 1) != c.saved {
			t.Errorf("%s: %d saves, %+v", name, st.saves, status)
		}
	}
	for _, flags := range []string{"-modfile=/nowhere/go.mod", "-overlay=/nowhere/o.json"} {
		t.Setenv("GOFLAGS", flags)
		st := &memStore{m: map[string][]byte{}}
		if launch(t, st, "t", smallRepo); st.saves != 0 {
			t.Errorf("GOFLAGS=%s was saved", flags)
		}
	}
}

func TestReindexIgnoresButReplacesTheSavedIndex(t *testing.T) {
	st := &memStore{m: map[string][]byte{}}
	launch(t, st, "t1", smallRepo)
	exports := 0
	a := New(t.TempDir())
	a.Cache = &Cache{Store: st, Refresh: true}
	s, err := a.Load(t.Context(), treeSource{fakeSource{head: files(smallRepo)}, "t1", &exports}, nil)
	if err != nil || s.Cached || exports != 1 {
		t.Fatalf("%+v, %v, %d exports", s, err, exports)
	}
	if a.Keep(t.Context()); st.saves != 2 {
		t.Errorf("%d saves", st.saves)
	}
}

func TestFailedSaveIsAWarning(t *testing.T) {
	var warned string
	exports := 0
	a := New(t.TempDir())
	a.Cache = &Cache{Store: &memStore{m: map[string][]byte{}, err: errors.New("disk full")}, Warn: func(err error) { warned = err.Error() }}
	if _, err := a.Load(t.Context(), treeSource{fakeSource{head: files(smallRepo)}, "t", &exports}, nil); err != nil {
		t.Fatal(err)
	}
	if a.Keep(t.Context()); !strings.Contains(warned, "disk full") {
		t.Errorf("warning %q", warned)
	}
}
