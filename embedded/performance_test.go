package embedded

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

// Explicit opt-in keeps hardware timings out of CI assertions.
func TestMeasurements(t *testing.T) {
	if os.Getenv("OLONGHON_MEASURE") != "1" {
		return
	}
	p, a := sample()
	dir := filepath.Join(t.TempDir(), "history")
	r := start(t, p, a, Options{Directory: dir})
	l := limits
	l.Requests = 100000
	l.Bytes = 1 << 26
	g := issue(t, r, user, l, health)
	measure := func(label string, n, workers int, fn func()) {
		times := make([]time.Duration, n)
		var wg sync.WaitGroup
		start := time.Now()
		for w := 0; w < workers; w++ {
			wg.Go(func() {
				for i := w; i < n; i += workers {
					before := time.Now()
					fn()
					times[i] = time.Since(before)
				}
			})
		}
		wg.Wait()
		elapsed := time.Since(start)
		slices.Sort(times)
		fmt.Printf("%s n=%d p50=%v p95=%v p99=%v rate=%.0f/s\n", label, n, times[n/2], times[n*95/100], times[n*99/100], float64(n)/elapsed.Seconds())
	}
	measure("policy", 20000, 1, func() {
		if r.Simulate(user, g.ID, health) != allowed {
			t.Error("policy")
		}
	})
	ctx := t.Context()
	rows, _ := a["health"].Read(ctx, user, health)
	measure("filter", 10000, 1, func() { project(ctx, p.Rules[0], a["health"], rows) })
	execute := func() {
		if r.Execute(ctx, user, g.ID, health).Decision != allowed {
			t.Error("read")
		}
	}
	measure("read", 10000, 1, execute)
	measure("read8", 10000, 8, execute)
	measure("flush512", 100, 1, func() {
		if r.Flush() != nil {
			t.Error("flush")
		}
	})
	info, err := os.Stat(filepath.Join(dir, "events.json"))
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("snapshot bytes", info.Size())
	measure("startup", 1000, 1, func() {
		x, err := New(p, a, Options{})
		if err != nil {
			t.Error(err)
			return
		}
		x.Close()
	})
	reader := a["health"]
	var entered chan struct{}
	reader.Read = func(ctx context.Context, _ Identity, _ Target) ([]Row, error) {
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	a["health"] = reader
	for _, mode := range []string{"cancel", "revoke"} {
		x := start(t, p, a, Options{})
		var times []time.Duration
		for range 200 {
			entered = make(chan struct{})
			gr := issue(t, x, user, limits, health)
			child, cancel := context.WithCancel(ctx)
			done := make(chan Result, 1)
			go func() { done <- x.Execute(child, user, gr.ID, health) }()
			<-entered
			before := time.Now()
			if mode == "revoke" {
				x.Revoke(gr.ID)
			} else {
				cancel()
			}
			result := <-done
			times = append(times, time.Since(before))
			if result.Decision == allowed {
				t.Fatal("late result")
			}
			cancel()
			x.Revoke(gr.ID)
		}
		slices.Sort(times)
		fmt.Printf("%s n=200 p50=%v p95=%v p99=%v\n", mode, times[100], times[190], times[198])
	}
}
