package client

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/gofrs/flock"
)

// Use one location across shells and agent sandboxes. They can have different
// TMPDIRs and config paths, and the sandbox can't write to ~/Library/Caches.
var queryLockRoot string // set at link time for isolated CLI tests

func acquireQuerySlot(ctx context.Context) (*flock.Flock, error) {
	root := queryLockRoot
	if root == "" {
		root = "/tmp"
		if runtime.GOOS == "windows" {
			root = os.TempDir()
		}
	}
	dir := filepath.Join(root, fmt.Sprintf("betterheap-%d", os.Getuid()))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create query lock directory: %w", err)
	}

	// Leave two of Better Stack's four slots for production paging. Keep the
	// files in place so every process locks the same inodes, even after a kill.
	slots := []*flock.Flock{
		flock.New(filepath.Join(dir, "query-1.lock")),
		flock.New(filepath.Join(dir, "query-2.lock")),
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
