//go:build integration

package scheduler_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/database"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/database/testdb"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/extract"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/feed"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/worker"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/repository/article"
	sourcerepo "github.com/philipnathan/market-intel/apps/news-scraper/internal/repository/source"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/scheduler"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/content"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/crawler"
)

const (
	feedETag         = `"v1"`
	feedLastModified = "Mon, 30 Nov 2026 00:30:00 GMT"
	feedContentChars = 800
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Main(m))
}

// TestSchedulerDrivenCrawlsOverAFakeSource runs the real scheduler, crawl
// flow, feed client, extraction client and repositories against a fake HTTP
// source and a real PostgreSQL. The first run stores two articles; the second
// run is a 304 and resolves, fetches and writes nothing.
func TestSchedulerDrivenCrawlsOverAFakeSource(t *testing.T) {
	ctx := context.Background()
	db, sources, articles := openSchedulerDB(t)

	server, requests := newFakeSource(t)
	src := seedSchedulerSource(t, ctx, sources, server.URL)

	reporter := newRecordingReporter()
	feeds := feed.New(feed.Options{
		Timeout:      5 * time.Second,
		MaxBodyBytes: 1 << 20,
	})
	pages := extract.New(extract.Options{
		Timeout:        5 * time.Second,
		MaxBodyBytes:   1 << 20,
		RetryAttempts:  1,
		RetryBaseDelay: time.Millisecond,
	})
	resolver := content.New(pages, feedContentChars)

	crawl := crawler.New(crawler.Options{
		Sources:      sources,
		Articles:     articles,
		Feeds:        feeds,
		Content:      resolver,
		Limiter:      worker.NewLimiter(100000, 100),
		SourcesPool:  worker.New(1),
		ArticlesPool: worker.New(2),
		Reporter:     reporter,
		ChunkSize:    2,
	})

	ticks := make(chan time.Time)
	stop := startScheduler(t, scheduler.New(scheduler.Options{
		Interval:        time.Hour,
		ShutdownTimeout: 5 * time.Second,
		Crawler:         crawl,
		Reporter:        reporter,
		Ticks:           ticks,
	}))

	first := waitForCrawl(t, reporter)
	if first.Sources != 1 || first.Found != 2 || first.Extracted != 2 || first.Inserted != 2 {
		t.Fatalf("first crawl = %+v, want two stored articles", first)
	}
	if first.FailedSources != 0 || first.FailedItems != 0 || first.FailedWrites != 0 {
		t.Fatalf("first crawl failures = %+v, want none", first.Counts)
	}
	if got := articleCount(t, ctx, db); got != 2 {
		t.Fatalf("stored rows = %d, want 2", got)
	}

	longArticle, err := articles.GetByCanonicalURL(ctx, src.ID, server.URL+"/articles/long")
	if err != nil {
		t.Fatalf("read long article: %v", err)
	}
	if longArticle.Language != "en" || longArticle.URL != server.URL+"/articles/long" {
		t.Fatalf("long article = %+v, want the source language and the feed link", longArticle)
	}
	if longArticle.Summary != "Long summary" {
		t.Fatalf("long summary = %q, want plain text without tags", longArticle.Summary)
	}
	if !strings.Contains(longArticle.Content, "Long feed body sentence.") {
		t.Fatalf("long content = %q, want the feed body", longArticle.Content)
	}
	if strings.Contains(longArticle.Content, "<") {
		t.Fatalf("long content contains markup: %q", longArticle.Content)
	}
	wantPublished := time.Date(2026, 11, 30, 0, 30, 0, 0, time.UTC)
	if longArticle.PublishedAt == nil || !longArticle.PublishedAt.Equal(wantPublished) {
		t.Fatalf("long published_at = %v, want %v", longArticle.PublishedAt, wantPublished)
	}

	shortArticle, err := articles.GetByCanonicalURL(ctx, src.ID, server.URL+"/articles/short")
	if err != nil {
		t.Fatalf("read short article: %v", err)
	}
	if shortArticle.Summary != "Short teaser" {
		t.Fatalf("short summary = %q, want plain text without tags", shortArticle.Summary)
	}
	if !strings.Contains(shortArticle.Content, "PAGE_MARKER") {
		t.Fatalf("short content = %q, want the extracted page body", shortArticle.Content)
	}

	feedsSeen, robotsSeen, shortPages, longPages := requests.counts()
	if feedsSeen != 1 || robotsSeen != 1 || shortPages != 1 || longPages != 0 {
		t.Fatalf("requests after the first crawl = feeds %d, robots %d, short pages %d, long pages %d; want 1/1/1/0",
			feedsSeen, robotsSeen, shortPages, longPages)
	}

	ticks <- time.Now()

	second := waitForCrawl(t, reporter)
	if second.Sources != 1 || second.UnchangedSources != 1 {
		t.Fatalf("second crawl = %+v, want one unchanged source", second)
	}
	if second.Found != 0 || second.Extracted != 0 || second.Inserted != 0 {
		t.Fatalf("second crawl = %+v, want no new work", second)
	}
	if second.FailedSources != 0 || second.FailedItems != 0 || second.FailedWrites != 0 {
		t.Fatalf("second crawl failures = %+v, want none", second.Counts)
	}
	if got := articleCount(t, ctx, db); got != 2 {
		t.Fatalf("stored rows after the second crawl = %d, want 2", got)
	}

	feedsSeen, robotsSeen, shortPages, longPages = requests.counts()
	if feedsSeen != 2 || robotsSeen != 1 || shortPages != 1 || longPages != 0 {
		t.Fatalf("requests after the second crawl = feeds %d, robots %d, short pages %d, long pages %d; want 2/1/1/0",
			feedsSeen, robotsSeen, shortPages, longPages)
	}

	conditionals := requests.feedConditionals()
	if len(conditionals) != 2 || conditionals[0] != "" || conditionals[1] != feedETag {
		t.Fatalf("feed If-None-Match values = %q, want empty then %s", conditionals, feedETag)
	}

	reloaded, err := sources.GetByFeedURL(ctx, src.FeedURL)
	if err != nil {
		t.Fatalf("reload source: %v", err)
	}
	if reloaded.ETag != feedETag || reloaded.LastFetchedAt == nil {
		t.Fatalf("fetch state = %q/%v, want the stored validator and check time", reloaded.ETag, reloaded.LastFetchedAt)
	}

	if got := reporter.counts(); got != (schedulerCounts{started: 2, finished: 2}) {
		t.Fatalf("scheduler events = %+v, want two clean runs", got)
	}
	if got := reporter.crawlerCounts(); got != (crawlerEvents{summaries: 2}) {
		t.Fatalf("crawler events = %+v, want two source summaries and no failures", got)
	}

	stop()
}

