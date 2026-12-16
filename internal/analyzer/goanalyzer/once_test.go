package goanalyzer

import (
	"strings"
	"testing"
)

// What follows from another marker is not told again.
func TestOneMarkerForOneThing(t *testing.T) {
	const base = `
-- go.mod --
module m

go 1.24
-- main.go --
package main

func main() { println(used()) }

func used() int { return 1 }
-- main_test.go --
package main

import "testing"

func TestUsed(t *testing.T) {
	if used() != 1 {
		t.Fail()
	}
}
-- conf.go --
package main

type conf struct {
	ID string ` + "`json:\"id\" yaml:\"id\" db:\"key\"`" + `
}

var _ = conf{}
`
	const branches = "if n > 1 { n++ }; if n > 2 { n-- }; if n > 3 { n++ }; if n > 4 { n-- }; if n > 5 { n++ }; return n"
	added := func(code string) string {
		return strings.Replace(base, "-- main_test.go --", code+"-- main_test.go --", 1)
	}
	for name, tt := range map[string]struct{ head, want string }{
		"unused and so without tests": {added("\nfunc extra(n int) int { " + branches + " }\n"), "unused main.go:7 Nothing uses extra"},
		"method of an unused type":    {added("\ntype box struct{}\n\nfunc (box) size(n int) int { " + branches + " }\n"), "unused main.go:7 Nothing uses box"},
		"unused interface":            {added("\ntype sizer interface{ size() int }\n\ntype box struct{}\n\nfunc (box) size() int { return 1 }\n\nvar _ = box{}\n"), "unused main.go:7 Nothing uses sizer"},
		"one name in two formats": {strings.Replace(base, `json:"id" yaml:"id"`, `json:"orderId" yaml:"orderId"`, 1),
			`contract conf.go:4 The json and yaml name "id" is now "orderId": stored data and other programs may still use the old one`},
	} {
		t.Run(name, func(t *testing.T) {
			if got := strings.Join(markers(t, base, tt.head), "\n"); got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
	t.Run("used but without tests", func(t *testing.T) {
		head := strings.Replace(added("\nfunc extra(n int) int { "+branches+" }\n"), "println(used())", "println(used(), extra(1))", 1)
		if got, want := strings.Join(markers(t, base, head), "\n"), "tests main.go:7 No test reaches extra, not even through other code"; got != want {
			t.Errorf("got %s", got)
		}
	})
}
