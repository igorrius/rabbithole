package goanalyzer

import (
	"fmt"
	"strings"
	"testing"
)

func TestStandardInterfaces(t *testing.T) {
	a, _ := load(t, `
-- go.mod --
module m

go 1.22
-- a.go --
package m

import (
	"io"
	"net/http"
)

type Oops struct{}

func (Oops) Error() string  { return "" }
func (Oops) String() string { return "" }

type Buf struct{}

func (*Buf) Read(p []byte) (int, error)  { return 0, nil }
func (*Buf) Write(p []byte) (int, error) { return 0, nil }
func (*Buf) Close() error                { return nil }

type Bad struct{}

func (Bad) Read(p []byte) int { return 0 }

type H struct{}

func (H) ServeHTTP(http.ResponseWriter, *http.Request) {}

type Rs interface{ io.Reader }
`)
	var got []string
	for _, i := range a.Implements("a.go") {
		got = append(got, fmt.Sprintf("%d %s %s", i.Line, i.Type, i.Interface))
	}
	want := "8 Oops error, 8 Oops fmt.Stringer, 13 Buf io.Reader, 13 Buf io.Writer, 13 Buf io.Closer, 23 H http.Handler"
	if s := strings.Join(got, ", "); s != want {
		t.Errorf("got  %s\nwant %s", s, want)
	}
	if m := a.Implements("a.go")[0].Methods; m != "Error() string" {
		t.Errorf("methods: %q", m)
	}
}