// recordingReporter records both the crawl events and the scheduler events. The
// crawl flow reports item failures from concurrent goroutines, so every write
// goes through the mutex.
type recordingReporter struct {
	mu sync.Mutex

	sourceSummaries    []crawler.SourceSummary
	sourceFailures     []error
	fetchStateFailures []error
	itemFailures       []error
	chunkFailures      []error

	started  int
	skipped  []time.Duration
	finished []crawler.CrawlSummary
	failed   []error
	timeouts []time.Duration

	finishedCh chan crawler.CrawlSummary
	failedCh   chan error
}

var (
	_ crawler.Reporter   = (*recordingReporter)(nil)
	_ scheduler.Reporter = (*recordingReporter)(nil)
)

func newRecordingReporter() *recordingReporter {
	return &recordingReporter{
		finishedCh: make(chan crawler.CrawlSummary, 4),
		failedCh:   make(chan error, 4),
	}
}

func (r *recordingReporter) SourceFinished(summary crawler.SourceSummary) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.sourceSummaries = append(r.sourceSummaries, summary)
}

func (r *recordingReporter) SourceFailed(_ domain.Source, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.sourceFailures = append(r.sourceFailures, err)
}

func (r *recordingReporter) FetchStateFailed(_ domain.Source, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.fetchStateFailures = append(r.fetchStateFailures, err)
}

func (r *recordingReporter) ItemFailed(_ domain.Source, _ domain.FeedItem, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.itemFailures = append(r.itemFailures, err)
}

func (r *recordingReporter) ChunkFailed(_ domain.Source, _ int, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.chunkFailures = append(r.chunkFailures, err)
}

func (r *recordingReporter) CrawlStarted() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.started++
}

func (r *recordingReporter) CrawlSkipped(runningFor time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.skipped = append(r.skipped, runningFor)
}

func (r *recordingReporter) CrawlFinished(summary crawler.CrawlSummary) {
	r.mu.Lock()
	r.finished = append(r.finished, summary)
	r.mu.Unlock()

	r.finishedCh <- summary
}

func (r *recordingReporter) CrawlFailed(err error) {
	r.mu.Lock()
	r.failed = append(r.failed, err)
	r.mu.Unlock()

	r.failedCh <- err
}

func (r *recordingReporter) ShutdownTimedOut(runningFor time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.timeouts = append(r.timeouts, runningFor)
}

type schedulerCounts struct {
	started  int
	skipped  int
	finished int
	failed   int
	timeouts int
}

func (r *recordingReporter) counts() schedulerCounts {
	r.mu.Lock()
	defer r.mu.Unlock()

	return schedulerCounts{
		started:  r.started,
		skipped:  len(r.skipped),
		finished: len(r.finished),
		failed:   len(r.failed),
		timeouts: len(r.timeouts),
	}
}

type crawlerEvents struct {
	summaries          int
	sourceFailures     int
	fetchStateFailures int
	itemFailures       int
	chunkFailures      int
}

