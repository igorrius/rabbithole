package codeindex

import (
	"slices"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

func TestContractOfAnyLanguage(t *testing.T) {
	param := func(s string) Fact { return Fact{FactParam, s, 1} }
	result := func(s string) Fact { return Fact{FactResult, s, 1} }
	const signature = "The signature has changed. It was: fn store"
	for _, tt := range []struct {
		name     string
		old, now []Fact
		want     []string
	}{
		{"same", []Fact{param("a int")}, []Fact{param("a int")}, nil},
		{"new name", []Fact{param("a int")}, []Fact{param("b int")}, nil},
		{"one more", []Fact{param("a int")}, []Fact{param("a int"), param("b int")}, []string{signature}},
		{"one more, optional", []Fact{param("a int")}, []Fact{param("a int"), param("b? int")}, nil},
		{"one less", []Fact{param("a int"), param("b? int")}, []Fact{param("a int")}, []string{signature}},
		{"now needed", []Fact{param("a? int")}, []Fact{param("a int")}, []string{signature}},
		{"takes more", []Fact{param("a A")}, []Fact{param("a A | B<C | D>")}, nil},
		{"takes less", []Fact{param("a A | B")}, []Fact{param("a A")}, []string{signature}},
		{"a function is one type", []Fact{param("a B")}, []Fact{param("a () => A | B")}, []string{signature}},
		{"one more optional member", []Fact{param("{} { a: A; b?: () => B }")}, []Fact{param("{} { a: A; /** new */ c?: C; b?: () => B; }")}, nil},
		{"one more member", []Fact{param("{} { a: A }")}, []Fact{param("{} { a: A; c: C }")}, []string{signature}},
		{"a member of another type", []Fact{param("{} { a: A }")}, []Fact{param("{} { a: B }")}, []string{signature}},
		{"a member less in what it returns", []Fact{result("{ a: A; b: B }")}, []Fact{result("{ a: A }")}, []string{signature}},
		{"not known", []Fact{param("a ?")}, []Fact{param("a A")}, nil},
		{"returns less", []Fact{result("A | B")}, []Fact{result("A")}, nil},
		{"returns more", []Fact{result("A")}, []Fact{result("A | B")}, []string{signature}},
		{"changed places", []Fact{param("a int"), param("b int")}, []Fact{param("b int"), param("a int")}, []string{"Parameters of the same type have changed places, so old calls still compile. It was: fn store"}},
		{"null", []Fact{result("A")}, []Fact{result("A"), {FactNil, "null", 2}}, []string{"store can now return null"}},
		{"nil", []Fact{result("A")}, []Fact{result("A"), {FactNil, "", 2}}, []string{"store can now return nil"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ix := shop()
			now := ix.Decls.Syms["x:db#store"]
			now.Facts = tt.now
			base := NewDecls(nil)
			base.Add("db/b.x", &File{Pkg: "db", Decls: []*Decl{decl("db/b.x", "db", "store", 1, 4, tt.old...)}})
			var got []string
			for _, m := range ix.Contract(base, []analyzer.ChangedSymbol{{Symbol: now.Sym, Change: analyzer.Modified}}, nil) {
				got = append(got, m.Text)
				if len(m.Places) != 1 || m.Places[0].From != "x:ui#save" { // not the test
					t.Errorf("places %+v", m.Places)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWithoutAlternatives(t *testing.T) {
	rest, had := WithoutAlternatives("Map<string, A | null> | null", "null", "undefined")
	if rest != "Map<string, A | null>" || !slices.Equal(had, []string{"null"}) {
		t.Errorf("%q %q", rest, had)
	}
}
