package goanalyzer

import (
	"context"
	"errors"
	"sync"

	"golang.org/x/tools/go/packages"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/entries"
)

var _ analyzer.Prober = (*Analyzer)(nil)

type probe struct {
	mu    sync.Mutex
	a     *Analyzer // of its own
	loads [][]*packages.Package
}

// Probe type-checks the head commit for modules that are being written.
func (a *Analyzer) Probe(ctx context.Context, src analyzer.Source) (analyzer.Probe, error) {
	p := &probe{a: New(a.cacheDir)}
	var err error
	if p.loads, _, err = p.a.typeCheck(ctx, src, func(analyzer.Progress) {}); err != nil {
		return nil, err
	}
	p.a.Decls.Prefer(p.a.typeChecked(p.loads))
	return p, nil
}

// interested is a module that only asks.
type interested struct{ in entries.Interests }

func (interested) Info() entries.Info                            { return entries.Info{ID: "facts"} }
func (i interested) Interests() entries.Interests                { return i.in }
func (interested) Detect(entries.Facts) ([]entries.Found, error) { return nil, nil }

func (p *probe) Facts(in entries.Interests) entries.Facts {
	p.mu.Lock()
	defer p.mu.Unlock()
	return entries.Facts{Version: entries.Version, Facts: p.a.collect(p.loads, []entries.Module{interested{in}}).facts[0]}
}

func (p *probe) Try(m entries.Module) (found, unseen []analyzer.Entry, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.a.Modules = []entries.Module{m}
	found, unseen, failed := p.a.detectEntries(p.loads)
	if why := failed[analyzer.EntryKind(m.Info().ID)]; why != "" {
		return nil, nil, errors.New(why)
	}
	return found, unseen, nil
}
