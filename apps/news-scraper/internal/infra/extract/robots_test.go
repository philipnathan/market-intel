package extract

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

var robotsNow = time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)

func newRobotsServer(t *testing.T, status int, body string, delay time.Duration) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/robots.txt" {
			t.Errorf("unexpected request path %q; only robots.txt should be fetched", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if delay > 0 {
			time.Sleep(delay)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)

	return server, &requests
}

func TestRobotsAllowsAndDisallows(t *testing.T) {
	t.Parallel()

	body := "User-agent: *\nDisallow: /private\nAllow: /private/public\n"
	server, requests := newRobotsServer(t, http.StatusOK, body, 0)
	client := testClient(t, Options{
		Now:            func() time.Time { return robotsNow },
		RobotsCacheTTL: time.Hour,
	})
	ctx := context.Background()

	if err := client.allowed(ctx, server.URL+"/public"); err != nil {
		t.Fatalf("allowed(/public) returned error: %v", err)
	}

	err := client.allowed(ctx, server.URL+"/private/x")
	if err == nil {
		t.Fatal("allowed(/private/x) returned nil, want a disallow")
	}
	if !eris.Is(err, domain.ErrRobotsDisallowed) {
		t.Fatalf("error = %q, want domain.ErrRobotsDisallowed", err)
	}
	if !strings.Contains(err.Error(), "/private/x") {
		t.Fatalf("error = %q, want it to name the page", err)
	}

	if err := client.allowed(ctx, server.URL+"/private/public/x"); err != nil {
		t.Fatalf("allowed(/private/public/x) returned error: %v", err)
	}

	if got := requests.Load(); got != 1 {
		t.Fatalf("robots requests = %d, want 1 from the cache", got)
	}
}

func TestRobotsWildcardsAndQuery(t *testing.T) {
	t.Parallel()

	body := "User-agent: *\nDisallow: /*.pdf$\nDisallow: /search?q=secret\n"
	server, _ := newRobotsServer(t, http.StatusOK, body, 0)
	client := testClient(t, Options{
		Now:            func() time.Time { return robotsNow },
		RobotsCacheTTL: time.Hour,
	})
	ctx := context.Background()

	tests := []struct {
		name      string
		path      string
		wantAllow bool
	}{
		{name: "wildcard suffix", path: "/docs/file.pdf", wantAllow: false},
		{name: "suffix with query", path: "/docs/file.pdf?download=1", wantAllow: true},
		{name: "query secret", path: "/search?q=secret", wantAllow: false},
		{name: "query public", path: "/search?q=public", wantAllow: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := client.allowed(ctx, server.URL+tt.path)
			gotAllow := err == nil
			if gotAllow != tt.wantAllow {
				t.Fatalf("allowed(%s) error = %v, want allow=%v", tt.path, err, tt.wantAllow)
			}
		})
	}
}

func TestRobotsStatusSemantics(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		status         int
		body           string
		wantDisallowed bool
	}{
		{name: "not found allows", status: http.StatusNotFound},
		{name: "gone allows", status: http.StatusGone},
		{name: "unauthorized disallows", status: http.StatusUnauthorized, wantDisallowed: true},
		{name: "forbidden disallows", status: http.StatusForbidden, wantDisallowed: true},
		{name: "rate limited disallows", status: http.StatusTooManyRequests, wantDisallowed: true},
		{name: "server error disallows", status: http.StatusInternalServerError, wantDisallowed: true},
		{name: "bad request allows", status: http.StatusBadRequest},
		{name: "malformed allows", status: http.StatusOK, body: "%%% not a robots file"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			server, _ := newRobotsServer(t, tt.status, tt.body, 0)
			client := testClient(t, Options{
				Now:            func() time.Time { return robotsNow },
				RobotsCacheTTL: time.Hour,
			})

			err := client.allowed(context.Background(), server.URL+"/page")
			gotDisallowed := eris.Is(err, domain.ErrRobotsDisallowed)
			if gotDisallowed != tt.wantDisallowed {
				t.Fatalf("disallowed = %v (err %v), want %v", gotDisallowed, err, tt.wantDisallowed)
			}
		})
	}
}

func TestRobotsTransportErrorDisallows(t *testing.T) {
	t.Parallel()

	client := testClient(t, Options{
		Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return nil, eris.New("connection refused")
		})},
		Now:            func() time.Time { return robotsNow },
		RobotsCacheTTL: time.Hour,
	})

	err := client.allowed(context.Background(), "https://article.example/page")
	if !eris.Is(err, domain.ErrRobotsDisallowed) {
		t.Fatalf("error = %v, want domain.ErrRobotsDisallowed", err)
	}
}

