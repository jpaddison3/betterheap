package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Concurrency is shared across profiles. Keeping it outside config.json also
// lets bslog users opt in without disabling their credential fallback.
type Concurrency struct {
	Limit int // zero means uncapped
	dir   string
}

func (c Concurrency) SlotPath(i int) string {
	return filepath.Join(c.dir, "cache", fmt.Sprintf("query-%d.lock", i+1))
}

func parseConcurrency(value string) (int, error) {
	// Setting the limit prepares one file per slot, so bound the work on typos.
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n < 0 || n > 1024 {
		return 0, errors.New("concurrency must be an integer from 0 (uncapped) to 1024")
	}
	return n, nil
}

func LoadConcurrency() (Concurrency, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		// With an explicit --config the CLI can run without a home directory.
		return Concurrency{}, nil
	}
	c := Concurrency{dir: filepath.Join(home, ".betterheap")}
	b, err := os.ReadFile(filepath.Join(c.dir, "concurrency"))
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	c.Limit, err = parseConcurrency(string(b))
	return c, err
}

func SetConcurrency(value string) error {
	n, err := parseConcurrency(value)
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	c := Concurrency{dir: filepath.Join(home, ".betterheap"), Limit: n}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return err
	}
	// Prepare every file before publishing the setting so read-only agent
	// sandboxes can take any slot. Never unlink files a process may still hold.
	if n > 0 {
		if err := os.MkdirAll(filepath.Join(c.dir, "cache"), 0o700); err != nil {
			return err
		}
		for i := range n {
			f, err := os.OpenFile(c.SlotPath(i), os.O_CREATE|os.O_RDONLY, 0o600)
			if err != nil {
				return err
			}
			f.Close()
		}
	}

	// Readers should always see a complete number, including during a change.
	tmp, err := os.CreateTemp(c.dir, ".concurrency-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = fmt.Fprintln(tmp, n)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(c.dir, "concurrency"))
}
