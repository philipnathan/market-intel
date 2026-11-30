// Package scheduler triggers the crawl at a fixed interval.
//
// One crawl runs at a time. A trigger that arrives while a crawl is running is
// reported and dropped instead of queued, so a slow crawl can never overlap
// the next one or build a backlog. The scheduler keeps no state between runs
// and persists nothing: a restart simply crawls again, and the crawl is
// idempotent because it deduplicates by canonical URL.
package scheduler

import (
	"context"
	"time"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/crawler"
)

const (
	defaultInterval        = 15 * time.Minute
	defaultShutdownTimeout = 30 * time.Second
)

// Options holds the dependencies and timing of a Scheduler.
type Options struct {
	// Interval is the time between scheduled triggers. The first crawl starts
	// as soon as Run is called; Interval applies to the runs after it.
	Interval time.Duration
	// ShutdownTimeout bounds how long Run waits for a cancelled crawl to end.
	ShutdownTimeout time.Duration
	// Crawler is the crawl operation. The application passes the real service;
	// tests pass a fake.
	Crawler Crawler
	// Reporter receives one event per scheduler decision. The application
	// implements it over the project logger.
	Reporter Reporter
	// Ticks replaces the interval ticker. Production leaves it nil and Run
	// creates the ticker; tests inject a channel so they can trigger runs
	// without waiting. Cancel the context to stop Run; closing the channel
	// disables further triggers.
	Ticks <-chan time.Time
}

// Scheduler runs one crawl at a time at a fixed interval. Run must be called
// once; it owns the timing and the only crawl goroutine.
type Scheduler struct {
	interval        time.Duration
	shutdownTimeout time.Duration
	crawler         Crawler
	reporter        Reporter
	ticks           <-chan time.Time
}

// New returns a Scheduler. It stores its dependencies, performs no I/O and
// starts nothing. A non-positive interval or shutdown timeout falls back to
// the defaults, so a zero-value test scheduler cannot spin or hang.
func New(opts Options) *Scheduler {
	interval := opts.Interval
	if interval <= 0 {
		interval = defaultInterval
	}

	shutdownTimeout := opts.ShutdownTimeout
	if shutdownTimeout <= 0 {
		shutdownTimeout = defaultShutdownTimeout
	}

	return &Scheduler{
		interval:        interval,
		shutdownTimeout: shutdownTimeout,
		crawler:         opts.Crawler,
		reporter:        opts.Reporter,
		ticks:           opts.Ticks,
	}
}

// crawlResult is the outcome of one crawl, sent from its goroutine to the
// loop. The channel that carries it is buffered, so a crawl abandoned after
// the shutdown timeout can finish without blocking forever.
type crawlResult struct {
	summary crawler.CrawlSummary
	err     error
}

// Run triggers crawls until ctx is done: one immediately, then one per
// interval. At most one crawl runs at a time; a trigger received during a run
// is reported and dropped. Run returns nil after the running crawl ends or the
// shutdown timeout elapses; a crawl that is still running at the timeout is
// left to the process exit.
func (s *Scheduler) Run(ctx context.Context) error {
	if ctx.Err() != nil {
		return nil
	}

	ticks := s.ticks
	if ticks == nil {
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		ticks = ticker.C
	}

	var (
		done      chan crawlResult
		startedAt time.Time
	)

	start := func() {
		// The goroutine captures resultCh, not the done variable: done is
		// replaced by the next run, while resultCh belongs to this one.
		resultCh := make(chan crawlResult, 1)
		done = resultCh
		startedAt = time.Now()
		s.reporter.CrawlStarted()

		go func() {
			summary, err := s.crawler.CrawlAll(ctx)
			resultCh <- crawlResult{summary: summary, err: err}
		}()
	}

	start()

	for {
		if done == nil {
			select {
			case <-ctx.Done():
				return nil
			case _, ok := <-ticks:
				if !ok {
					ticks = nil
					continue
				}
				if ctx.Err() != nil {
					return nil
				}
				start()
			}
			continue
		}

		select {
		case <-ctx.Done():
			return s.waitForCrawl(ctx, done, startedAt)
		case result := <-done:
			done = nil
			s.reportResult(ctx, result)
		case _, ok := <-ticks:
			if !ok {
				ticks = nil
				continue
			}
			s.reporter.CrawlSkipped(time.Since(startedAt))
		}
	}
}

// waitForCrawl waits for the running crawl after the caller's context ended.
// The crawler receives the same context, so a healthy crawl stops on its own;
// the timer only bounds how long shutdown waits for a crawl that does not.
func (s *Scheduler) waitForCrawl(ctx context.Context, done <-chan crawlResult, startedAt time.Time) error {
	timer := time.NewTimer(s.shutdownTimeout)
	defer timer.Stop()

	select {
	case result := <-done:
		s.reportResult(ctx, result)
		return nil
	case <-timer.C:
		s.reporter.ShutdownTimedOut(time.Since(startedAt))
		return nil
	}
}

// reportResult writes the outcome of one crawl. A cancellation, or any error
// observed while the caller is shutting down, is a clean stop and is not
// reported as a failure; the crawler already reports source-level failures.
func (s *Scheduler) reportResult(ctx context.Context, result crawlResult) {
	if result.err != nil {
		if ctx.Err() != nil || eris.Is(result.err, context.Canceled) {
			return
		}
		s.reporter.CrawlFailed(result.err)
		return
	}

	s.reporter.CrawlFinished(result.summary)
}
