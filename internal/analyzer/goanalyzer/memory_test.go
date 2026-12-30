package goanalyzer

import (
	"runtime/debug"
	"testing"
)

func TestPaceLeavesTheSettingOfTheUser(t *testing.T) {
	percent := func() int {
		n := debug.SetGCPercent(100)
		debug.SetGCPercent(n)
		return n
	}
	defer debug.SetGCPercent(debug.SetGCPercent(100))
	p := paceGC()
	if percent() != generous {
		t.Errorf("while loading: %d", percent())
	}
	p.look()
	p.end()
	if percent() != 100 {
		t.Errorf("afterwards: %d", percent())
	}
	debug.SetGCPercent(70)
	p = paceGC()
	p.look()
	if percent() != 70 {
		t.Errorf("GOGC of the user became %d", percent())
	}
	p.end()
	if percent() != 70 {
		t.Errorf("GOGC of the user became %d afterwards", percent())
	}
}