func (r *recordingReporter) crawlerCounts() crawlerEvents {
	r.mu.Lock()
	defer r.mu.Unlock()

	return crawlerEvents{
		summaries:          len(r.sourceSummaries),
		sourceFailures:     len(r.sourceFailures),
		fetchStateFailures: len(r.fetchStateFailures),
		itemFailures:       len(r.itemFailures),
		chunkFailures:      len(r.chunkFailures),
	}
}

// waitForCrawl waits for the next scheduler decision. A failed crawl is
// reported as a test failure instead of a timeout.
func waitForCrawl(t *testing.T, reporter *recordingReporter) crawler.CrawlSummary {
	t.Helper()

	select {
	case summary := <-reporter.finishedCh:
		return summary
	case err := <-reporter.failedCh:
		t.Fatalf("crawl failed: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for a crawl to finish")
	}

	return crawler.CrawlSummary{}
}

// sourceRequests records every request the fake publisher receives.
type sourceRequests struct {
	mu          sync.Mutex
	feeds       int
	conditional []string
	robots      int
	shortPages  int
	longPages   int
}

func (r *sourceRequests) recordFeed(ifNoneMatch string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.feeds++
	r.conditional = append(r.conditional, ifNoneMatch)
}

func (r *sourceRequests) recordRobots() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.robots++
}

func (r *sourceRequests) recordShortPage() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.shortPages++
}

func (r *sourceRequests) recordLongPage() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.longPages++
}

func (r *sourceRequests) counts() (feeds, robots, shortPages, longPages int) {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.feeds, r.robots, r.shortPages, r.longPages
}

func (r *sourceRequests) feedConditionals() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]string(nil), r.conditional...)
}

// newFakeSource serves the feed, robots.txt and one article page. The feed
// answers 304 when the client replays the stored validator. The long item's
// page is served only to record a violation if the crawler requests it.
func newFakeSource(t *testing.T) (*httptest.Server, *sourceRequests) {
	t.Helper()

	requests := &sourceRequests{}
	var baseURL string

	mux := http.NewServeMux()
	mux.HandleFunc("/feed.xml", func(w http.ResponseWriter, r *http.Request) {
		requests.recordFeed(r.Header.Get("If-None-Match"))

		w.Header().Set("ETag", feedETag)
		if r.Header.Get("If-None-Match") == feedETag {
			w.WriteHeader(http.StatusNotModified)
			return
		}

		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		w.Header().Set("Last-Modified", feedLastModified)
		_, _ = fmt.Fprint(w, feedDocument(baseURL))
	})
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) {
		requests.recordRobots()

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprint(w, "User-agent: *\nAllow: /\n")
	})
	mux.HandleFunc("/articles/short", func(w http.ResponseWriter, _ *http.Request) {
		requests.recordShortPage()

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, shortPageHTML)
	})
	mux.HandleFunc("/articles/long", func(w http.ResponseWriter, r *http.Request) {
		requests.recordLongPage()

		http.NotFound(w, r)
	})

	server := httptest.NewServer(mux)
	baseURL = server.URL
	t.Cleanup(server.Close)

	return server, requests
}

func feedDocument(baseURL string) string {
	longBody := strings.Repeat("Long feed body sentence. ", 60)

	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/">
  <channel>
    <title>Fake Source</title>
    <link>%s</link>
    <description>Synthetic source for the scheduler test.</description>
    <item>
      <title>Long item</title>
      <link>%s/articles/long</link>
      <guid isPermaLink="false">long-1</guid>
      <description><![CDATA[<p>Long summary</p>]]></description>
      <content:encoded><![CDATA[<p>%s</p>]]></content:encoded>
      <pubDate>Mon, 30 Nov 2026 07:30:00 +0700</pubDate>
    </item>
    <item>
      <title>Short item</title>
      <link>%s/articles/short</link>
      <guid isPermaLink="false">short-1</guid>
      <description><![CDATA[<p>Short teaser</p>]]></description>
      <content:encoded><![CDATA[<p>short feed text</p>]]></content:encoded>
      <pubDate>Mon, 30 Nov 2026 06:00:00 +0700</pubDate>
    </item>
  </channel>
</rss>`, baseURL, baseURL, longBody, baseURL)
}

const shortPageHTML = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Short article</title></head>
<body>
<article>
<h1>Short article</h1>
<p>PAGE_MARKER: the page body is longer than the short feed teaser.</p>
<p>It exists so the resolver has to download this page and prefer its text.</p>
</article>
</body>
</html>`

func openSchedulerDB(t *testing.T) (*database.DB, *sourcerepo.Repository, *article.Repository) {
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

func seedSchedulerSource(t *testing.T, ctx context.Context, sources *sourcerepo.Repository, baseURL string) domain.Source {
	t.Helper()

	src, err := sources.Upsert(ctx, domain.Source{
		Slug:     "fake-source",
		Name:     "Fake Source",
		FeedURL:  baseURL + "/feed.xml",
		SiteURL:  baseURL,
		Language: "en",
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("seed source: %v", err)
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
