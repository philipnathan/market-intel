package extract

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

const (
	// maxBackoff caps the exponential wait before jitter.
	maxBackoff = 8 * time.Second
	// maxRetryAfter caps a server-provided Retry-After wait.
	maxRetryAfter = 30 * time.Second
)

// permanentExtractErrors are failures that the same URL cannot fix by retrying.
var permanentExtractErrors = []error{
	domain.ErrRobotsDisallowed,
	domain.ErrUnsupportedContent,
	domain.ErrResponseTooLarge,
	domain.ErrInvalidURL,
	domain.ErrNoContent,
	errTooManyRedirects,
	context.Canceled,
}

// retry runs attempt at most RetryAttempts times. It retries only transient
// failures, waits with exponential backoff (plus Retry-After when the server
// provides one), and stops immediately when the caller's context ends. The
// final error names the page and how many attempts were made, while the last
// cause stays in the chain for eris.Is.
func (c *Client) retry(ctx context.Context, pageURL string, attempt func(context.Context) error) error {
	attempts := c.retryAttempts
	if attempts < 1 {
		attempts = 1
	}

	var (
		lastErr error
		made    int
	)

	for n := 1; n <= attempts; n++ {
		if err := ctx.Err(); err != nil {
			return err
		}

		made = n
		lastErr = attempt(ctx)
		if lastErr == nil {
			return nil
		}
		if ctx.Err() != nil {
			return lastErr
		}

		retryable, retryAfter := c.classify(lastErr)
		if !retryable || n == attempts {
			break
		}

		wait := c.backoff(n)
		if retryAfter > 0 {
			wait = retryAfter
		}
		if err := c.sleep(ctx, wait); err != nil {
			return eris.Wrapf(err, "wait before retrying %s", displayURL(pageURL))
		}
	}

	return eris.Wrapf(lastErr, "gave up on %s after %d attempt(s)", displayURL(pageURL), made)
}

// fetchWithRetry wraps fetch in the retry policy. It is the only path that
// downloads a page, so every caller gets the same backoff and cancellation
// behaviour.
func (c *Client) fetchWithRetry(ctx context.Context, pageURL string) (page, error) {
	var result page

	err := c.retry(ctx, pageURL, func(ctx context.Context) error {
		var err error
		result, err = c.fetch(ctx, pageURL)

		return err
	})

	return result, err
}

// classify decides whether a failure is transient and, for a rate-limited
// response, how long the server asked the caller to wait. Status codes are read
// from statusError; no error string is inspected.
func (c *Client) classify(err error) (bool, time.Duration) {
	if err == nil {
		return false, 0
	}

	for _, permanent := range permanentExtractErrors {
		if eris.Is(err, permanent) {
			return false, 0
		}
	}

	// A per-attempt timeout is worth retrying; a caller-side deadline is not,
	// because retry checks the context before classifying an attempt.
	if errors.Is(err, context.DeadlineExceeded) {
		return true, 0
	}

	var status *statusError
	if errors.As(err, &status) {
		switch status.code {
		case http.StatusRequestTimeout,
			http.StatusTooEarly,
			http.StatusTooManyRequests,
			http.StatusInternalServerError,
			http.StatusBadGateway,
			http.StatusServiceUnavailable,
			http.StatusGatewayTimeout:
			var retryAfter time.Duration
			if status.code == http.StatusTooManyRequests || status.code == http.StatusServiceUnavailable {
				retryAfter = parseRetryAfter(status.retryAfter, c.now())
			}

			return true, retryAfter
		default:
			return false, 0
		}
	}

	var transient *transientError
	if errors.As(err, &transient) {
		return true, 0
	}

	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return true, 0
	}

	return false, 0
}

// backoff returns the wait before the next attempt. failedAttempt is 1-based,
// so the first retry waits RetryBaseDelay and the next one doubles it. The
// exponential value is capped at maxBackoff and then jittered.
func (c *Client) backoff(failedAttempt int) time.Duration {
	wait := c.retryBaseDelay
	if wait <= 0 {
		return 0
	}

	for i := 1; i < failedAttempt; i++ {
		if wait >= maxBackoff {
			break
		}
		wait *= 2
	}
	if wait > maxBackoff {
		wait = maxBackoff
	}

	return c.jitter(wait)
}

// parseRetryAfter reads either form RFC 9110 allows: delta seconds or an HTTP
// date. A missing, invalid, past or non-positive value returns zero, so the
// caller falls back to its own backoff. A valid value is capped at 30s.
func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}

	if seconds, err := strconv.Atoi(value); err == nil {
		if seconds <= 0 {
			return 0
		}
		if seconds > int(maxRetryAfter/time.Second) {
			return maxRetryAfter
		}

		return time.Duration(seconds) * time.Second
	}

	when, err := http.ParseTime(value)
	if err != nil {
		return 0
	}

	wait := when.Sub(now)
	if wait <= 0 {
		return 0
	}
	if wait > maxRetryAfter {
		return maxRetryAfter
	}

	return wait
}
