package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Report contention as it happens so the server can wait for every process
// to reach the limiter before it lets either of the first two queries finish.
type diagnostics struct {
	buf     bytes.Buffer
	waiting chan<- struct{}
}

func (d *diagnostics) Write(p []byte) (int, error) {
	n, err := d.buf.Write(p)
	if d.waiting != nil && strings.Contains(d.buf.String(), "waiting for a query slot") {
		d.waiting <- struct{}{}
		d.waiting = nil
	}
	return n, err
}

func TestSQLQueryLimit(t *testing.T) {
	// Isolate the real binary's lock files from any queries running on this Mac.
	dir := t.TempDir()
	bin := filepath.Join(dir, "betterheap.exe")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	const count = 6
	for _, tc := range []struct {
		name  string
		limit int
		kill  bool
	}{
		{"uncapped by default", 0, false},
		{"two slots", 2, false},
		{"killed holder", 2, true},
		{"three slots", 3, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			env := []string{"HOME=" + home, "USERPROFILE=" + home}
			want := tc.limit
			if tc.limit == 0 {
				want = count
			} else {
				set := exec.Command(bin, "config", "concurrency", strconv.Itoa(tc.limit))
				set.Env = env
				if out, err := set.CombinedOutput(); err != nil {
					t.Fatalf("configure: %v\n%s", err, out)
				}
			}
			started := make(chan int, count)
			waiting := make(chan struct{}, count)
			release := make(chan struct{})
			var active atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				id, _ := strconv.Atoi(r.URL.Path[1:])
				if n := active.Add(1); !tc.kill && int(n) > want {
					t.Errorf("%d concurrent queries", n)
				}
				// Send headers so a lock dropped as soon as HTTP.Do returns
				// would let another process through.
				w.(http.Flusher).Flush()
				started <- id
				select {
				case <-r.Context().Done():
				case <-release:
				}
				active.Add(-1)
				fmt.Fprintln(w, "1")
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			var cmds [count]*exec.Cmd
			var stdout [count]bytes.Buffer
			var stderr [count]diagnostics
			for i := range cmds {
				cmd := exec.CommandContext(ctx, bin, "sql", "SELECT 1")
				cmd.Env = append(env,
					fmt.Sprintf("BETTERHEAP_CONFIG=%s/%d/config.json", home, i),
					fmt.Sprintf("BETTERHEAP_QUERY_HOST=%s/%d", server.URL, i),
				)
				stderr[i].waiting = waiting
				cmd.Stdout, cmd.Stderr = &stdout[i], &stderr[i]
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				cmds[i] = cmd
				t.Cleanup(func() {
					if cmd.ProcessState == nil {
						cmd.Wait()
					}
				})
			}

			var holders []int
			for range count {
				select {
				case id := <-started:
					holders = append(holders, id)
				case <-waiting:
				case <-ctx.Done():
					t.Fatal("timed out waiting for queries to start or queue")
				}
			}
			if len(holders) != want {
				t.Fatalf("got %d simultaneous requests, want %d", len(holders), want)
			}
			if tc.limit == 0 {
				if _, err := os.Stat(filepath.Join(home, ".betterheap")); !os.IsNotExist(err) {
					t.Fatalf("uncapped queries should not create ~/.betterheap, stat error: %v", err)
				}
			}
			killed := -1
			if tc.kill {
				killed = holders[0]
				if err := cmds[killed].Process.Kill(); err != nil {
					t.Fatal(err)
				}
				// The other holder is still blocked on its response.
				select {
				case <-started:
				case <-ctx.Done():
					t.Fatal("no waiter took the killed process's slot")
				}
			}
			close(release)
			for i, cmd := range cmds {
				err := cmd.Wait()
				if i == killed {
					continue
				}
				if err != nil || stdout[i].String() != "1\n" || strings.Count(stderr[i].buf.String(), "waiting") > 1 {
					t.Errorf("query %d: %v, stdout %q, stderr %q", i, err, stdout[i].String(), stderr[i].buf.String())
				}
			}
		})
	}
}
