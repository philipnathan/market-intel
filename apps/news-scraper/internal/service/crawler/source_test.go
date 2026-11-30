package crawler_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

func TestUnchangedFeedStoresValidatorsAndStops(t *testing.T) {
	src := source(3, "antara")
	src.ETag = `"old"`
	src.LastModified = "Sun, 30 Nov 2026 09:00:00 GMT"

	h := newHarness(src)
	h.feeds.read = func(_ context.Context, feedURL, etag, lastModified string) (domain.FeedResult, error) {
		if feedURL != src.FeedURL {
			t.Errorf("feed url = %q, want %q", feedURL, src.FeedURL)
		}
		if etag != src.ETag || lastModified != src.LastModified {
			t.Errorf("validators = %q/%q, want the stored ones", etag, lastModified)
		}

		return domain.FeedResult{NotModified: true, ETag: etag, LastModified: lastModified}, nil
	}

	summary, err := h.service(2).CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v", err)
	}

	if summary.Sources != 1 || summary.UnchangedSources != 1 || summary.FailedSources != 0 {
		t.Fatalf("summary = %+v, want one unchanged source", summary)
	}
	if summary.Found != 0 || summary.Inserted != 0 {
		t.Fatalf("counts = %+v, want no items", summary.Counts)
	}

	states := h.sources.savedStates()
	if len(states) != 1 {
		t.Fatalf("saved states = %d, want 1", len(states))
	}
	if states[0].sourceID != src.ID || states[0].etag != src.ETag || states[0].lastModified != src.LastModified {
		t.Fatalf("saved state = %+v, want the stored validators", states[0])
	}
	if states[0].fetchedAt.IsZero() || states[0].fetchedAt.Location() != time.UTC {
		t.Fatalf("fetched_at = %v, want a UTC time", states[0].fetchedAt)
	}

	if got := len(h.content.recordedCalls()); got != 0 {
		t.Fatalf("article resolutions = %d, want 0", got)
	}
	if got := h.articles.insertCallCount(); got != 0 {
		t.Fatalf("bulk inserts = %d, want 0", got)
	}

	waits := h.waiter.recordedCalls()
	if len(waits) != 1 || waits[0] != src.FeedURL {
		t.Fatalf("limiter waits = %v, want one for the feed", waits)
	}

	finished := h.reporter.recordedFinished()
	if len(finished) != 1 || !finished[0].Unchanged || finished[0].Slug != src.Slug {
		t.Fatalf("source summaries = %+v, want one unchanged summary", finished)
	}
}

func TestSuccessfulFeedWritesArticlesAndSavesState(t *testing.T) {
	src := source(7, "antara")

	h := newHarness(src)

	published := time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)
	items := []domain.FeedItem{
		feedItem("https://example.com/a"),
		feedItem("https://example.com/b"),
	}
	items[0].PublishedAt = &published

	h.feeds.read = func(_ context.Context, _, _, _ string) (domain.FeedResult, error) {
		return domain.FeedResult{
			ETag:         `"new"`,
			LastModified: "Sun, 30 Nov 2026 10:00:00 GMT",
			Items:        items,
		}, nil
	}
	h.content.resolve = func(_ context.Context, item domain.FeedItem) (string, error) {
		return "body " + item.CanonicalURL, nil
	}

	summary, err := h.service(2).CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v", err)
	}

	if summary.Found != 2 || summary.Extracted != 2 || summary.Inserted != 2 {
		t.Fatalf("summary = %+v, want two extracted and written articles", summary)
	}
	if summary.FailedSources != 0 || summary.FailedItems != 0 || summary.Conflicted != 0 {
		t.Fatalf("summary failures = %+v, want none", summary.Counts)
	}

	states := h.sources.savedStates()
	if len(states) != 1 || states[0].sourceID != src.ID || states[0].etag != `"new"` {
		t.Fatalf("saved states = %+v, want the new validators", states)
	}

	batches := h.articles.recordedBatches()
	if len(batches) != 1 || len(batches[0]) != 2 {
		t.Fatalf("batches = %+v, want one batch of two", batches)
	}

	first := batches[0][0]
	if first.SourceID != src.ID || first.URL != items[0].URL || first.CanonicalURL != items[0].CanonicalURL {
		t.Fatalf("article = %+v, want the item's link and the source id", first)
	}
	if first.GUID != items[0].GUID || first.Title != items[0].Title || first.Author != items[0].Author {
		t.Fatalf("article = %+v, want the feed's fields", first)
	}
	if first.Language != src.Language {
		t.Fatalf("language = %q, want the source's %q", first.Language, src.Language)
	}
	if first.Summary != items[0].Summary || first.Content != "body https://example.com/a" {
		t.Fatalf("text = %q/%q, want the item's summary and the resolved body", first.Summary, first.Content)
	}
	if first.PublishedAt == nil || !first.PublishedAt.Equal(published) {
		t.Fatalf("published_at = %v, want %v", first.PublishedAt, published)
	}
	if first.Category != nil || first.CategorizedAt != nil {
		t.Fatalf("category/categorized_at = %v/%v, want nil", first.Category, first.CategorizedAt)
	}

	for _, call := range h.content.recordedCalls() {
		if call.selector != "" {
			t.Fatalf("selector = %q, want empty", call.selector)
		}
	}

	waits := h.waiter.recordedCalls()
	if len(waits) != 3 {
		t.Fatalf("limiter waits = %d, want one for the feed and one per article", len(waits))
	}
}

