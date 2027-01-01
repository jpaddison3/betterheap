package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConcurrencySetting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BETTERHEAP_CONFIG", "")
	if err := SetConcurrency("2"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "-1", "1.5", "1025"} {
		if err := SetConcurrency(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	c, err := LoadConcurrency()
	if err != nil || c.Limit != 2 {
		t.Fatalf("limit = %d, err = %v", c.Limit, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".betterheap", "config.json")); !os.IsNotExist(err) {
		t.Fatal("setting concurrency must leave bslog fallback intact")
	}
	for i := range c.Limit {
		if _, err := os.Stat(c.SlotPath(i)); err != nil {
			t.Fatalf("slot not prepared for read-only sandbox: %v", err)
		}
	}
	if err := SetConcurrency("0"); err != nil {
		t.Fatal(err)
	}
	if c, err := LoadConcurrency(); err != nil || c.Limit != 0 {
		t.Fatalf("disabled limit = %d, err = %v", c.Limit, err)
	}
}
