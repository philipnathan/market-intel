package crawler_test

import (
	"context"
	"sync"
	"time"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/crawler"
)

// syncRunner runs jobs one by one on the caller's goroutine, in index order, so
// the flow tests are deterministic. It returns the context error like the real
// pool does.
type syncRunner struct{}

func (syncRunner) Do(ctx context.Context, count int, job func(context.Context, int) error) error {
	for index := 0; index < count; index++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := job(ctx, index); err != nil {
			return err
		}
	}

	return ctx.Err()
}

// harness holds every fake the crawl flow needs.
type harness struct {
	sources  *fakeSourceRepository
	articles *fakeArticleRepository
	feeds    *fakeFeedReader
	content  *fakeContentResolver
	waiter   *fakeWaiter
	reporter *fakeReporter
}

func newHarness(sources ...domain.Source) *harness {
	return &harness{
		sources:  &fakeSourceRepository{sources: sources},
		articles: &fakeArticleRepository{},
		feeds:    &fakeFeedReader{},
		content:  &fakeContentResolver{},
		waiter:   &fakeWaiter{},
		reporter: &fakeReporter{},
	}
}

func (h *harness) service(chunkSize int) *crawler.Service {
	return h.serviceWithPools(chunkSize, syncRunner{}, syncRunner{})
}

func (h *harness) serviceWithPools(chunkSize int, sourcesPool, articlesPool crawler.Runner) *crawler.Service {
	return crawler.New(crawler.Options{
		Sources:      h.sources,
		Articles:     h.articles,
		Feeds:        h.feeds,
		Content:      h.content,
		Limiter:      h.waiter,
		SourcesPool:  sourcesPool,
		ArticlesPool: articlesPool,
		Reporter:     h.reporter,
		ChunkSize:    chunkSize,
	})
}

// source returns an enabled source with the fields the flow reads.
func source(id int64, slug string) domain.Source {
	return domain.Source{
		ID:       id,
		Slug:     slug,
		Name:     "Name " + slug,
		FeedURL:  "https://" + slug + ".example/feed.xml",
		SiteURL:  "https://" + slug + ".example",
		Language: "en",
		Enabled:  true,
	}
}

// feedItem returns one parsed item with a tracking parameter in its raw link.
func feedItem(canonicalURL string) domain.FeedItem {
	return domain.FeedItem{
		GUID:         "guid " + canonicalURL,
		URL:          canonicalURL + "?utm_source=rss",
		CanonicalURL: canonicalURL,
		Title:        "Title " + canonicalURL,
		Author:       "Author",
		Summary:      "Summary",
		Content:      "<p>feed body</p>",
	}
}

type fetchState struct {
	sourceID     int64
	etag         string
	lastModified string
	fetchedAt    time.Time
}

type fakeSourceRepository struct {
	mu        sync.Mutex
	sources   []domain.Source
	listErr   error
	saveErr   error
	saved     []fetchState
	listCalls int
}

func (r *fakeSourceRepository) Upsert(_ context.Context, src domain.Source) (domain.Source, error) {
	return src, nil
}

func (r *fakeSourceRepository) GetByFeedURL(_ context.Context, _ string) (domain.Source, error) {
	return domain.Source{}, domain.ErrNotFound
}

func (r *fakeSourceRepository) ListEnabled(ctx context.Context) ([]domain.Source, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.listCalls++

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.listErr != nil {
		return nil, r.listErr
	}

	return append([]domain.Source(nil), r.sources...), nil
}

func (r *fakeSourceRepository) SaveFetchState(
	ctx context.Context,
	id int64,
	etag, lastModified string,
	fetchedAt time.Time,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}
	if r.saveErr != nil {
		return r.saveErr
	}

	r.saved = append(r.saved, fetchState{
		sourceID:     id,
		etag:         etag,
		lastModified: lastModified,
		fetchedAt:    fetchedAt,
	})

	return nil
}

func (r *fakeSourceRepository) savedStates() []fetchState {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]fetchState(nil), r.saved...)
}

func (r *fakeSourceRepository) listCallCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.listCalls
}

type fakeArticleRepository struct {
	mu              sync.Mutex
	stored          []string
	existingErr     error
	existingQueries [][]string
	batches         [][]domain.Article
	insertedPerCall []int64
	insertErrs      []error
	afterInsert     func(call int)
	insertCalls     int
}

func (r *fakeArticleRepository) ExistingCanonicalURLs(
	ctx context.Context,
	_ int64,
	canonicalURLs []string,
) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.existingQueries = append(r.existingQueries, append([]string(nil), canonicalURLs...))

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.existingErr != nil {
		return nil, r.existingErr
	}

	return append([]string(nil), r.stored...), nil
}

func (r *fakeArticleRepository) GetByCanonicalURL(
	_ context.Context,
	_ int64,
	_ string,
) (domain.Article, error) {
	return domain.Article{}, domain.ErrNotFound
}