func TestInvalidAndDuplicateLinksAreSkippedBeforeResolution(t *testing.T) {
	h := newHarness(source(1, "antara"))

	h.feeds.read = func(_ context.Context, _, _, _ string) (domain.FeedResult, error) {
		return domain.FeedResult{Items: []domain.FeedItem{
			feedItem("https://example.com/a"),
			{URL: "https://example.com/invalid"},
			feedItem("https://example.com/a"),
		}}, nil
	}

	summary, err := h.service(2).CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v", err)
	}

	if summary.Found != 3 || summary.SkippedInvalid != 1 || summary.SkippedDuplicate != 1 {
		t.Fatalf("summary = %+v, want one invalid and one duplicate", summary)
	}
	if summary.Extracted != 1 || summary.Inserted != 1 {
		t.Fatalf("summary = %+v, want one stored article", summary)
	}

	queries := h.articles.recordedExistingQueries()
	if len(queries) != 1 || len(queries[0]) != 1 || queries[0][0] != "https://example.com/a" {
		t.Fatalf("stored-url queries = %v, want one query with the unique link", queries)
	}

	if got := len(h.content.recordedCalls()); got != 1 {
		t.Fatalf("article resolutions = %d, want 1", got)
	}
	if got := len(h.waiter.recordedCalls()); got != 2 {
		t.Fatalf("limiter waits = %d, want one for the feed and one for the article", got)
	}
}

func TestStoredURLsAreFilteredBeforeResolution(t *testing.T) {
	h := newHarness(source(1, "antara"))
	h.articles.stored = []string{"https://example.com/a"}

	h.feeds.read = func(_ context.Context, _, _, _ string) (domain.FeedResult, error) {
		return domain.FeedResult{Items: []domain.FeedItem{
			feedItem("https://example.com/a"),
			feedItem("https://example.com/b"),
		}}, nil
	}

	summary, err := h.service(2).CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v", err)
	}

	if summary.SkippedExisting != 1 || summary.Extracted != 1 || summary.Inserted != 1 {
		t.Fatalf("summary = %+v, want one skipped and one stored", summary)
	}

	queries := h.articles.recordedExistingQueries()
	if len(queries) != 1 || len(queries[0]) != 2 {
		t.Fatalf("stored-url queries = %v, want one query with both links", queries)
	}

	calls := h.content.recordedCalls()
	if len(calls) != 1 || calls[0].item.CanonicalURL != "https://example.com/b" {
		t.Fatalf("resolutions = %+v, want only the new link", calls)
	}

	if got := len(h.waiter.recordedCalls()); got != 2 {
		t.Fatalf("limiter waits = %d, want one for the feed and one for the new article", got)
	}
}

func TestOneItemFailureIsReportedAndTheRestAreWritten(t *testing.T) {
	h := newHarness(source(1, "antara"))
	boom := errors.New("extract failed")

	h.feeds.read = func(_ context.Context, _, _, _ string) (domain.FeedResult, error) {
		return domain.FeedResult{Items: []domain.FeedItem{
			feedItem("https://example.com/a"),
			feedItem("https://example.com/b"),
			feedItem("https://example.com/c"),
		}}, nil
	}
	h.content.resolve = func(_ context.Context, item domain.FeedItem) (string, error) {
		if item.CanonicalURL == "https://example.com/b" {
			return "", boom
		}

		return "body " + item.CanonicalURL, nil
	}

	summary, err := h.service(2).CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v", err)
	}

	if summary.FailedSources != 0 || summary.FailedItems != 1 || summary.Extracted != 2 || summary.Inserted != 2 {
		t.Fatalf("summary = %+v, want one failed item and two stored", summary)
	}

	failures := h.reporter.recordedItemFailures()
	if len(failures) != 1 || failures[0].canonicalURL != "https://example.com/b" || !errors.Is(failures[0].err, boom) {
		t.Fatalf("item failures = %+v, want the failing link", failures)
	}

	batches := h.articles.recordedBatches()
	if len(batches) != 1 || len(batches[0]) != 2 {
		t.Fatalf("batches = %+v, want two stored articles", batches)
	}
	if batches[0][0].CanonicalURL != "https://example.com/a" || batches[0][1].CanonicalURL != "https://example.com/c" {
		t.Fatalf("batch order = %+v, want feed order without the failed item", batches[0])
	}

	finished := h.reporter.recordedFinished()
	if len(finished) != 1 || finished[0].FailedItems != 1 || finished[0].Extracted != 2 {
		t.Fatalf("source summary = %+v, want the item counts", finished)
	}
}

