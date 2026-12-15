package guide

import (
	"context"
	"sync"
	"time"
)

const (
	modelsFresh   = time.Hour
	modelsTimeout = 15 * time.Second
)

// ModelCache remembers which models the providers offer. The zero value is ready to use.
type ModelCache struct {
	mu    sync.Mutex
	lists map[modelsKey]*modelList
}

// modelsKey includes the access: accounts may see different models.
type modelsKey struct {
	provider string
	access   Access
}

type modelList struct {
	turn   chan struct{} // held while asking
	models []Model
	at     time.Time
}

// Models returns the models of p, asking it at most once an hour. When that
// fails, the last known list comes with the error.
func (c *ModelCache) Models(ctx context.Context, p Provider, a Access) ([]Model, error) {
	return c.get(ctx, p, a, modelsFresh)
}

// Refresh is Models that asks p in any case.
func (c *ModelCache) Refresh(ctx context.Context, p Provider, a Access) ([]Model, error) {
	return c.get(ctx, p, a, 0)
}

func (c *ModelCache) get(ctx context.Context, p Provider, a Access, fresh time.Duration) ([]Model, error) {
	ctx, cancel := context.WithTimeout(ctx, modelsTimeout)
	defer cancel()
	l := c.list(modelsKey{p.ID(), a})
	select {
	case l.turn <- struct{}{}:
		defer func() { <-l.turn }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if !l.at.IsZero() && time.Since(l.at) < fresh {
		return l.models, nil
	}
	models, err := p.Models(ctx, a)
	if err != nil {
		return l.models, err
	}
	l.models, l.at = models, time.Now()
	return models, nil
}

func (c *ModelCache) list(k modelsKey) *modelList {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lists == nil {
		c.lists = map[modelsKey]*modelList{}
	}
	if c.lists[k] == nil {
		c.lists[k] = &modelList{turn: make(chan struct{}, 1)}
	}
	return c.lists[k]
}
