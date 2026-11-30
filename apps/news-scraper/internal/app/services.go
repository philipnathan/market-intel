package app

import (
	"log/slog"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/config"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/extract"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/feed"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/worker"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/content"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/crawler"
)

// Services holds the services the app runs.
type Services struct {
	Crawler *crawler.Service
}

// RegisterServices builds the crawl service and its adapters. It performs no
// I/O and starts nothing; the HTTP clients connect on first use and the
// workers only run when a crawl starts.
func RegisterServices(cfg config.Config, logger *slog.Logger, repos Repositories) Services {
	feeds := feed.New(feed.Options{
		Timeout:      cfg.Feed.Timeout,
		MaxBodyBytes: cfg.Feed.MaxBodyBytes,
	})

	pages := extract.New(extract.Options{
		Timeout:        cfg.Extract.Timeout,
		MaxBodyBytes:   cfg.Extract.MaxBodyBytes,
		RetryAttempts:  cfg.Extract.RetryAttempts,
		RetryBaseDelay: cfg.Extract.RetryBaseDelay,
	})

	resolver := content.New(pages, cfg.Extract.MinFeedContentChars)

	crawl := crawler.New(crawler.Options{
		Sources:      repos.Sources,
		Articles:     repos.Articles,
		Feeds:        feeds,
		Content:      resolver,
		Limiter:      worker.NewLimiter(cfg.Crawler.DomainRPS, cfg.Crawler.DomainBurst),
		SourcesPool:  worker.New(cfg.Crawler.SourceConcurrency),
		ArticlesPool: worker.New(cfg.Crawler.ArticleConcurrency),
		Reporter:     newReporter(logger),
		ChunkSize:    cfg.Crawler.ChunkSize,
	})

	return Services{Crawler: crawl}
}
