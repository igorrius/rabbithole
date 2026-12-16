package history

import (
	"fmt"
	"slices"
	"testing"
)

func TestCompanions(t *testing.T) {
	var changes [][]string
	add := func(n int, files ...string) {
		for range n {
			changes = append(changes, files)
		}
	}
	add(8, "api.go", "api_docs.md", "README.md", "go.sum")
	add(2, "api.go", "README.md")
	add(3, "rare.go", "rare_docs.md")
	add(6, "api.go.old", "gone.go")
	add(30, "other.go", "README.md")
	add(30, "more.go")
	var all []string
	for i := range 50 {
		all = append(all, fmt.Sprint(i))
	}
	add(9, append(all, "api.go", "formatted.go")...)
	exists := func(p string) bool { return p != "gone.go" }

	got := Companions(changes, []string{"api.go", "rare.go", "api.go.old"}, exists)
	if want := []Companion{{"api_docs.md", "api.go", 8, 10}}; !slices.Equal(got, want) {
		t.Errorf("got %+v", got)
	}
	if got := Companions(changes, []string{"api.go", "api_docs.md"}, exists); len(got) != 0 {
		t.Errorf("nothing is missing: %+v", got)
	}
	if got := Companions(nil, []string{"api.go"}, exists); got == nil || len(got) != 0 {
		t.Errorf("without a history: %+v", got)
	}
}
