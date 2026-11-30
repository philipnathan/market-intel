// Package app owns the lifecycle of the crawler: it receives the validated
// configuration, the logger and the crawl operation, and runs one crawl. The
// periodic scheduler replaces the one-shot call in a later milestone.
package app

import (
	"context"
	"log/slog"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/config"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/crawler"
)

// Crawler is the crawl operation the app runs. It is declared here so the app
// test can use a fake without a database. *crawler.Service implements it.
type Crawler interface {
	CrawlAll(ctx context.Context) (crawler.CrawlSummary, error)
}

// App ties the configuration, the logger and the crawler together.
type App struct {
	cfg     config.Config
	logger  *slog.Logger
	crawler Crawler
}

// New returns an App. It only stores its dependencies; nothing runs until Run
// is called.
func New(cfg config.Config, logger *slog.Logger, crawl Crawler) *App {
	return &App{cfg: cfg, logger: logger, crawler: crawl}
}

// Run logs the start, performs one crawl, logs the aggregate summary and
// returns. A cancelled context is a clean stop, so it returns nil; a later
// milestone replaces this one-shot call with the periodic scheduler.
func (a *App) Run(ctx context.Context) error {
	a.logger.Info("news scraper starting", "env", a.cfg.App.Env)

	summary, err := a.crawler.CrawlAll(ctx)
	if err != nil {
		if eris.Is(err, context.Canceled) {
			a.logger.Info("news scraper stopping")

			return nil
		}

		return eris.Wrap(err, "crawl all sources")
	}

	a.logCrawlSummary(summary)
	a.logger.Info("news scraper stopping")

	return nil
}

// logCrawlSummary writes the aggregate result once, after the crawl, with the
// same fields the per-source lines use.
func (a *App) logCrawlSummary(summary crawler.CrawlSummary) {
	a.logger.Info("crawl finished",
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
