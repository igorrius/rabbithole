package goanalyzer

import (
	"runtime/debug"
	"runtime/metrics"
)

// Loading allocates a lot and keeps most of it until the end, so frequent collections
// only cost time. That is so while the memory is there: garbage of twice the size of a
// huge repository would leave nothing for the other programs of the user.
const (
	generous  = 200     // percent of garbage next to what is used
	sparing   = 40      // the same for huge repositories
	hugeAbove = 1 << 30 // bytes in use
)

type gcPace struct {
	old  int
	own  bool // an explicit GOGC is left alone
	huge bool
}

func paceGC() *gcPace {
	p := &gcPace{old: debug.SetGCPercent(generous)}
	p.own = p.old == 100
	if !p.own {
		debug.SetGCPercent(p.old)
	}
	return p
}

// look is called while loading, one call at a time.
func (p *gcPace) look() {
	if !p.own || p.huge {
		return
	}
	live := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(live)
	if live[0].Value.Kind() == metrics.KindUint64 && live[0].Value.Uint64() > hugeAbove {
		p.huge = true
		debug.SetGCPercent(sparing)
	}
}

func (p *gcPace) end() {
	if p.own {
		debug.SetGCPercent(p.old)
	}
}
