package extract

import (
	"context"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"github.com/rotisserie/eris"
	"golang.org/x/sync/singleflight"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

const (
	// userAgent is a plain browser string, kept in sync with the feed client.
	// The two packages do not import each other, and a request to a publisher
	// should look like an ordinary reader's.
	userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

	acceptHeader = "text/html, application/xhtml+xml;q=0.9, */*;q=0.8"

	// maxRedirects caps a redirect chain, so a misconfigured page cannot keep
	// the request alive indefinitely.
	maxRedirects = 5

	// defaultRobotsCacheTTL is how long a robots.txt result is trusted. Tests
	// shorten it through Options.
	defaultRobotsCacheTTL = time.Hour

	// jitterFraction is the ±25% spread applied to a retry wait.
	jitterFraction = 0.25
)

// errTooManyRedirects marks a redirect chain that exceeded maxRedirects. The
// retry logic treats it as permanent: the same URL will redirect the same way.
var errTooManyRedirects = eris.New("too many redirects")

// Options configures a Client. Timeout and MaxBodyBytes come from the
// application configuration; production code must pass the configured values.
// A nil Client makes New build one with the timeout and redirect limit.
type Options struct {
	// Timeout is the per-attempt request budget: connect, headers and body.
	Timeout time.Duration
	// MaxBodyBytes caps how much of an article page is read.
	MaxBodyBytes int64
	// RetryAttempts is the total number of attempts, including the first one.
	RetryAttempts int
	// RetryBaseDelay is the first backoff; it doubles on each retry.
	RetryBaseDelay time.Duration
	// Client replaces the HTTP client. Only tests set it; production leaves it
	// nil so New applies Timeout and the redirect limit.
	Client *http.Client
	// Sleep waits for a retry delay or returns early when the context is done.
	// Only tests set it, so backoff can be proven without real waits.
	Sleep func(context.Context, time.Duration) error
	// Jitter spreads a retry delay. Only tests set it, to make the sequence
	// deterministic.
	Jitter func(time.Duration) time.Duration
	// RobotsCacheTTL overrides the robots.txt cache lifetime. Only tests set it.
	RobotsCacheTTL time.Duration
	// Now supplies the clock for robots cache expiry. Only tests set it.
	Now func() time.Time
}

// Client fetches article pages. It holds no per-request state and is safe to
// reuse.
type Client struct {
	httpClient     *http.Client
	maxBodyBytes   int64
	retryAttempts  int
	retryBaseDelay time.Duration
	sleep          func(context.Context, time.Duration) error
	jitter         func(time.Duration) time.Duration
	robotsCacheTTL time.Duration
	now            func() time.Time

	robotsMu    sync.Mutex
	robotsCache map[string]robotsEntry
	robotsGroup singleflight.Group
}

// New returns a Client. It performs no I/O and starts no goroutine; the HTTP
// client it builds carries the timeout and the redirect limit. The retry,
// sleep, jitter, robots-cache and clock fields are stored for the flows that
// use them, with test-friendly defaults when the corresponding option is nil.
func New(opts Options) *Client {
	client := opts.Client
	if client == nil {
		client = &http.Client{
			Timeout: opts.Timeout,
			CheckRedirect: func(_ *http.Request, via []*http.Request) error {
				if len(via) >= maxRedirects {
					return eris.Wrapf(errTooManyRedirects, "stopped after %d redirects", maxRedirects)
				}
				return nil
			},
		}
	}

	sleep := opts.Sleep
	if sleep == nil {
		sleep = sleepWithContext
	}
	jitter := opts.Jitter
	if jitter == nil {
		jitter = randomJitter
	}
	robotsCacheTTL := opts.RobotsCacheTTL
	if robotsCacheTTL <= 0 {
		robotsCacheTTL = defaultRobotsCacheTTL
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}

	return &Client{
		httpClient:     client,
		maxBodyBytes:   opts.MaxBodyBytes,
		retryAttempts:  opts.RetryAttempts,
		retryBaseDelay: opts.RetryBaseDelay,
		sleep:          sleep,
		jitter:         jitter,
		robotsCacheTTL: robotsCacheTTL,
		now:            now,
		robotsCache:    make(map[string]robotsEntry),
	}
}

// Extract returns the normalized plain text of one article page. It validates
// the URL, checks robots.txt, downloads the page with the retry policy, and
// runs readability or the optional CSS selector. The page is never fetched when
// robots disallows it, and an empty result is domain.ErrNoContent.
func (c *Client) Extract(ctx context.Context, pageURL, selector string) (string, error) {
	parsed, err := parsePageURL(pageURL)
	if err != nil {
		return "", err
	}

	if err := c.allowedParsed(ctx, parsed); err != nil {
		return "", err
	}

	downloaded, err := c.fetchWithRetry(ctx, pageURL)
	if err != nil {
		return "", err
	}

	text, err := Parse(downloaded.finalURL, downloaded.body, selector)
	if err != nil {
		return "", err
	}
	if text == "" {
		return "", eris.Wrapf(domain.ErrNoContent, "extract %s: no visible text", displayURL(pageURL))
	}

	return text, nil
}

// sleepWithContext waits for the given duration or returns the context error
// when the caller is cancelled. It is the production sleeper; tests inject a
// recording function instead.
func sleepWithContext(ctx context.Context, wait time.Duration) error {
	if wait <= 0 {
		return nil
	}

	timer := time.NewTimer(wait)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// randomJitter spreads a wait by ±25%, so many articles failing together do not
// retry in lockstep.
func randomJitter(wait time.Duration) time.Duration {
	if wait <= 0 {
		return 0
	}

	factor := 1 + (rand.Float64()*2-1)*jitterFraction

	return time.Duration(float64(wait) * factor)
}
