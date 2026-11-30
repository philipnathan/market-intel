package extract

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestNewBuildsClientWithTimeoutAndDefaults(t *testing.T) {
	t.Parallel()

	client := New(Options{
		Timeout:        2 * time.Second,
		MaxBodyBytes:   1024,
		RetryAttempts:  4,
		RetryBaseDelay: 2 * time.Second,
	})

	if client.httpClient == nil {
		t.Fatal("httpClient is nil")
	}
	if client.httpClient.Timeout != 2*time.Second {
		t.Fatalf("timeout = %s, want 2s", client.httpClient.Timeout)
	}
	if client.httpClient.CheckRedirect == nil {
		t.Fatal("CheckRedirect is nil, want the redirect limit")
	}
	if client.maxBodyBytes != 1024 {
		t.Fatalf("maxBodyBytes = %d, want 1024", client.maxBodyBytes)
	}
	if client.retryAttempts != 4 || client.retryBaseDelay != 2*time.Second {
		t.Fatalf("retry settings = %d / %s, want 4 / 2s", client.retryAttempts, client.retryBaseDelay)
	}
	if client.sleep == nil || client.jitter == nil || client.now == nil {
		t.Fatal("one of the test-friendly defaults is nil")
	}
	if client.robotsCacheTTL != time.Hour {
		t.Fatalf("robotsCacheTTL = %s, want 1h", client.robotsCacheTTL)
	}

	if err := client.sleep(context.Background(), 0); err != nil {
		t.Fatalf("sleep(0) returned error: %v", err)
	}

	wait := client.jitter(time.Second)
	if wait < 750*time.Millisecond || wait > 1250*time.Millisecond {
		t.Fatalf("jitter(1s) = %s, want within 750ms..1250ms", wait)
	}

	if age := time.Since(client.now()); age < 0 || age > time.Minute {
		t.Fatalf("now() is %s away from the current time", age)
	}
}

func TestNewKeepsInjectedClientAndOverrides(t *testing.T) {
	t.Parallel()

	injected := &http.Client{}
	called := false
	client := New(Options{
		Client:         injected,
		Sleep:          func(context.Context, time.Duration) error { called = true; return nil },
		Jitter:         func(wait time.Duration) time.Duration { return wait },
		RobotsCacheTTL: 5 * time.Minute,
		Now:            func() time.Time { return time.Unix(0, 0) },
	})

	if client.httpClient != injected {
		t.Fatal("New replaced the injected HTTP client")
	}
	if err := client.sleep(context.Background(), time.Second); err != nil {
		t.Fatalf("sleep returned error: %v", err)
	}
	if !called {
		t.Fatal("New did not keep the injected sleeper")
	}
	if got := client.jitter(3 * time.Second); got != 3*time.Second {
		t.Fatalf("jitter = %s, want the injected value", got)
	}
	if client.robotsCacheTTL != 5*time.Minute {
		t.Fatalf("robotsCacheTTL = %s, want 5m", client.robotsCacheTTL)
	}
	if got := client.now(); !got.Equal(time.Unix(0, 0)) {
		t.Fatalf("now() = %s, want the injected clock", got)
	}
}
