package risk

import (
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

func fn(name string, change analyzer.Change, f Function) Function {
	f.ChangedSymbol = analyzer.ChangedSymbol{Symbol: analyzer.Symbol{Name: name, Loc: analyzer.Location{Path: name + ".go", Line: 1}}, Change: change}
	return f
}

func TestRate(t *testing.T) {
	got := Rate([]Function{
		fn("rename", analyzer.Modified, Function{Lines: 1, Branches: 40}),
		fn("charge", analyzer.Modified, Function{Lines: 35, Branches: 6, Users: 14, Untested: true, Touches: []string{"money"}, Entries: []string{"POST /pay", "pay"}}),
		fn("helper", analyzer.Added, Function{Lines: 12, Branches: 1, Untested: true, Users: 3}),
		fn("load", analyzer.Modified, Function{Lines: 3, Branches: 9, Markers: []Marker{{"resources", "Resources", 1}, {"tests", "Tests", 1}}}),
	})
	var lines []string
	for _, r := range got {
		lines = append(lines, r.Name+" "+string(r.Level)+": "+strings.Join(r.Reasons, " · "))
	}
	want := []string{
		"charge high: used in 14 other places · 35 lines · no test reaches it · touches money · 6 branches · runs from POST /pay and 1 more",
		"load medium: 9 branches · ⚑ Resources",
		"helper low: 12 new lines", // nobody expects a test of one branch, and the users of new code are new too
		"rename low: 40 branches",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s", strings.Join(lines, "\n"))
	}
}

func TestManyMarkersDoNotOutweighEverything(t *testing.T) {
	got := Rate([]Function{
		fn("numbers", analyzer.Modified, Function{Markers: []Marker{{"hardcode", "Hardcoded", 50}}}),
		fn("money", analyzer.Modified, Function{Lines: 40, Users: 5, Touches: []string{"money"}}),
	})
	if got[0].Name != "money" {
		t.Errorf("%+v", got)
	}
}
