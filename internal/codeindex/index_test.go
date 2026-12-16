package codeindex

import (
	"reflect"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
)

// The tests use a language that does not exist: nothing here may depend on a real one.

func decl(path, pkg, name string, from, to int, facts ...Fact) *Decl {
	return &Decl{Start: from * 100, End: to*100 + 99, Facts: facts, Sym: analyzer.Symbol{ID: analyzer.SymbolID("x:" + pkg + "#" + name), Name: name, Pkg: pkg, Kind: analyzer.KindFunc,
		Signature: "fn " + name, Loc: analyzer.Location{Path: path, Line: from, Col: 4, StartLine: from, EndLine: to}}}
}

func edge(from, to string, kind analyzer.EdgeKind, path string, line int) analyzer.Edge {
	return analyzer.Edge{From: analyzer.SymbolID("x:" + from), To: analyzer.SymbolID("x:" + to), Kind: kind, Site: analyzer.Location{Path: path, Line: line, Col: 2}, When: "if ok"}
}

// shop: page → save → store, with a test of store and a function nobody uses.
func shop() *Index {
	ix := New(nil)
	ix.Decls.Add("ui/a.x", &File{Pkg: "ui", Decls: []*Decl{decl("ui/a.x", "ui", "page", 1, 5), decl("ui/a.x", "ui", "save", 7, 9, Fact{FactBranches, "3", 7})}})
	ix.Decls.Add("db/b.x", &File{Pkg: "db", Decls: []*Decl{decl("db/b.x", "db", "store", 1, 4, Fact{FactEffect, "database writes orders", 2}), decl("db/b.x", "db", "idle", 6, 8)}})
	check := decl("db/b.check.x", "db", "check", 1, 3)
	check.Sym.Test = true
	ix.Decls.Add("db/b.check.x", &File{Pkg: "db", Test: true, Decls: []*Decl{check}})
	ix.Names.Idents["ui/a.x"] = []Ident{{Line: 3, Col: 2, End: 6, Use: true, Target: "x:ui#save"}, {Line: 7, Col: 4, End: 8, Target: "x:ui#save"}, {Line: 8, Col: 2, End: 7, Use: true, Target: "x:db#store"}}
	ix.Names.Refs["x:ui#save"] = []analyzer.Location{{Path: "ui/a.x", Line: 3, Col: 2}}
	ix.Names.Refs["x:db#store"] = []analyzer.Location{{Path: "ui/a.x", Line: 8, Col: 2}}
	ix.Entries = []analyzer.Entry{{Symbol: "x:ui#page", Kind: "screen", Tag: "screen", Label: "/orders"}}
	ix.Found = []Found{{Kind: "errors", Path: "ui/a.x", Line: 8, Text: "look"}}
	ix.Status = analyzer.Status{Mode: analyzer.ModeFull, Problems: []analyzer.Problem{}}
	ix.Seal([]analyzer.Edge{
		edge("ui#page", "ui#save", analyzer.EdgeCall, "ui/a.x", 3),
		edge("ui#save", "db#store", analyzer.EdgeCall, "ui/a.x", 8),
		edge("db#check", "db#store", analyzer.EdgeCall, "db/b.check.x", 2),
	}, nil)
	return ix
}