func TestArticlesAreWrittenInChunks(t *testing.T) {
	h := newHarness(source(1, "antara"))

	h.feeds.read = func(_ context.Context, _, _, _ string) (domain.FeedResult, error) {
		return domain.FeedResult{Items: []domain.FeedItem{
			feedItem("https://example.com/1"),
			feedItem("https://example.com/2"),
			feedItem("https://example.com/3"),
			feedItem("https://example.com/4"),
			feedItem("https://example.com/5"),
		}}, nil
	}

	summary, err := h.service(2).CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v", err)
	}

	if summary.Inserted != 5 || summary.Conflicted != 0 {
		t.Fatalf("summary = %+v, want five inserted rows", summary)
	}

	batches := h.articles.recordedBatches()
	if len(batches) != 3 || len(batches[0]) != 2 || len(batches[1]) != 2 || len(batches[2]) != 1 {
		t.Fatalf("batch sizes = %v, want 2/2/1", batchSizes(batches))
	}
}

func TestArticlesAreWrittenInChunksAndConflictsAreCounted(t *testing.T) {
	h := newHarness(source(1, "antara"))
	h.articles.insertedPerCall = []int64{2, 1, 1}

	h.feeds.read = func(_ context.Context, _, _, _ string) (domain.FeedResult, error) {
		return domain.FeedResult{Items: []domain.FeedItem{
			feedItem("https://example.com/1"),
			feedItem("https://example.com/2"),
			feedItem("https://example.com/3"),
			feedItem("https://example.com/4"),
			feedItem("https://example.com/5"),
		}}, nil
	}

	summary, err := h.service(2).CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v", err)
	}

	if summary.Inserted != 4 || summary.Conflicted != 1 || summary.FailedWrites != 0 {
		t.Fatalf("summary = %+v, want 4 inserted and 1 conflict", summary)
	}

	batches := h.articles.recordedBatches()
	if len(batches) != 3 || len(batches[0]) != 2 || len(batches[1]) != 2 || len(batches[2]) != 1 {
		t.Fatalf("batch sizes = %v, want 2/2/1", batchSizes(batches))
	}

	finished := h.reporter.recordedFinished()
	if len(finished) != 1 || finished[0].Inserted != 4 || finished[0].Conflicted != 1 {
		t.Fatalf("source summary = %+v, want the write counts", finished)
	}
}

func TestAFailedChunkIsReportedAndTheNextChunkStillRuns(t *testing.T) {
	h := newHarness(source(1, "antara"))
	boom := errors.New("insert failed")
	h.articles.insertErrs = []error{boom}

	h.feeds.read = func(_ context.Context, _, _, _ string) (domain.FeedResult, error) {
		return domain.FeedResult{Items: []domain.FeedItem{
			feedItem("https://example.com/1"),
			feedItem("https://example.com/2"),
			feedItem("https://example.com/3"),
			feedItem("https://example.com/4"),
		}}, nil
	}

	summary, err := h.service(2).CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v", err)
	}

	if summary.FailedSources != 0 || summary.FailedWrites != 2 || summary.Inserted != 2 {
		t.Fatalf("summary = %+v, want one failed chunk and one stored", summary)
	}

	if got := h.articles.insertCallCount(); got != 2 {
		t.Fatalf("bulk insert calls = %d, want 2", got)
	}

	failures := h.reporter.recordedChunkFailures()
	if len(failures) != 1 || failures[0].rows != 2 || !errors.Is(failures[0].err, boom) {
		t.Fatalf("chunk failures = %+v, want the first chunk", failures)
	}

	if got := len(h.sources.savedStates()); got != 0 {
		t.Fatalf("saved states = %d, want none so the next crawl retries", got)
	}

	finished := h.reporter.recordedFinished()
	if len(finished) != 1 || finished[0].FailedWrites != 2 {
		t.Fatalf("source summary = %+v, want the failed write count", finished)
	}
}

