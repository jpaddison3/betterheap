package client

import (
	"context"
	"fmt"
	"time"

	"github.com/gofrs/flock"
	"github.com/jpaddison3/betterheap/internal/config"
)

// Each attempt holds one lock through response close. The OS releases it
// on process exit, even after a kill. An uncapped query needs no lock.
func acquireQuerySlot(ctx context.Context) (*flock.Flock, error) {
	warned := false
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Re-read while queued so a change or disabling the cap wakes waiters.
		c, err := config.LoadConcurrency()
		if err != nil || c.Limit == 0 {
			return nil, err
		}
		for i := range c.Limit {
			slot := flock.New(c.SlotPath(i))
			ok, err := slot.TryLock()
			if err != nil {
				return nil, fmt.Errorf("lock query slot: %w. Run 'betterheap config concurrency %d' with write access to restore the lock files", err, c.Limit)
			}
			if ok {
				return slot, nil
			}
		}
		if !warned {
			fmt.Fprintf(stderr, "betterheap: waiting for a query slot (local limit %d)\n", c.Limit)
			warned = true
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
