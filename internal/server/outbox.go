package server

import (
	"context"
	"sync"
)

// Outbox is what all versions of a review share when they write to the merge request:
// the reviewer may switch to new commits while comments are on their way.
type Outbox struct {
	ctx context.Context

	mu sync.Mutex
	// tried are replies of which it is not known whether they have arrived, with the
	// number of messages there were before.
	tried map[unclear]int
}

type unclear struct{ discussion, body string }

// NewOutbox returns one that works until ctx ends.
func NewOutbox(ctx context.Context) *Outbox {
	return &Outbox{ctx: ctx, tried: map[unclear]int{}}
}

// open waits for its turn. The context it returns ends with rabbithole, not with the
// request or the version of the review: what was sent has to be remembered.
func (o *Outbox) open(request context.Context) (ctx context.Context, done func()) {
	o.mu.Lock()
	ctx, cancel := context.WithCancel(context.WithoutCancel(request))
	stop := context.AfterFunc(o.ctx, cancel)
	return ctx, func() {
		stop()
		cancel()
		o.mu.Unlock()
	}
}