func TestCancellationBetweenChunksStopsTheRemainingChunks(t *testing.T) {
	h := newHarness(source(1, "antara"))

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	h.feeds.read = func(_ context.Context, _, _, _ string) (domain.FeedResult, error) {
		return domain.FeedResult{Items: []domain.FeedItem{
			feedItem("https://example.com/1"),
			feedItem("https://example.com/2"),
			feedItem("https://example.com/3"),
			feedItem("https://example.com/4"),
		}}, nil
	}
	h.articles.afterInsert = func(call int) {
		if call == 0 {
			cancel()
		}
	}

	summary, err := h.service(2).CrawlAll(ctx)
	if !eris.Is(err, context.Canceled) {
		t.Fatalf("CrawlAll() error = %v, want context.Canceled", err)
	}

	if got := h.articles.insertCallCount(); got != 1 {
		t.Fatalf("bulk insert calls = %d, want only the first chunk", got)
	}
	if summary.Inserted != 2 {
		t.Fatalf("Inserted = %d, want the first chunk only", summary.Inserted)
	}
	if got := len(h.sources.savedStates()); got != 0 {
		t.Fatalf("saved states = %d, want none after cancellation", got)
	}
}

func TestAFailedFetchStateSaveIsReportedButDoesNotDropArticles(t *testing.T) {
	h := newHarness(source(1, "antara"))
	boom := errors.New("state save failed")
	h.sources.saveErr = boom

	h.feeds.read = func(_ context.Context, _, _, _ string) (domain.FeedResult, error) {
		return domain.FeedResult{Items: []domain.FeedItem{feedItem("https://example.com/a")}}, nil
	}

	summary, err := h.service(2).CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v", err)
	}

	if summary.Inserted != 1 || summary.FailedSources != 0 {
		t.Fatalf("summary = %+v, want the article stored", summary)
	}

	failures := h.reporter.recordedFetchStateFailures()
	if len(failures) != 1 || !errors.Is(failures[0].err, boom) {
		t.Fatalf("fetch state failures = %+v, want the save error", failures)
	}

	if got := len(h.reporter.recordedFinished()); got != 1 {
		t.Fatalf("source summaries = %d, want 1", got)
	}
}

func TestFeedWaitFailureStopsTheSource(t *testing.T) {
	src := source(1, "antara")
	h := newHarness(src)
	boom := errors.New("limiter failed")
	h.waiter.errs = map[string]error{src.FeedURL: boom}

	summary, err := h.service(2).CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v", err)
	}

	if summary.FailedSources != 1 || summary.Inserted != 0 {
		t.Fatalf("summary = %+v, want the source failed before the feed", summary)
	}
	if got := len(h.feeds.recordedCalls()); got != 0 {
		t.Fatalf("feed reads = %d, want 0", got)
	}

	failures := h.reporter.recordedSourceFailures()
	if len(failures) != 1 || !errors.Is(failures[0].err, boom) {
		t.Fatalf("source failures = %+v, want the limiter error", failures)
	}
}

func TestStoredURLQueryFailureStopsTheSource(t *testing.T) {
	h := newHarness(source(1, "antara"))
	boom := errors.New("query failed")
	h.articles.existingErr = boom

	h.feeds.read = func(_ context.Context, _, _, _ string) (domain.FeedResult, error) {
		return domain.FeedResult{Items: []domain.FeedItem{feedItem("https://example.com/a")}}, nil
	}

	summary, err := h.service(2).CrawlAll(context.Background())
	if err != nil {
		t.Fatalf("CrawlAll() error: %v", err)
	}

	if summary.FailedSources != 1 || summary.Inserted != 0 {
		t.Fatalf("summary = %+v, want the source failed after the feed", summary)
	}
	if got := len(h.content.recordedCalls()); got != 0 {
		t.Fatalf("article resolutions = %d, want 0", got)
	}
	if got := len(h.sources.savedStates()); got != 0 {
		t.Fatalf("saved states = %d, want none so the next crawl retries", got)
	}

	failures := h.reporter.recordedSourceFailures()
	if len(failures) != 1 || !errors.Is(failures[0].err, boom) {
		t.Fatalf("source failures = %+v, want the query error", failures)
	}
}

// batchSizes returns the size of every recorded bulk insert.
func batchSizes(batches [][]domain.Article) []int {
	sizes := make([]int, len(batches))
	for index, batch := range batches {
		sizes[index] = len(batch)
	}

	return sizes
}
