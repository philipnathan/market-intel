//go:build integration

package crawler_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/database"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/database/testdb"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/worker"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/repository/article"
	sourcerepo "github.com/philipnathan/market-intel/apps/news-scraper/internal/repository/source"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/crawler"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Main(m))
}

func TestTwoCrawlsStoreEachArticleOnce(t *testing.T) {
	ctx := context.Background()
	db, sources, articles := openCrawlDB(t)

	const language = "id"
	src := seedCrawlSource(t, ctx, sources, "integration", "https://integration.example/feed.xml", language)

	published := time.Date(2026, 11, 30, 7, 30, 0, 0, time.FixedZone("WIB", 7*60*60))
	items := []domain.FeedItem{
		{
			GUID:         "one",
			URL:          "https://integration.example/one?utm_source=rss",
			CanonicalURL: "https://integration.example/one",
			Title:        "One",
			Author:       "Alice",
			Summary:      "Summary one",
			Content:      "<p>feed body</p>",
			PublishedAt:  &published,
		},
		{
			GUID:         "two",
			URL:          "https://integration.example/two",
			CanonicalURL: "https://integration.example/two",
			Title:        "Two",
			Author:       "Bob",
			Summary:      "Summary two",
			Content:      "<p>feed body two</p>",
		},
	}

	feeds := &fakeFeedReader{read: func(_ context.Context, _, _, _ string) (domain.FeedResult, error) {
		return domain.FeedResult{
			ETag:         `"v1"`,
			LastModified: "Sun, 30 Nov 2026 10:00:00 GMT",
			Items:        items,
		}, nil
	}}
	pages := &fakeContentResolver{}
	reporter := &fakeReporter{}

	service := newIntegrationService(sources, articles, feeds, pages, reporter)

	first, err := service.CrawlAll(ctx)
	if err != nil {
		t.Fatalf("first crawl: %v", err)
	}
	if first.Sources != 1 || first.Found != 2 || first.Extracted != 2 || first.Inserted != 2 {
		t.Fatalf("first crawl = %+v, want two stored articles", first)
	}
	if first.FailedSources != 0 || first.FailedItems != 0 || first.FailedWrites != 0 {
		t.Fatalf("first crawl failures = %+v, want none", first.Counts)
	}
	if got := len(pages.recordedCalls()); got != 2 {
		t.Fatalf("resolutions = %d, want 2", got)
	}
	if got := articleCount(t, ctx, db); got != 2 {
		t.Fatalf("stored rows = %d, want 2", got)
	}

	stored, err := articles.GetByCanonicalURL(ctx, src.ID, "https://integration.example/one")
	if err != nil {
		t.Fatalf("read stored article: %v", err)
	}
	if stored.Language != language {
		t.Fatalf("language = %q, want %q", stored.Language, language)
	}
	if stored.Title != "One" || stored.Author != "Alice" || stored.GUID != "one" {
		t.Fatalf("stored article = %+v, want the feed's fields", stored)
	}
	if stored.URL != "https://integration.example/one?utm_source=rss" {
		t.Fatalf("url = %q, want the feed's raw link", stored.URL)
	}
	if stored.Content != "content:https://integration.example/one" {
		t.Fatalf("content = %q, want the resolved text", stored.Content)
	}
	if stored.PublishedAt == nil || !stored.PublishedAt.Equal(published.UTC()) {
		t.Fatalf("published_at = %v, want %v", stored.PublishedAt, published.UTC())
	}

	reloaded, err := sources.GetByFeedURL(ctx, src.FeedURL)
	if err != nil {
		t.Fatalf("reload source: %v", err)
	}
	if reloaded.ETag != `"v1"` || reloaded.LastModified != "Sun, 30 Nov 2026 10:00:00 GMT" {
		t.Fatalf("fetch state = %q/%q, want the validators", reloaded.ETag, reloaded.LastModified)
	}
	if reloaded.LastFetchedAt == nil {
		t.Fatal("last_fetched_at is nil, want the first check time")
	}

	second, err := service.CrawlAll(ctx)
	if err != nil {
		t.Fatalf("second crawl: %v", err)
	}
	if second.Inserted != 0 || second.Conflicted != 0 || second.Extracted != 0 {
		t.Fatalf("second crawl = %+v, want no new rows and no extraction", second)
	}
	if second.SkippedExisting != 2 || second.Found != 2 {
		t.Fatalf("second crawl = %+v, want both links filtered as stored", second)
	}
	if got := len(pages.recordedCalls()); got != 2 {
		t.Fatalf("resolutions after the second crawl = %d, want still 2; stored urls must be filtered before the resolver", got)
	}
	if got := articleCount(t, ctx, db); got != 2 {
		t.Fatalf("stored rows after the second crawl = %d, want 2", got)
	}

	calls := feeds.recordedCalls()
	if len(calls) != 2 {
		t.Fatalf("feed reads = %d, want 2", len(calls))
	}
	if calls[1].etag != `"v1"` || calls[1].lastModified != "Sun, 30 Nov 2026 10:00:00 GMT" {
		t.Fatalf("second feed read validators = %q/%q, want the stored ones", calls[1].etag, calls[1].lastModified)
	}

	if got := len(reporter.recordedFinished()); got != 2 {
		t.Fatalf("source summaries = %d, want one per crawl", got)
	}
	if got := len(reporter.recordedSourceFailures()); got != 0 {
		t.Fatalf("source failures = %d, want 0", got)
	}
}

