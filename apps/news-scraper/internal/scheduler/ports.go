package scheduler

import (
	"context"
	"time"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/crawler"
)

// Crawler is the crawl operation the scheduler triggers. It is declared here
// so the scheduler tests can use a fake without a database or the real crawl
// flow. *crawler.Service implements it.
type Crawler interface {
	CrawlAll(ctx context.Context) (crawler.CrawlSummary, error)
}

// Reporter receives one event per scheduler decision. The scheduler calls it
// from its own loop, one event at a time, so an implementation does not need
// to be safe for concurrent use. The application implements it over the
// project logger, which keeps logging at the top layer and every error logged
// once.
type Reporter interface {
	// CrawlStarted is called just before a crawl starts.
	CrawlStarted()
	// CrawlSkipped is called when a trigger arrives while a crawl is running.
	// runningFor is how long that crawl has been running.
	CrawlSkipped(runningFor time.Duration)
	// CrawlFinished is called with the summary of a crawl that completed.
	CrawlFinished(summary crawler.CrawlSummary)
	// CrawlFailed is called when a crawl returned an error. A cancelled crawl
	// is a clean stop and is never reported as a failure.
	CrawlFailed(err error)
	// ShutdownTimedOut is called when a cancelled crawl did not end within the
	// shutdown timeout and was left to the process exit.
	ShutdownTimedOut(runningFor time.Duration)
}
