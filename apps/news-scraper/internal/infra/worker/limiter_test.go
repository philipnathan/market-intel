package worker_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/worker"
)

func TestLimiterSharesOneLimitPerHost(t *testing.T) {
	limiter := worker.NewLimiter(1, 1)
	ctx := context.Background()

	if err := limiter.Wait(ctx, "https://Example.COM/one"); err != nil {
		t.Fatalf("first request: %v", err)
	}
	if err := limiter.Wait(ctx, "https://other.example/one"); err != nil {
		t.Fatalf("other host: %v", err)
	}
	if err := limiter.Wait(ctx, "https://example.com:8080/one"); err != nil {
		t.Fatalf("same host on another port: %v", err)
	}

	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()

	if err := limiter.Wait(short, "https://EXAMPLE.com/two"); err == nil {
		t.Fatal("second request to the same host did not wait")
	}
}

func TestLimiterAllowsTheConfiguredBurstThenPaces(t *testing.T) {
	limiter := worker.NewLimiter(1, 2)

	for request := range 2 {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		err := limiter.Wait(ctx, "https://burst.example/article")
		cancel()

		if err != nil {
			t.Fatalf("burst request %d: %v", request+1, err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	if err := limiter.Wait(ctx, "https://burst.example/next"); err == nil {
		t.Fatal("request after the burst did not wait")
	}
}

func TestLimiterReturnsACancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := worker.NewLimiter(1, 1).Wait(ctx, "https://example.com/article")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait() error = %v, want context.Canceled", err)
	}
}

func TestLimiterAcceptsURLsWithoutAHost(t *testing.T) {
	limiter := worker.NewLimiter(1, 1)
	ctx := context.Background()

	for _, rawURL := range []string{"://bad", "", "example.com/path", "/relative"} {
		if err := limiter.Wait(ctx, rawURL); err != nil {
			t.Fatalf("Wait(%q): %v", rawURL, err)
		}
	}
}

func TestLimiterFallsBackForInvalidSettings(t *testing.T) {
	rates := []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1)}

	for _, rps := range rates {
		t.Run(fmt.Sprintf("rps=%v", rps), func(t *testing.T) {
			limiter := worker.NewLimiter(rps, 0)

			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()

			if err := limiter.Wait(ctx, "https://invalid-settings.example/article"); err != nil {
				t.Fatalf("rate %v: %v", rps, err)
			}
		})
	}
}

func TestLimiterIsSafeForConcurrentUse(t *testing.T) {
	limiter := worker.NewLimiter(10000, 100)

	var wg sync.WaitGroup

	for range 50 {
		wg.Add(1)

		go func() {
			defer wg.Done()

			if err := limiter.Wait(context.Background(), "https://example.com/article"); err != nil {
				t.Errorf("Wait() error: %v", err)
			}
		}()
	}

	wg.Wait()
}

func TestLimiterErrorDoesNotLeakCredentials(t *testing.T) {
	limiter := worker.NewLimiter(1, 1)
	ctx := context.Background()

	if err := limiter.Wait(ctx, "https://user:secret@example.com/one"); err != nil {
		t.Fatalf("first request: %v", err)
	}

	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()

	err := limiter.Wait(short, "https://user:secret@example.com/two")
	if err == nil {
		t.Fatal("second request to the same host did not wait")
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("error %q leaks the password", err)
	}
}
