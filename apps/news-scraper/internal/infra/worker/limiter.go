package worker

import (
	"context"
	"math"
	"net/url"
	"strings"
	"sync"

	"github.com/rotisserie/eris"
	"golang.org/x/time/rate"
)

// Limiter paces requests per host.
type Limiter struct {
	rps   rate.Limit
	burst int

	mu    sync.Mutex
	hosts map[string]*rate.Limiter
}

// NewLimiter returns a Limiter that allows rps requests per second per host,
// with bursts of burst requests. A non-positive or non-finite rate falls back
// to one request per second, and a burst below one falls back to one, so a bad
// setting cannot stall the crawl.
func NewLimiter(rps float64, burst int) *Limiter {
	if math.IsNaN(rps) || math.IsInf(rps, 0) || rps <= 0 {
		rps = 1
	}
	if burst < 1 {
		burst = 1
	}

	return &Limiter{
		rps:   rate.Limit(rps),
		burst: burst,
		hosts: make(map[string]*rate.Limiter),
	}
}

// Wait blocks until the host of rawURL may receive another request or the
// caller's context ends. A URL without a host, or one that cannot be parsed, is
// paced under its raw text so one odd item cannot stop the crawl.
func (l *Limiter) Wait(ctx context.Context, rawURL string) error {
	host := hostKey(rawURL)

	l.mu.Lock()
	limiter, ok := l.hosts[host]
	if !ok {
		limiter = rate.NewLimiter(l.rps, l.burst)
		l.hosts[host] = limiter
	}
	l.mu.Unlock()

	if err := limiter.Wait(ctx); err != nil {
		return eris.Wrapf(err, "wait for %s", host)
	}

	return nil
}

// hostKey reduces a URL to the key the limiter shares: the lowercased host and
// its port. The path and any user information are left out.
func hostKey(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" {
		return rawURL
	}

	return strings.ToLower(parsed.Host)
}
