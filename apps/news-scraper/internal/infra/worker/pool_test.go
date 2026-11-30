package worker_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/worker"
)

func TestPoolRunsEveryIndexOnce(t *testing.T) {
	const count = 20

	pool := worker.New(3)

	var (
		mu   sync.Mutex
		seen = make(map[int]int, count)
	)

	err := pool.Do(context.Background(), count, func(_ context.Context, index int) error {
		mu.Lock()
		seen[index]++
		mu.Unlock()

		return nil
	})
	if err != nil {
		t.Fatalf("Do() error: %v", err)
	}

	if len(seen) != count {
		t.Fatalf("ran %d indices, want %d", len(seen), count)
	}
	for index := 0; index < count; index++ {
		if seen[index] != 1 {
			t.Fatalf("index %d ran %d times, want once", index, seen[index])
		}
	}
}

func TestPoolDoesNotExceedItsLimit(t *testing.T) {
	const (
		limit = 2
		count = 6
	)

	pool := worker.New(limit)

	var (
		running atomic.Int64
		peak    atomic.Int64
	)

	reached := make(chan struct{}, 1)
	release := make(chan struct{})

	job := func(_ context.Context, _ int) error {
		current := running.Add(1)
		defer running.Add(-1)

		for {
			high := peak.Load()
			if current <= high || peak.CompareAndSwap(high, current) {
				break
			}
		}
		if current == limit {
			select {
			case reached <- struct{}{}:
			default:
			}
		}

		<-release

		return nil
	}

	done := make(chan error, 1)
	go func() {
		done <- pool.Do(context.Background(), count, job)
	}()

	select {
	case <-reached:
	case <-time.After(2 * time.Second):
		t.Fatal("the pool never reached its limit; it may not run jobs concurrently")
	}
	close(release)

	if err := <-done; err != nil {
		t.Fatalf("Do() error: %v", err)
	}
	if got := peak.Load(); got > limit {
		t.Fatalf("peak concurrency = %d, want at most %d", got, limit)
	}
}

func TestPoolKeepsRunningAfterAJobFails(t *testing.T) {
	boom := errors.New("boom")

	pool := worker.New(2)

	var calls atomic.Int64

	err := pool.Do(context.Background(), 3, func(_ context.Context, index int) error {
		calls.Add(1)
		if index == 1 {
			return boom
		}

		return nil
	})

	if !errors.Is(err, boom) {
		t.Fatalf("Do() error = %v, want the failing job's error", err)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("jobs ran %d times, want 3; one failure must not stop the others", got)
	}
}

func TestPoolStartsNothingWhenTheContextIsAlreadyCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var calls atomic.Int64

	err := worker.New(2).Do(ctx, 5, func(_ context.Context, _ int) error {
		calls.Add(1)

		return nil
	})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Do() error = %v, want context.Canceled", err)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("jobs ran %d times after cancellation, want 0", got)
	}
}

func TestPoolStopsStartingJobsAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	var calls atomic.Int64

	err := worker.New(1).Do(ctx, 5, func(_ context.Context, _ int) error {
		calls.Add(1)
		cancel()

		return nil
	})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Do() error = %v, want context.Canceled", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("jobs ran %d times, want only the one that cancelled", got)
	}
}

func TestPoolTreatsANonPositiveLimitAsOne(t *testing.T) {
	for _, limit := range []int{0, -1} {
		t.Run(fmt.Sprintf("limit=%d", limit), func(t *testing.T) {
			pool := worker.New(limit)

			var calls atomic.Int64
			done := make(chan error, 1)

			go func() {
				done <- pool.Do(context.Background(), 3, func(_ context.Context, _ int) error {
					calls.Add(1)

					return nil
				})
			}()

			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("Do() error: %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("Do() did not finish; a non-positive limit may have stalled the pool")
			}

			if got := calls.Load(); got != 3 {
				t.Fatalf("jobs ran %d times, want 3", got)
			}
		})
	}
}

func TestPoolHandlesZeroCountAndALimitAboveTheCount(t *testing.T) {
	var calls atomic.Int64

	if err := worker.New(5).Do(context.Background(), 0, func(_ context.Context, _ int) error {
		calls.Add(1)

		return nil
	}); err != nil {
		t.Fatalf("zero count: %v", err)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("zero count ran %d jobs, want 0", got)
	}

	if err := worker.New(10).Do(context.Background(), 3, func(_ context.Context, _ int) error {
		calls.Add(1)

		return nil
	}); err != nil {
		t.Fatalf("limit above count: %v", err)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("limit above count ran %d jobs, want 3", got)
	}
}

func TestPoolIsSafeForConcurrentCalls(t *testing.T) {
	pool := worker.New(2)

	var (
		calls atomic.Int64
		wg    sync.WaitGroup
	)

	for range 4 {
		wg.Add(1)

		go func() {
			defer wg.Done()

			err := pool.Do(context.Background(), 5, func(_ context.Context, _ int) error {
				calls.Add(1)

				return nil
			})
			if err != nil {
				t.Errorf("Do() error: %v", err)
			}
		}()
	}

	wg.Wait()

	if got := calls.Load(); got != 20 {
		t.Fatalf("jobs ran %d times, want 20", got)
	}
}
