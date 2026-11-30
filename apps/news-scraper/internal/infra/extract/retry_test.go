package extract

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

var retryNow = time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)

func retryTestClient(attempts int, base time.Duration, sleep func(context.Context, time.Duration) error) *Client {
	return New(Options{
		Timeout:        testTimeout,
		MaxBodyBytes:   1 << 20,
		RetryAttempts:  attempts,
		RetryBaseDelay: base,
		Sleep:          sleep,
		Jitter:         func(wait time.Duration) time.Duration { return wait },
		Now:            func() time.Time { return retryNow },
	})
}

type recordingSleeper struct {
	waits []time.Duration
	err   error
}

func (s *recordingSleeper) sleep(_ context.Context, wait time.Duration) error {
	s.waits = append(s.waits, wait)

	return s.err
}

func TestClassify(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		err       error
		wantRetry bool
		wantWait  time.Duration
	}{
		{name: "server error", err: &statusError{code: http.StatusInternalServerError}, wantRetry: true},
		{name: "request timeout", err: &statusError{code: http.StatusRequestTimeout}, wantRetry: true},
		{name: "too early", err: &statusError{code: http.StatusTooEarly}, wantRetry: true},
		{name: "rate limited", err: &statusError{code: http.StatusTooManyRequests}, wantRetry: true},
		{name: "bad gateway", err: &statusError{code: http.StatusBadGateway}, wantRetry: true},
		{name: "service unavailable", err: &statusError{code: http.StatusServiceUnavailable}, wantRetry: true},
		{name: "gateway timeout", err: &statusError{code: http.StatusGatewayTimeout}, wantRetry: true},
		{name: "bad request", err: &statusError{code: http.StatusBadRequest}},
		{name: "unauthorized", err: &statusError{code: http.StatusUnauthorized}},
		{name: "forbidden", err: &statusError{code: http.StatusForbidden}},
		{name: "not found", err: &statusError{code: http.StatusNotFound}},
		{name: "conflict", err: &statusError{code: http.StatusConflict}},
		{name: "gone", err: &statusError{code: http.StatusGone}},
		{name: "unprocessable", err: &statusError{code: http.StatusUnprocessableEntity}},
		{name: "robots disallowed", err: eris.Wrap(domain.ErrRobotsDisallowed, "fetch")},
		{name: "unsupported content", err: domain.ErrUnsupportedContent},
		{name: "response too large", err: domain.ErrResponseTooLarge},
		{name: "invalid url", err: domain.ErrInvalidURL},
		{name: "no content", err: domain.ErrNoContent},
		{name: "cancelled", err: eris.Wrap(context.Canceled, "fetch")},
		{name: "deadline", err: context.DeadlineExceeded, wantRetry: true},
		{name: "too many redirects", err: eris.Wrap(errTooManyRedirects, "fetch")},
		{name: "transient transport", err: eris.Wrap(&transientError{err: eris.New("reset")}, "fetch"), wantRetry: true},
		{name: "unknown", err: eris.New("boom")},
		{
			name:      "retry after seconds",
			err:       &statusError{code: http.StatusTooManyRequests, retryAfter: "3"},
			wantRetry: true,
			wantWait:  3 * time.Second,
		},
		{
			name:      "retry after http date",
			err:       &statusError{code: http.StatusTooManyRequests, retryAfter: retryNow.Add(10 * time.Second).Format(http.TimeFormat)},
			wantRetry: true,
			wantWait:  10 * time.Second,
		},
		{
			name:      "retry after in the past",
			err:       &statusError{code: http.StatusTooManyRequests, retryAfter: retryNow.Add(-time.Second).Format(http.TimeFormat)},
			wantRetry: true,
		},
		{
			name:      "retry after invalid",
			err:       &statusError{code: http.StatusTooManyRequests, retryAfter: "soon"},
			wantRetry: true,
		},
		{
			name:      "retry after capped",
			err:       &statusError{code: http.StatusTooManyRequests, retryAfter: "60"},
			wantRetry: true,
			wantWait:  30 * time.Second,
		},
		{
			name:      "service unavailable honours retry after",
			err:       &statusError{code: http.StatusServiceUnavailable, retryAfter: "5"},
			wantRetry: true,
			wantWait:  5 * time.Second,
		},
		{
			name:      "server error ignores retry after",
			err:       &statusError{code: http.StatusInternalServerError, retryAfter: "5"},
			wantRetry: true,
		},
	}

	sleeper := &recordingSleeper{}
	client := retryTestClient(3, time.Second, sleeper.sleep)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gotRetry, gotWait := client.classify(tt.err)
			if gotRetry != tt.wantRetry {
				t.Fatalf("retryable = %v, want %v", gotRetry, tt.wantRetry)
			}
			if gotWait != tt.wantWait {
				t.Fatalf("wait = %s, want %s", gotWait, tt.wantWait)
			}
		})
	}
}

