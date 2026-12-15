package guide

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// lister counts how often it is asked for models.
type lister struct {
	Provider
	id    string
	asked int
	err   error
	wait  time.Duration
}

func (l *lister) ID() string { return l.id }
func (l *lister) Models(ctx context.Context, _ Access) ([]Model, error) {
	l.asked++
	select {
	case <-time.After(l.wait):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if l.err != nil {
		return nil, l.err
	}
	return []Model{{ID: "m"}}, nil
}

func TestModelCacheKeepsAList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var c ModelCache
		p := &lister{id: "p", wait: time.Second}
		var wg sync.WaitGroup
		for range 5 {
			wg.Go(func() {
				if l, err := c.Models(t.Context(), p, Access{}); len(l) != 1 || err != nil {
					t.Errorf("%v, %v", l, err)
				}
			})
		}
		wg.Wait()
		if p.asked != 1 {
			t.Errorf("asked %d times at once", p.asked)
		}
		_, _ = c.Models(t.Context(), p, Access{Secret: "another account"})
		_, _ = c.Models(t.Context(), p, Access{URL: "https://example.com"})
		_, _ = c.Models(t.Context(), &lister{id: "q"}, Access{})
		if p.asked != 3 {
			t.Errorf("other accesses share a list: asked %d times", p.asked)
		}
		time.Sleep(modelsFresh + time.Second)
		if _, _ = c.Models(t.Context(), p, Access{}); p.asked != 4 {
			t.Error("an old list stays forever")
		}
	})
}

func TestModelCacheAfterAnError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var c ModelCache
		boom := errors.New("boom")
		p := &lister{id: "p", err: boom}
		if l, err := c.Models(t.Context(), p, Access{}); len(l) != 0 || !errors.Is(err, boom) {
			t.Errorf("%v, %v", l, err)
		}
		p.err = nil
		if l, err := c.Models(t.Context(), p, Access{}); len(l) != 1 || err != nil {
			t.Errorf("the error was kept: %v, %v", l, err)
		}
		time.Sleep(modelsFresh + time.Second)
		p.err = boom
		if l, err := c.Models(t.Context(), p, Access{}); len(l) != 1 || !errors.Is(err, boom) {
			t.Errorf("the last known list is gone: %v, %v", l, err)
		}
	})
}

func TestModelCacheDoesNotWaitForever(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var c ModelCache
		start := time.Now()
		if _, err := c.Models(t.Context(), &lister{id: "p", wait: time.Hour}, Access{}); err == nil || time.Since(start) > time.Minute {
			t.Errorf("%v after %s", err, time.Since(start))
		}
	})
}

func TestModelCacheIsRefreshedOnRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var c ModelCache
		p := &lister{id: "p"}
		_, _ = c.Models(t.Context(), p, Access{})
		if l, err := c.Refresh(t.Context(), p, Access{}); len(l) != 1 || err != nil || p.asked != 2 {
			t.Errorf("%v, %v, asked %d times", l, err, p.asked)
		}
		p.err = errors.New("boom")
		if l, err := c.Refresh(t.Context(), p, Access{}); len(l) != 1 || err == nil {
			t.Errorf("the known list is gone: %v, %v", l, err)
		}
		if l, err := c.Models(t.Context(), p, Access{}); len(l) != 1 || err != nil || p.asked != 3 {
			t.Errorf("a failed refresh spoils the list: %v, %v", l, err)
		}
	})
}
