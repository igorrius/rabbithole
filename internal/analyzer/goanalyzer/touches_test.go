package goanalyzer

import (
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

func TestMeasures(t *testing.T) {
	a, _ := load(t, `
-- go.mod --
module m

go 1.24
-- shop/shop.go --
package shop

import (
	"os"
	run "os/exec"
)

func RefundOrder(id int) {}
func Find(userRole string) {}
func Save(exec func(string)) { exec("INSERT INTO orders VALUES (1)") }
func Read(exec func(string)) { exec("SELECT 1"); exec("update") }
func Start() { _ = run.Command("x").Run(); _ = os.RemoveAll("x") }
func Plain(n int) int {
	if n > 1 {
		return 1
	}
	return n
}
-- shop/shop_test.go --
package shop

import "testing"

func TestPlain(t *testing.T) { Plain(1) }
`)
	var changed []analyzer.ChangedSymbol
	for _, n := range []string{"RefundOrder", "Find", "Save", "Read", "Start", "Plain"} {
		s, ok := a.Symbol(analyzer.SymbolID("m/shop." + n))
		if !ok {
			t.Fatal(n)
		}
		changed = append(changed, analyzer.ChangedSymbol{Symbol: s, Change: analyzer.Added})
	}
	m := a.Measures(changed)
	for n, want := range map[string]string{"RefundOrder": "money", "Find": "access rights", "Save": "stored data", "Read": "", "Start": "other programs, deleting files", "Plain": ""} {
		if got := strings.Join(m[analyzer.SymbolID("m/shop."+n)].Touches, ", "); got != want {
			t.Errorf("%s touches %q, want %q", n, got, want)
		}
	}
	if p, s := m["m/shop.Plain"], m["m/shop.Save"]; p.Branches != 1 || p.Untested || !s.Untested {
		t.Errorf("%+v %+v", p, s)
	}
}