func TestRetrySucceedsOnFirstAttempt(t *testing.T) {
	t.Parallel()

	sleeper := &recordingSleeper{}
	client := retryTestClient(3, time.Second, sleeper.sleep)
	calls := 0

	err := client.retry(context.Background(), "https://article.example/a", func(context.Context) error {
		calls++
		return nil
	})
	if err != nil {
		t.Fatalf("retry() returned error: %v", err)
	}
	if calls != 1 {
		t.Fatalf("attempts = %d, want 1", calls)
	}
	if len(sleeper.waits) != 0 {
		t.Fatalf("waits = %v, want none", sleeper.waits)
	}
}

func TestRetryRetriesTransientFailures(t *testing.T) {
	t.Parallel()

	sleeper := &recordingSleeper{}
	client := retryTestClient(3, time.Second, sleeper.sleep)
	calls := 0

	err := client.retry(context.Background(), "https://article.example/a", func(context.Context) error {
		calls++
		if calls < 3 {
			return &statusError{code: http.StatusInternalServerError}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("retry() returned error: %v", err)
	}
	if calls != 3 {
		t.Fatalf("attempts = %d, want 3", calls)
	}
	wantWaits := []time.Duration{time.Second, 2 * time.Second}
	if len(sleeper.waits) != len(wantWaits) {
		t.Fatalf("waits = %v, want %v", sleeper.waits, wantWaits)
	}
	for i, want := range wantWaits {
		if sleeper.waits[i] != want {
			t.Fatalf("wait %d = %s, want %s", i, sleeper.waits[i], want)
		}
	}
}

func TestRetryStopsAtAttemptLimit(t *testing.T) {
	t.Parallel()

	sleeper := &recordingSleeper{}
	client := retryTestClient(3, time.Second, sleeper.sleep)
	calls := 0

	err := client.retry(context.Background(), "https://article.example/a", func(context.Context) error {
		calls++
		return &statusError{code: http.StatusInternalServerError}
	})
	if err == nil {
		t.Fatal("retry() returned nil error")
	}
	if calls != 3 {
		t.Fatalf("attempts = %d, want 3", calls)
	}
	if len(sleeper.waits) != 2 {
		t.Fatalf("waits = %v, want two waits", sleeper.waits)
	}
	if !strings.Contains(err.Error(), "3 attempt(s)") {
		t.Fatalf("error = %q, want the attempt count", err)
	}

	var status *statusError
	if !errors.As(err, &status) || status.code != http.StatusInternalServerError {
		t.Fatalf("error = %q, want the last status in the chain", err)
	}
}

func TestRetryDoesNotRetryPermanentFailure(t *testing.T) {
	t.Parallel()

	sleeper := &recordingSleeper{}
	client := retryTestClient(3, time.Second, sleeper.sleep)
	calls := 0

	err := client.retry(context.Background(), "https://article.example/a", func(context.Context) error {
		calls++
		return &statusError{code: http.StatusNotFound}
	})
	if err == nil {
		t.Fatal("retry() returned nil error")
	}
	if calls != 1 {
		t.Fatalf("attempts = %d, want 1", calls)
	}
	if len(sleeper.waits) != 0 {
		t.Fatalf("waits = %v, want none", sleeper.waits)
	}
	if !strings.Contains(err.Error(), "1 attempt(s)") {
		t.Fatalf("error = %q, want the attempt count", err)
	}
}

func TestRetryHonoursRetryAfter(t *testing.T) {
	t.Parallel()

	sleeper := &recordingSleeper{}
	client := retryTestClient(3, time.Second, sleeper.sleep)
	calls := 0

	err := client.retry(context.Background(), "https://article.example/a", func(context.Context) error {
		calls++
		if calls == 1 {
			return &statusError{code: http.StatusTooManyRequests, retryAfter: "3"}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("retry() returned error: %v", err)
	}
	if len(sleeper.waits) != 1 || sleeper.waits[0] != 3*time.Second {
		t.Fatalf("waits = %v, want [3s]", sleeper.waits)
	}
}

func TestRetryCapsRetryAfter(t *testing.T) {
	t.Parallel()

	sleeper := &recordingSleeper{}
	client := retryTestClient(3, time.Second, sleeper.sleep)
	calls := 0

	err := client.retry(context.Background(), "https://article.example/a", func(context.Context) error {
		calls++
		if calls == 1 {
			return &statusError{code: http.StatusTooManyRequests, retryAfter: "60"}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("retry() returned error: %v", err)
	}
	if len(sleeper.waits) != 1 || sleeper.waits[0] != 30*time.Second {
		t.Fatalf("waits = %v, want [30s]", sleeper.waits)
	}
}

func TestRetryIgnoresInvalidRetryAfter(t *testing.T) {
	t.Parallel()

	sleeper := &recordingSleeper{}
	client := retryTestClient(3, time.Second, sleeper.sleep)
	calls := 0

	err := client.retry(context.Background(), "https://article.example/a", func(context.Context) error {
		calls++
		if calls == 1 {
			return &statusError{code: http.StatusTooManyRequests, retryAfter: "soon"}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("retry() returned error: %v", err)
	}
	if len(sleeper.waits) != 1 || sleeper.waits[0] != time.Second {
		t.Fatalf("waits = %v, want the backoff [1s]", sleeper.waits)
	}
}

func TestRetryStopsWhenSleepIsCancelled(t *testing.T) {
	t.Parallel()

	sleeper := &recordingSleeper{err: context.Canceled}
	client := retryTestClient(3, time.Second, sleeper.sleep)
	calls := 0

	err := client.retry(context.Background(), "https://article.example/a", func(context.Context) error {
		calls++
		return &statusError{code: http.StatusInternalServerError}
	})
	if err == nil {
		t.Fatal("retry() returned nil error")
	}
	if calls != 1 {
		t.Fatalf("attempts = %d, want 1", calls)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %q, want context.Canceled", err)
	}
}

func TestRetrySingleAttemptNeverSleeps(t *testing.T) {
	t.Parallel()

	sleeper := &recordingSleeper{}
	client := retryTestClient(1, time.Second, sleeper.sleep)
	calls := 0

	err := client.retry(context.Background(), "https://article.example/a", func(context.Context) error {
		calls++
		return &statusError{code: http.StatusInternalServerError}
	})
	if err == nil {
		t.Fatal("retry() returned nil error")
	}
	if calls != 1 {
		t.Fatalf("attempts = %d, want 1", calls)
	}
	if len(sleeper.waits) != 0 {
		t.Fatalf("waits = %v, want none", sleeper.waits)
	}
}

func TestRetryStopsBeforeFirstAttemptWithCancelledContext(t *testing.T) {
	t.Parallel()

	sleeper := &recordingSleeper{}
	client := retryTestClient(3, time.Second, sleeper.sleep)
	calls := 0

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := client.retry(ctx, "https://article.example/a", func(context.Context) error {
		calls++
		return nil
	})
	if err == nil {
		t.Fatal("retry() returned nil error")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %q, want context.Canceled", err)
	}
	if calls != 0 {
		t.Fatalf("attempts = %d, want 0", calls)
	}
}

func TestBackoffCapsAtEightSeconds(t *testing.T) {
	t.Parallel()

	sleeper := &recordingSleeper{}
	client := retryTestClient(5, 4*time.Second, sleeper.sleep)

	_ = client.retry(context.Background(), "https://article.example/a", func(context.Context) error {
		return &statusError{code: http.StatusInternalServerError}
	})

	wantWaits := []time.Duration{4 * time.Second, 8 * time.Second, 8 * time.Second, 8 * time.Second}
	if len(sleeper.waits) != len(wantWaits) {
		t.Fatalf("waits = %v, want %v", sleeper.waits, wantWaits)
	}
	for i, want := range wantWaits {
		if sleeper.waits[i] != want {
			t.Fatalf("wait %d = %s, want %s", i, sleeper.waits[i], want)
		}
	}
}

func TestRandomJitterStaysWithinTwentyFivePercent(t *testing.T) {
	t.Parallel()

	for range 100 {
		got := randomJitter(time.Second)
		if got < 750*time.Millisecond || got > 1250*time.Millisecond {
			t.Fatalf("jitter(1s) = %s, want within 750ms..1250ms", got)
		}
	}
}

func TestFetchWithRetrySucceedsAfterServerErrors(t *testing.T) {
	t.Parallel()

	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if requests < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body><p>ok</p></body></html>"))
	}))
	defer server.Close()

	sleeper := &recordingSleeper{}
	client := retryTestClient(3, time.Second, sleeper.sleep)

	got, err := client.fetchWithRetry(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("fetchWithRetry() returned error: %v", err)
	}
	if requests != 3 {
		t.Fatalf("requests = %d, want 3", requests)
	}
	if string(got.body) != "<html><body><p>ok</p></body></html>" {
		t.Fatalf("body = %q, want the third response", got.body)
	}
	wantWaits := []time.Duration{time.Second, 2 * time.Second}
	if len(sleeper.waits) != len(wantWaits) {
		t.Fatalf("waits = %v, want %v", sleeper.waits, wantWaits)
	}
	for i, want := range wantWaits {
		if sleeper.waits[i] != want {
			t.Fatalf("wait %d = %s, want %s", i, sleeper.waits[i], want)
		}
	}
}