func (r *fakeArticleRepository) BulkInsert(ctx context.Context, articles []domain.Article) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	call := r.insertCalls
	r.insertCalls++

	r.batches = append(r.batches, append([]domain.Article(nil), articles...))

	if r.afterInsert != nil {
		defer r.afterInsert(call)
	}

	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if call < len(r.insertErrs) && r.insertErrs[call] != nil {
		return 0, r.insertErrs[call]
	}

	inserted := int64(len(articles))
	if call < len(r.insertedPerCall) {
		inserted = r.insertedPerCall[call]
	}

	return inserted, nil
}

func (r *fakeArticleRepository) recordedBatches() [][]domain.Article {
	r.mu.Lock()
	defer r.mu.Unlock()

	batches := make([][]domain.Article, len(r.batches))
	for index, batch := range r.batches {
		batches[index] = append([]domain.Article(nil), batch...)
	}

	return batches
}

func (r *fakeArticleRepository) recordedExistingQueries() [][]string {
	r.mu.Lock()
	defer r.mu.Unlock()

	queries := make([][]string, len(r.existingQueries))
	for index, query := range r.existingQueries {
		queries[index] = append([]string(nil), query...)
	}

	return queries
}

func (r *fakeArticleRepository) insertCallCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.insertCalls
}

type feedCall struct {
	feedURL      string
	etag         string
	lastModified string
}

type fakeFeedReader struct {
	mu    sync.Mutex
	read  func(ctx context.Context, feedURL, etag, lastModified string) (domain.FeedResult, error)
	calls []feedCall
}

func (f *fakeFeedReader) Read(
	ctx context.Context,
	feedURL, etag, lastModified string,
) (domain.FeedResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, feedCall{feedURL: feedURL, etag: etag, lastModified: lastModified})
	read := f.read
	f.mu.Unlock()

	if read == nil {
		return domain.FeedResult{}, nil
	}

	return read(ctx, feedURL, etag, lastModified)
}

func (f *fakeFeedReader) recordedCalls() []feedCall {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]feedCall(nil), f.calls...)
}

type resolveCall struct {
	item     domain.FeedItem
	selector string
}

type fakeContentResolver struct {
	mu      sync.Mutex
	resolve func(ctx context.Context, item domain.FeedItem) (string, error)
	calls   []resolveCall
}

func (f *fakeContentResolver) Resolve(
	ctx context.Context,
	item domain.FeedItem,
	selector string,
) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, resolveCall{item: item, selector: selector})
	resolve := f.resolve
	f.mu.Unlock()

	if resolve == nil {
		return "content:" + item.CanonicalURL, nil
	}

	return resolve(ctx, item)
}

func (f *fakeContentResolver) recordedCalls() []resolveCall {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]resolveCall(nil), f.calls...)
}

type fakeWaiter struct {
	mu    sync.Mutex
	calls []string
	errs  map[string]error
}

func (w *fakeWaiter) Wait(ctx context.Context, rawURL string) error {
	w.mu.Lock()
	w.calls = append(w.calls, rawURL)
	err := w.errs[rawURL]
	w.mu.Unlock()

	if err != nil {
		return err
	}

	return ctx.Err()
}

func (w *fakeWaiter) recordedCalls() []string {
	w.mu.Lock()
	defer w.mu.Unlock()

	return append([]string(nil), w.calls...)
}

type sourceFailure struct {
	slug string
	err  error
}

type itemFailure struct {
	slug         string
	canonicalURL string
	err          error
}

type chunkFailure struct {
	slug string
	rows int
	err  error
}

type fakeReporter struct {
	mu                 sync.Mutex
	finished           []crawler.SourceSummary
	sourceFailures     []sourceFailure
	fetchStateFailures []sourceFailure
	itemFailures       []itemFailure
	chunkFailures      []chunkFailure
}

func (r *fakeReporter) SourceFinished(summary crawler.SourceSummary) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.finished = append(r.finished, summary)
}

func (r *fakeReporter) SourceFailed(source domain.Source, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.sourceFailures = append(r.sourceFailures, sourceFailure{slug: source.Slug, err: err})
}

func (r *fakeReporter) FetchStateFailed(source domain.Source, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.fetchStateFailures = append(r.fetchStateFailures, sourceFailure{slug: source.Slug, err: err})
}

func (r *fakeReporter) ItemFailed(source domain.Source, item domain.FeedItem, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.itemFailures = append(r.itemFailures, itemFailure{
		slug:         source.Slug,
		canonicalURL: item.CanonicalURL,
		err:          err,
	})
}

func (r *fakeReporter) ChunkFailed(source domain.Source, rows int, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.chunkFailures = append(r.chunkFailures, chunkFailure{slug: source.Slug, rows: rows, err: err})
}

func (r *fakeReporter) recordedFinished() []crawler.SourceSummary {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]crawler.SourceSummary(nil), r.finished...)
}

func (r *fakeReporter) recordedSourceFailures() []sourceFailure {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]sourceFailure(nil), r.sourceFailures...)
}

func (r *fakeReporter) recordedFetchStateFailures() []sourceFailure {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]sourceFailure(nil), r.fetchStateFailures...)
}

func (r *fakeReporter) recordedItemFailures() []itemFailure {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]itemFailure(nil), r.itemFailures...)
}

func (r *fakeReporter) recordedChunkFailures() []chunkFailure {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]chunkFailure(nil), r.chunkFailures...)
}
