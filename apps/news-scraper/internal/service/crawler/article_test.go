package crawler_test

import (
	"context"
	"testing"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

func TestSummaryIsStoredAsPlainText(t *testing.T) {
	h := newHarness(source(1, "antara"))

	h.feeds.read = func(_ context.Context, _, _, _ string) (domain.FeedResult, error) {
		item := feedItem("https://example.com/a")
		item.Summary = `<img src="https://example.com/photo.jpg" align="left" border="0" />Teks &amp; gambar`

		return domain.FeedResult{Items: []domain.FeedItem{item}}, nil
	}

	summary, err := h.service(2).CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v", err)
	}
	if summary.Inserted != 1 {
		t.Fatalf("Inserted = %d, want 1", summary.Inserted)
	}

	batches := h.articles.recordedBatches()
	if len(batches) != 1 || len(batches[0]) != 1 {
		t.Fatalf("batches = %+v, want one article", batches)
	}

	if got, want := batches[0][0].Summary, "Teks & gambar"; got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
}

func TestItemFailureKeepsTheSentinelInTheChain(t *testing.T) {
	h := newHarness(source(1, "antara"))

	h.feeds.read = func(_ context.Context, _, _, _ string) (domain.FeedResult, error) {
		return domain.FeedResult{Items: []domain.FeedItem{
			feedItem("https://example.com/a"),
			feedItem("https://example.com/b"),
		}}, nil
	}
	h.content.resolve = func(_ context.Context, item domain.FeedItem) (string, error) {
		if item.CanonicalURL == "https://example.com/b" {
			return "", eris.Wrap(domain.ErrRobotsDisallowed, "resolve")
		}

		return "body", nil
	}

	summary, err := h.service(2).CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v", err)
	}

	if summary.FailedItems != 1 || summary.Inserted != 1 {
		t.Fatalf("summary = %+v, want one failed and one stored item", summary)
	}

	failures := h.reporter.recordedItemFailures()
	if len(failures) != 1 {
		t.Fatalf("item failures = %d, want 1", len(failures))
	}
	if !eris.Is(failures[0].err, domain.ErrRobotsDisallowed) {
		t.Fatalf("error = %v, want domain.ErrRobotsDisallowed in the chain", failures[0].err)
	}
}

func TestCancelledResolutionDropsThePartialBatch(t *testing.T) {
	h := newHarness(source(1, "antara"))

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	h.feeds.read = func(_ context.Context, _, _, _ string) (domain.FeedResult, error) {
		return domain.FeedResult{Items: []domain.FeedItem{
			feedItem("https://example.com/a"),
			feedItem("https://example.com/b"),
		}}, nil
	}
	h.content.resolve = func(_ context.Context, _ domain.FeedItem) (string, error) {
		cancel()

		return "", context.Canceled
	}

	summary, err := h.service(2).CrawlAll(ctx)
	if !eris.Is(err, context.Canceled) {
		t.Fatalf("CrawlAll() error = %v, want context.Canceled", err)
	}

	if summary.Inserted != 0 {
		t.Fatalf("Inserted = %d, want 0", summary.Inserted)
	}
	if got := len(h.articles.recordedBatches()); got != 0 {
		t.Fatalf("bulk inserts = %d, want 0", got)
	}
	if got := len(h.sources.savedStates()); got != 0 {
		t.Fatalf("saved states = %d, want 0", got)
	}
	if got := len(h.reporter.recordedItemFailures()); got != 0 {
		t.Fatalf("item failures = %d, want 0; a shutdown is not an item failure", got)
	}
	if got := len(h.reporter.recordedFinished()); got != 0 {
		t.Fatalf("source summaries = %d, want 0 on shutdown", got)
	}
}