func TestRobotsCacheExpires(t *testing.T) {
	t.Parallel()

	now := robotsNow
	server, requests := newRobotsServer(t, http.StatusOK, "User-agent: *\nAllow: /\n", 0)
	client := testClient(t, Options{
		Now:            func() time.Time { return now },
		RobotsCacheTTL: time.Hour,
	})
	ctx := context.Background()

	if err := client.allowed(ctx, server.URL+"/page"); err != nil {
		t.Fatalf("first allowed() returned error: %v", err)
	}
	if err := client.allowed(ctx, server.URL+"/page"); err != nil {
		t.Fatalf("cached allowed() returned error: %v", err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("robots requests = %d, want 1 before expiry", got)
	}

	now = now.Add(61 * time.Minute)

	if err := client.allowed(ctx, server.URL+"/page"); err != nil {
		t.Fatalf("allowed() after expiry returned error: %v", err)
	}
	if got := requests.Load(); got != 2 {
		t.Fatalf("robots requests = %d, want 2 after expiry", got)
	}
}

func TestRobotsFailureCacheExpiresAfterFiveMinutes(t *testing.T) {
	t.Parallel()

	now := robotsNow
	server, requests := newRobotsServer(t, http.StatusInternalServerError, "", 0)
	client := testClient(t, Options{
		Now:            func() time.Time { return now },
		RobotsCacheTTL: time.Hour,
	})
	ctx := context.Background()

	if err := client.allowed(ctx, server.URL+"/page"); !eris.Is(err, domain.ErrRobotsDisallowed) {
		t.Fatalf("first allowed() = %v, want a disallow", err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("robots requests = %d, want 1", got)
	}

	now = now.Add(4 * time.Minute)

	if err := client.allowed(ctx, server.URL+"/page"); !eris.Is(err, domain.ErrRobotsDisallowed) {
		t.Fatalf("cached failure = %v, want a disallow", err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("robots requests = %d, want the failure cached", got)
	}

	now = now.Add(2 * time.Minute)

	if err := client.allowed(ctx, server.URL+"/page"); !eris.Is(err, domain.ErrRobotsDisallowed) {
		t.Fatalf("expired failure = %v, want a disallow", err)
	}
	if got := requests.Load(); got != 2 {
		t.Fatalf("robots requests = %d, want 2 after the failure TTL", got)
	}
}

func TestRobotsConcurrentChecksShareOneRequest(t *testing.T) {
	t.Parallel()

	server, requests := newRobotsServer(t, http.StatusOK, "User-agent: *\nAllow: /\n", 20*time.Millisecond)
	client := testClient(t, Options{
		Now:            func() time.Time { return robotsNow },
		RobotsCacheTTL: time.Hour,
	})

	const callers = 20
	var wg sync.WaitGroup
	errs := make(chan error, callers)
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- client.allowed(context.Background(), server.URL+"/page")
		}()
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent allowed() returned error: %v", err)
		}
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("robots requests = %d, want 1 shared request", got)
	}
}

func TestRobotsUsesPageHostAndPort(t *testing.T) {
	t.Parallel()

	hosts := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hosts <- r.Host
		_, _ = w.Write([]byte("User-agent: *\nAllow: /\n"))
	}))
	t.Cleanup(server.Close)

	client := testClient(t, Options{
		Now:            func() time.Time { return robotsNow },
		RobotsCacheTTL: time.Hour,
	})
	if err := client.allowed(context.Background(), server.URL+"/page"); err != nil {
		t.Fatalf("allowed() returned error: %v", err)
	}

	wantHost := strings.TrimPrefix(server.URL, "http://")
	if gotHost := <-hosts; gotHost != wantHost {
		t.Fatalf("robots Host = %q, want %q", gotHost, wantHost)
	}
}

func TestRobotsErrorDoesNotLeakCredentials(t *testing.T) {
	t.Parallel()

	server, _ := newRobotsServer(t, http.StatusOK, "User-agent: *\nDisallow: /\n", 0)
	withCredentials := strings.Replace(server.URL, "http://", "http://user:secret@", 1)

	client := testClient(t, Options{
		Now:            func() time.Time { return robotsNow },
		RobotsCacheTTL: time.Hour,
	})
	err := client.allowed(context.Background(), withCredentials+"/page")
	if err == nil {
		t.Fatal("allowed() returned nil, want a disallow")
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("error leaks the password: %v", err)
	}
}

func TestRobotsCancelledContextIsNotCached(t *testing.T) {
	t.Parallel()

	server, requests := newRobotsServer(t, http.StatusOK, "User-agent: *\nAllow: /\n", 0)
	client := testClient(t, Options{
		Now:            func() time.Time { return robotsNow },
		RobotsCacheTTL: time.Hour,
	})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := client.allowed(ctx, server.URL+"/page")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}

	before := requests.Load()
	if err := client.allowed(context.Background(), server.URL+"/page"); err != nil {
		t.Fatalf("allowed() after cancellation returned error: %v", err)
	}
	if got := requests.Load(); got != before+1 {
		t.Fatalf("robots requests = %d, want a fresh request after cancellation (before=%d)", got, before)
	}
}
