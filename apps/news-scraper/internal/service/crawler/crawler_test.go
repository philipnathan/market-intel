package crawler_test

import (
	"context"
	"errors"
	"testing"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/worker"
)

func TestCrawlAllWithNoEnabledSources(t *testing.T) {
	h := newHarness()

	summary, err := h.service(2).CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v", err)
	}

	if summary.Sources != 0 || summary.Found != 0 || summary.Inserted != 0 {
		t.Fatalf("summary = %+v, want an empty crawl", summary)
	}
	if got := h.sources.listCallCount(); got != 1 {
		t.Fatalf("ListEnabled calls = %d, want 1", got)
	}
	if got := len(h.feeds.recordedCalls()); got != 0 {
		t.Fatalf("feed reads = %d, want 0", got)
	}
	if got := len(h.waiter.recordedCalls()); got != 0 {
		t.Fatalf("limiter waits = %d, want 0", got)
	}
	if got := len(h.reporter.recordedFinished()); got != 0 {
		t.Fatalf("source summaries = %d, want 0", got)
	}
}

func TestCrawlAllReturnsAListFailure(t *testing.T) {
	h := newHarness(source(1, "antara"))
	boom := errors.New("database down")
	h.sources.listErr = boom

	_, err := h.service(2).CrawlAll(context.Background())
	if !eris.Is(err, boom) {
		t.Fatalf("CrawlAll() error = %v, want the list failure", err)
	}

	if got := len(h.feeds.recordedCalls()); got != 0 {
		t.Fatalf("feed reads = %d, want 0", got)
	}
	if got := len(h.reporter.recordedSourceFailures()); got != 0 {
		t.Fatalf("source failures = %d, want 0; the crawl never started", got)
	}
}

func TestCrawlAllReturnsACancelledContext(t *testing.T) {
	h := newHarness(source(1, "antara"))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := h.service(2).CrawlAll(ctx)
	if !eris.Is(err, context.Canceled) {
		t.Fatalf("CrawlAll() error = %v, want context.Canceled", err)
	}

	if got := len(h.feeds.recordedCalls()); got != 0 {
		t.Fatalf("feed reads = %d, want 0", got)
	}
}

func TestCrawlAllAggregatesEverySource(t *testing.T) {
	h := newHarness(source(1, "antara"), source(2, "globalvoices"))

	h.feeds.read = func(_ context.Context, feedURL, _, _ string) (domain.FeedResult, error) {
		return domain.FeedResult{
			Items: []domain.FeedItem{feedItem(feedURL + "/article")},
		}, nil
	}

	summary, err := h.service(2).CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v", err)
	}

	if summary.Sources != 2 || summary.Found != 2 || summary.Extracted != 2 || summary.Inserted != 2 {
		t.Fatalf("summary = %+v, want 2 sources and 2 articles", summary)
	}
	if summary.FailedSources != 0 || summary.UnchangedSources != 0 {
		t.Fatalf("summary failures = %d/%d, want none", summary.FailedSources, summary.UnchangedSources)
	}
	if got := len(h.reporter.recordedFinished()); got != 2 {
		t.Fatalf("source summaries = %d, want 2", got)
	}
}

func TestCrawlAllKeepsGoingWhenOneSourceFails(t *testing.T) {
	bad := source(1, "bad")
	good := source(2, "good")

	h := newHarness(bad, good)
	boom := errors.New("feed down")

	h.feeds.read = func(_ context.Context, feedURL, _, _ string) (domain.FeedResult, error) {
		if feedURL == bad.FeedURL {
			return domain.FeedResult{}, boom
		}

		return domain.FeedResult{
			Items: []domain.FeedItem{feedItem("https://good.example/article")},
		}, nil
	}

	summary, err := h.service(2).CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v; one bad feed must not fail the crawl", err)
	}

	if summary.Sources != 2 || summary.FailedSources != 1 || summary.Found != 1 || summary.Inserted != 1 {
		t.Fatalf("summary = %+v, want one failed source and one stored article", summary)
	}

	failures := h.reporter.recordedSourceFailures()
	if len(failures) != 1 || failures[0].slug != "bad" || !eris.Is(failures[0].err, boom) {
		t.Fatalf("source failures = %+v, want the bad source's error", failures)
	}

	finished := h.reporter.recordedFinished()
	if len(finished) != 1 || finished[0].Slug != "good" {
		t.Fatalf("source summaries = %+v, want only the good source", finished)
	}

	states := h.sources.savedStates()
	if len(states) != 1 || states[0].sourceID != good.ID {
		t.Fatalf("saved states = %+v, want only the good source", states)
	}
}

func TestCrawlAllReturnsCancellationRaisedDuringAFeedRead(t *testing.T) {
	h := newHarness(source(1, "antara"))

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	h.feeds.read = func(_ context.Context, feedURL, _, _ string) (domain.FeedResult, error) {
		cancel()

		return domain.FeedResult{
			Items: []domain.FeedItem{feedItem(feedURL + "/article")},
		}, nil
	}

	summary, err := h.service(2).CrawlAll(ctx)
	if !eris.Is(err, context.Canceled) {
		t.Fatalf("CrawlAll() error = %v, want context.Canceled", err)
	}

	if summary.Inserted != 0 {
		t.Fatalf("Inserted = %d, want 0 after cancellation", summary.Inserted)
	}
	if got := len(h.articles.recordedBatches()); got != 0 {
		t.Fatalf("bulk inserts = %d, want 0 after cancellation", got)
	}
	if got := len(h.sources.savedStates()); got != 0 {
		t.Fatalf("saved states = %d, want 0 after cancellation", got)
	}
}

func TestCrawlAllIsRaceFreeWithConcurrentSources(t *testing.T) {
	h := newHarness(source(1, "antara"), source(2, "globalvoices"), source(3, "theconversation"))

	h.feeds.read = func(_ context.Context, feedURL, _, _ string) (domain.FeedResult, error) {
		return domain.FeedResult{
			Items: []domain.FeedItem{
				feedItem(feedURL + "/one"),
				feedItem(feedURL + "/two"),
				feedItem(feedURL + "/three"),
			},
		}, nil
	}

	service := h.serviceWithPools(2, worker.New(2), worker.New(2))

	summary, err := service.CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v", err)
	}

	if summary.Sources != 3 || summary.Found != 9 || summary.Extracted != 9 || summary.Inserted != 9 {
		t.Fatalf("summary = %+v, want 3 sources and 9 articles", summary)
	}
	if summary.FailedSources != 0 {
		t.Fatalf("FailedSources = %d, want 0", summary.FailedSources)
	}
	if got := len(h.reporter.recordedFinished()); got != 3 {
		t.Fatalf("source summaries = %d, want 3", got)
	}
}
