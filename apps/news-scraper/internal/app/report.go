package app

import (
	"log/slog"
	"time"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/log"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/scheduler"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/crawler"
)

// reporter writes crawl and scheduler events through the application logger.
// It is the top layer for these errors, so each one is written once, with its
// stack.
type reporter struct {
	logger *slog.Logger
}

var (
	_ crawler.Reporter   = reporter{}
	_ scheduler.Reporter = reporter{}
)

// newReporter returns a crawler.Reporter backed by logger.
func newReporter(logger *slog.Logger) reporter {
	return reporter{logger: logger}
}

// SourceFinished logs the per-source counts once, after the source job.
func (r reporter) SourceFinished(summary crawler.SourceSummary) {
	r.logger.Info("source crawl finished",
		"source", summary.Slug,
		"name", summary.Name,
		"unchanged", summary.Unchanged,
		"found", summary.Found,
		"invalid", summary.SkippedInvalid,
		"duplicate", summary.SkippedDuplicate,
		"existing", summary.SkippedExisting,
		"extracted", summary.Extracted,
		"failed_items", summary.FailedItems,
		"failed_writes", summary.FailedWrites,
		"inserted", summary.Inserted,
		"conflicted", summary.Conflicted,
		"duration", summary.Duration,
	)
}

// SourceFailed logs a source that stopped before its items were written.
func (r reporter) SourceFailed(source domain.Source, err error) {
	log.ErrAt(r.logger, slog.LevelError, "source crawl failed", err,
		slog.String("source", source.Slug),
	)
}

// FetchStateFailed logs a lost conditional-GET optimization. The articles were
// already handled, so this is a warning.
func (r reporter) FetchStateFailed(source domain.Source, err error) {
	log.ErrAt(r.logger, slog.LevelWarn, "save feed fetch state", err,
		slog.String("source", source.Slug),
	)
}

// ItemFailed logs one skipped article without stopping its source.
func (r reporter) ItemFailed(source domain.Source, item domain.FeedItem, err error) {
	log.ErrAt(r.logger, slog.LevelWarn, "skip article", err,
		slog.String("source", source.Slug),
		slog.String("url", item.CanonicalURL),
	)
}

// ChunkFailed logs one chunk the database rejected. The next chunk still runs.
func (r reporter) ChunkFailed(source domain.Source, rows int, err error) {
	log.ErrAt(r.logger, slog.LevelError, "write article chunk", err,
		slog.String("source", source.Slug),
		slog.Int("rows", rows),
	)
}

// CrawlStarted logs the start of one scheduled crawl.
func (r reporter) CrawlStarted() {
	r.logger.Info("scheduled crawl started")
}

// CrawlSkipped logs a trigger dropped because the previous crawl is still
// running. The crawl is not queued.
func (r reporter) CrawlSkipped(runningFor time.Duration) {
	r.logger.Info("scheduled crawl skipped", "running_for", runningFor)
}

// CrawlFinished logs the aggregate result of one completed crawl.
func (r reporter) CrawlFinished(summary crawler.CrawlSummary) {
	r.logger.Info("crawl finished",
		"sources", summary.Sources,
		"unchanged_sources", summary.UnchangedSources,
		"failed_sources", summary.FailedSources,
		"found", summary.Found,
		"invalid", summary.SkippedInvalid,
		"duplicate", summary.SkippedDuplicate,
		"existing", summary.SkippedExisting,
		"extracted", summary.Extracted,
		"failed_items", summary.FailedItems,
		"failed_writes", summary.FailedWrites,
		"inserted", summary.Inserted,
		"conflicted", summary.Conflicted,
		"duration", summary.Duration,
	)
}

// CrawlFailed logs a crawl that could not run. The scheduler keeps running, so
// the error is logged once and is not returned to the caller.
func (r reporter) CrawlFailed(err error) {
	log.Err(r.logger, "scheduled crawl failed", err)
}

// ShutdownTimedOut logs a crawl that outlived the shutdown timeout. The
// process stops without it; this is a warning, not a runtime error.
func (r reporter) ShutdownTimedOut(runningFor time.Duration) {
	r.logger.Warn("shutdown timed out", "running_for", runningFor)
}
