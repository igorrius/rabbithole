package parallel

import (
	"context"
	"sync/atomic"
	"testing"
)

func TestEach(t *testing.T) {
	done := make([]atomic.Int32, 100)
	Each(t.Context(), len(done), func(i int) { done[i].Add(1) })
	for i := range done {
		if n := done[i].Load(); n != 1 {
			t.Fatalf("%d was done %d times", i, n)
		}
	}
	Each(t.Context(), 0, func(int) { t.Fatal("there is nothing to do") })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	Each(ctx, 5, func(int) { t.Fatal("it has ended") })
}
