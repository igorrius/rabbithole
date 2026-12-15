package guidance

import (
	"context"
	"slices"
	"sync"
)

const (
	atOnce = 2 // questions somebody waits for
	atMost = 4 // with those finished only for the cache
)

// queue decides which question runs next: a conversation before the rest, and
// nothing that nobody waits for any more.
type queue struct {
	mu      sync.Mutex
	running []*ticket
	waiting []*ticket
}

type ticket struct {
	urgent  bool
	watched func() bool
	ready   chan struct{}
}

// enter waits for a turn. Every successful enter needs a leave.
func (q *queue) enter(ctx context.Context, t *ticket) error {
	t.ready = make(chan struct{})
	q.mu.Lock()
	q.waiting = append(q.waiting, t)
	q.mu.Unlock()
	q.next()
	select {
	case <-t.ready:
		return nil
	case <-ctx.Done():
		q.leave(t)
		return ctx.Err()
	}
}

func (q *queue) leave(t *ticket) {
	same := func(x *ticket) bool { return x == t }
	q.mu.Lock()
	q.running = slices.DeleteFunc(q.running, same)
	q.waiting = slices.DeleteFunc(q.waiting, same)
	q.mu.Unlock()
	q.next()
}

// next starts what may start now. Call it when somebody has left, too.
func (q *queue) next() {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.running) < atMost {
		busy := 0
		for _, t := range q.running {
			if t.watched() {
				busy++
			}
		}
		if busy >= atOnce {
			return
		}
		i := slices.IndexFunc(q.waiting, func(t *ticket) bool { return t.urgent && t.watched() })
		if i < 0 {
			i = slices.IndexFunc(q.waiting, func(t *ticket) bool { return t.watched() })
		}
		if i < 0 {
			return
		}
		t := q.waiting[i]
		q.waiting = slices.Delete(q.waiting, i, i+1)
		q.running = append(q.running, t)
		close(t.ready)
	}
}