func TestAFailedSourceDoesNotChangeTheOther(t *testing.T) {
	ctx := context.Background()
	db, sources, articles := openCrawlDB(t)

	good := seedCrawlSource(t, ctx, sources, "good", "https://good.example/feed.xml", "en")
	bad := seedCrawlSource(t, ctx, sources, "bad", "https://bad.example/feed.xml", "en")

	boom := errors.New("feed down")
	items := []domain.FeedItem{{
		GUID:         "a",
		URL:          "https://good.example/a",
		CanonicalURL: "https://good.example/a",
		Title:        "A",
		Content:      "<p>feed body</p>",
	}}

	feeds := &fakeFeedReader{read: func(_ context.Context, feedURL, _, _ string) (domain.FeedResult, error) {
		if feedURL == bad.FeedURL {
			return domain.FeedResult{}, boom
		}

		return domain.FeedResult{Items: items}, nil
	}}
	pages := &fakeContentResolver{}
	reporter := &fakeReporter{}

	service := newIntegrationService(sources, articles, feeds, pages, reporter)

	first, err := service.CrawlAll(ctx)
	if err != nil {
		t.Fatalf("first crawl: %v", err)
	}
	if first.Sources != 2 || first.FailedSources != 1 || first.Inserted != 1 || first.Found != 1 {
		t.Fatalf("first crawl = %+v, want one failed source and one stored article", first)
	}
	if got := articleCount(t, ctx, db); got != 1 {
		t.Fatalf("stored rows = %d, want 1", got)
	}

	failures := reporter.recordedSourceFailures()
	if len(failures) != 1 || failures[0].slug != "bad" || !errors.Is(failures[0].err, boom) {
		t.Fatalf("source failures = %+v, want the bad source", failures)
	}
	finished := reporter.recordedFinished()
	if len(finished) != 1 || finished[0].Slug != good.Slug {
		t.Fatalf("source summaries = %+v, want only the good source", finished)
	}

	second, err := service.CrawlAll(ctx)
	if err != nil {
		t.Fatalf("second crawl: %v", err)
	}
	if second.Inserted != 0 || second.SkippedExisting != 1 || second.FailedSources != 1 {
		t.Fatalf("second crawl = %+v, want the good source filtered and the bad one failed", second)
	}
	if got := len(pages.recordedCalls()); got != 1 {
		t.Fatalf("resolutions = %d, want the first crawl only", got)
	}
	if got := articleCount(t, ctx, db); got != 1 {
		t.Fatalf("stored rows after the second crawl = %d, want 1", got)
	}
	if got := len(reporter.recordedFinished()); got != 2 {
		t.Fatalf("source summaries = %d, want one per successful crawl", got)
	}
}

// newIntegrationService wires the real repositories and worker pool with the
// synthetic feed and page fakes. The limiter is effectively unlimited so the
// test never waits.
func newIntegrationService(
	sources crawler.SourceRepository,
	articles crawler.ArticleRepository,
	feeds crawler.FeedReader,
	pages crawler.ContentResolver,
	reporter crawler.Reporter,
) *crawler.Service {
	return crawler.New(crawler.Options{
		Sources:      sources,
		Articles:     articles,
		Feeds:        feeds,
		Content:      pages,
		Limiter:      worker.NewLimiter(100000, 100),
		SourcesPool:  worker.New(2),
		ArticlesPool: worker.New(2),
		Reporter:     reporter,
		ChunkSize:    1,
	})
}

// openCrawlDB connects to the disposable database and starts from a clean
// schema.
func openCrawlDB(t *testing.T) (*database.DB, *sourcerepo.Repository, *article.Repository) {
	t.Helper()

	db, err := database.Open(context.Background(), database.Options{
		DSN:          testdb.DSN(),
		MaxOpenConns: 4,
		MaxIdleConns: 2,
	}, nil)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})

	if _, err := db.SQL.ExecContext(context.Background(), "TRUNCATE articles, sources RESTART IDENTITY CASCADE"); err != nil {
		t.Fatalf("clean database: %v", err)
	}

	return db, sourcerepo.New(db.GORM), article.New(db.GORM, db.SQL)
}

// seedCrawlSource stores one enabled source and returns it with its id.
func seedCrawlSource(
	t *testing.T,
	ctx context.Context,
	sources *sourcerepo.Repository,
	slug, feedURL, language string,
) domain.Source {
	t.Helper()

	src, err := sources.Upsert(ctx, domain.Source{
		Slug:     slug,
		Name:     "Name " + slug,
		FeedURL:  feedURL,
		SiteURL:  "https://" + slug + ".example",
		Language: language,
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("seed source %s: %v", slug, err)
	}

	return src
}

func articleCount(t *testing.T, ctx context.Context, db *database.DB) int {
	t.Helper()

	var count int

	if err := db.SQL.QueryRowContext(ctx, "SELECT count(*) FROM articles").Scan(&count); err != nil {
		t.Fatalf("count articles: %v", err)
	}

	return count
}
