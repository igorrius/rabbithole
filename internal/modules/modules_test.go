package modules

import (
	"strings"
	"testing"
)

func TestBuiltin(t *testing.T) {
	seen := map[string]bool{}
	for _, m := range Builtin() {
		i := m.Info()
		if i.ID == "" || i.Name == "" || i.Tag == "" || !strings.HasSuffix(i.Description, ".") || len(i.Libraries) == 0 || seen[i.ID] {
			t.Errorf("%+v", i)
		}
		seen[i.ID] = true
	}
	if l := Enabled(Builtin(), []string{"http", "unknown"}); len(l) != len(seen)-1 || l[0].Info().ID == "http" || len(Builtin()) != len(seen) {
		t.Errorf("%d modules are on", len(l))
	}
}
