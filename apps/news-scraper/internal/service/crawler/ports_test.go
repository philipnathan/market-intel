package crawler_test

import (
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/feed"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/worker"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/content"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/crawler"
)

// The implementations promised by the ports are asserted here, in a test, so
// production infrastructure never imports the service package.
var (
	_ crawler.FeedReader      = (*feed.Client)(nil)
	_ crawler.ContentResolver = (*content.Resolver)(nil)
	_ crawler.Runner          = (*worker.Pool)(nil)
	_ crawler.Waiter          = (*worker.Limiter)(nil)
)
