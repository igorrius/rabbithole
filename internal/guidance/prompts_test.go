package guidance

import (
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/lang"
)

func TestSystemNamesTheLanguages(t *testing.T) {
	ts, _ := lang.Of("a.ts")
	py, _ := lang.Of("a.py")
	for want, code := range map[string][]lang.Language{"reviews a Go change.": nil, "reviews a Go and TypeScript/JavaScript change.": {lang.Go, ts}, "reviews a Go, TypeScript/JavaScript and Python change.": {lang.Go, ts, py}} {
		if got := system(code, "uk"); !strings.Contains(got, want) || !strings.Contains(got, "Write in Ukrainian") {
			t.Errorf("no %q in %.200s", want, got)
		}
	}
}
