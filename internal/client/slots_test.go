package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jpaddison3/betterheap/internal/config"
)

func TestStreamSharesSlotsWithSQL(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := config.SetConcurrency("2"); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, `{"value":1}`)
	}))
	defer server.Close()
	c := NewQueryClient(server.URL, "", "", "", false)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	first, err := acquireQuerySlot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()

	// While Stream holds the second slot, raw SQL should queue and honor
	// cancellation. Returning an error from the callback must free the slot.
	stop := errors.New("stop reading")
	_, err = c.Stream(ctx, "SELECT 1", func(Row) error {
		short, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
		defer cancel()
		if _, err := c.RawBytes(short, "SELECT 1"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected a queued query to time out, got %v", err)
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatalf("expected callback error, got %v", err)
	}
	if _, err := c.RawBytes(ctx, "SELECT 1"); err != nil {
		t.Fatalf("query after stream stopped: %v", err)
	}
}