func TestAnswersNeedNoLanguage(t *testing.T) {
	made := shop()
	data, err := made.Encode()
	if err != nil {
		t.Fatal(err)
	}
	kept, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	for name, ix := range map[string]*Index{"fresh": made, "kept": kept} {
		t.Run(name, func(t *testing.T) {
			if in := ix.Callers("x:db#store"); len(in) != 2 || in[1].From != "x:ui#save" || in[1].When != "if ok" {
				t.Errorf("callers: %+v", in)
			}
			if s, ok := ix.Definition("ui/a.x", 8, 4); !ok || s.ID != "x:db#store" {
				t.Errorf("definition: %+v, %v", s, ok)
			}
			if e := ix.Effects("x:ui#page"); len(e) != 1 || e[0].Text != "writes orders" || e[0].At.Name != "store" {
				t.Errorf("effects: %+v", e)
			}
			if s := ix.Resolve("store", "x:ui#save"); len(s) != 1 || s[0].ID != "x:db#store" {
				t.Errorf("resolve: %+v", s)
			}
			changed := []analyzer.ChangedSymbol{}
			for _, id := range []analyzer.SymbolID{"x:ui#save", "x:db#store", "x:db#idle"} {
				s, _ := ix.Symbol(id)
				changed = append(changed, analyzer.ChangedSymbol{Symbol: s, Change: analyzer.Added})
			}
			m := ix.Measures(changed)
			if !m["x:ui#save"].Untested || m["x:ui#save"].Branches != 3 || m["x:db#store"].Untested {
				t.Errorf("measures: %+v", m)
			}
			if out, _ := ix.Unused(changed); len(out) != 1 || out[0].Text != "Nothing uses idle" {
				t.Errorf("unused: %+v", out)
			}
		})
	}
	if !reflect.DeepEqual(made.Decls, kept.Decls) || !reflect.DeepEqual(made.Names, kept.Names) || !reflect.DeepEqual(made.Out, kept.Out) || !reflect.DeepEqual(made.Found, kept.Found) {
		t.Error("the index is not the same after it was kept")
	}
}

func TestChanged(t *testing.T) {
	base := NewDecls(nil)
	base.Add("ui/a.x", &File{Pkg: "ui", Decls: []*Decl{decl("ui/a.x", "ui", "page", 1, 5), decl("ui/a.x", "ui", "old", 7, 8)}})
	files := []diffparse.FileDiff{{OldPath: "ui/a.x", NewPath: "ui/a.x", Hunks: []diffparse.Hunk{{ID: "h", OldStart: 3, OldLines: 6, NewStart: 3, NewLines: 7, Lines: []diffparse.Line{
		{Kind: diffparse.KindAdd, NewNo: 3}, {Kind: diffparse.KindDel, OldNo: 7}, {Kind: diffparse.KindAdd, NewNo: 7},
	}}}}}
	got := map[analyzer.SymbolID]analyzer.Change{}
	for _, c := range Changed(shop().Decls, base, files) {
		got[c.ID] = c.Change
	}
	want := map[analyzer.SymbolID]analyzer.Change{"x:ui#page": analyzer.Modified, "x:ui#old": analyzer.Deleted, "x:ui#save": analyzer.Added}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestDamagedIndex(t *testing.T) {
	data, err := shop().Encode()
	if err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string][]byte{"empty": nil, "short": data[:len(data)/2], "text": []byte("no index")} {
		if ix, err := Decode(bad); err == nil || ix != nil {
			t.Errorf("%s: %v, %v", name, ix, err)
		}
	}
}

// A change in a method is not one of the class around it.
func TestAtLineNested(t *testing.T) {
	ix := NewDecls(nil)
	decl := func(name string, from, to int) *Decl {
		d := &Decl{Start: from * 10, End: to * 10}
		d.Sym.ID, d.Sym.Name = analyzer.SymbolID("x:a.x#"+name), name
		d.Sym.Loc = analyzer.Location{Path: "a.x", Line: from, StartLine: from, EndLine: to}
		return d
	}
	ix.Add("a.x", &File{Decls: []*Decl{decl("Class", 1, 9), decl("Class.a", 3, 5), decl("x", 9, 9), decl("y", 9, 9)}})
	for line, want := range map[int]string{2: "Class", 4: "Class.a", 6: "Class"} {
		if got := ix.AtLine("a.x", line); len(got) != 1 || got[0].Sym.Name != want {
			t.Errorf("line %d: %+v", line, got)
		}
	}
	if got := ix.AtLine("a.x", 9); len(got) != 2 { // "var x, y"
		t.Errorf("two declarations of one place: %d", len(got))
	}
}
