package client

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

// Keep one pair of slots across shells, even with different config paths or
// TMPDIRs. A single query with write access prepares both files for agents
// whose sandboxes can only open existing files in the user's home directory.
func querySlots() ([]*flock.Flock, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(home, ".betterheap", "cache")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}

	// Leave two of Better Stack's four slots for production paging. Never
	// unlink the files. The OS releases the locks even if a process is killed.
	slots := []*flock.Flock{
		flock.New(filepath.Join(dir, "query-1.lock")),
		flock.New(filepath.Join(dir, "query-2.lock")),
	}
	for _, slot := range slots {
		f, err := os.OpenFile(slot.Path(), os.O_CREATE|os.O_RDONLY, 0o600)
		if err != nil {
			return nil, err
		}
		f.Close()
	}
	return slots, nil
}

func acquireQuerySlot(ctx context.Context) (*flock.Flock, error) {
	slots, err := querySlots()
	if errors.Is(err, os.ErrPermission) {
		return nil, fmt.Errorf("prepare query locks: %w. Run betterheap sql 'SELECT 1' once with write access to ~/.betterheap/cache", err)
	}
	if err != nil {
		return nil, fmt.Errorf("prepare query locks: %w", err)
	}
	warned := false
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, slot := range slots {
			ok, err := slot.TryLock()
			if err != nil {
				return nil, fmt.Errorf("lock query slot: %w", err)
			}
			if ok {
				return slot, nil
			}
		}
		if !warned {
			fmt.Fprintln(stderr, "betterheap: waiting for a query slot (2 local queries already running)")
			warned = true
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
