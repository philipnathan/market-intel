// Package crawler holds the crawl flow for one source and the interfaces it
// needs from the outside. The interfaces are declared here, on the consumer
// side, and implemented by the repository and infrastructure packages, so this
// package can be tested with fakes and never imports those implementations.
package crawler

import (
	"context"
	"time"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

// SourceRepository stores feeds and their conditional-GET state.
type SourceRepository interface {
	// Upsert stores source and returns it with the stored id. FeedURL is the
	// natural key: an existing row keeps its id and fetch state while the
	// configured metadata is refreshed.
	Upsert(ctx context.Context, source domain.Source) (domain.Source, error)
	// GetByFeedURL returns the source with that feed URL, or an error matching
	// domain.ErrNotFound.
	GetByFeedURL(ctx context.Context, feedURL string) (domain.Source, error)
	// ListEnabled returns every enabled source, ordered by slug.
	ListEnabled(ctx context.Context) ([]domain.Source, error)
	// SaveFetchState records the response headers of a successful feed fetch and
	// when it happened. A missing id is reported as domain.ErrNotFound.
	SaveFetchState(ctx context.Context, id int64, etag, lastModified string, fetchedAt time.Time) error
}

// ArticleRepository stores extracted articles and answers deduplication
// questions about them.
type ArticleRepository interface {
	// ExistingCanonicalURLs returns the subset of canonicalURLs that is already
	// stored for the source. An empty input returns no rows without a query.
	ExistingCanonicalURLs(ctx context.Context, sourceID int64, canonicalURLs []string) ([]string, error)
	// GetByCanonicalURL returns the stored article for that source and normalized
	// URL, or an error matching domain.ErrNotFound.
	GetByCanonicalURL(ctx context.Context, sourceID int64, canonicalURL string) (domain.Article, error)
	// BulkInsert writes the whole batch as one parameterized statement and
	// returns how many rows were actually inserted. Rows that already exist for
	// the same (source, canonical URL) are skipped without an error.
	BulkInsert(ctx context.Context, articles []domain.Article) (int64, error)
}

// FeedReader reads one feed and returns its parsed items together with the
// validators to store. A 304 is a result with NotModified set, not an error.
// infra/feed.Client implements it.
type FeedReader interface {
	Read(ctx context.Context, feedURL, etag, lastModified string) (domain.FeedResult, error)
}

// ContentResolver returns the fullest plain text available for one item, using
// feed content or the article page. content.Resolver implements it.
type ContentResolver interface {
	Resolve(ctx context.Context, item domain.FeedItem, selector string) (string, error)
}

// Runner runs count indexed jobs with bounded concurrency. worker.Pool
// implements it.
type Runner interface {
	Do(ctx context.Context, count int, job func(context.Context, int) error) error
}

// Waiter blocks until one host may receive another request. worker.Limiter
// implements it.
type Waiter interface {
	Wait(ctx context.Context, rawURL string) error
}

// Reporter receives the events of a crawl that deserve a log line. The app
// layer implements it so each error is written once, with its stack, without
// this package importing the logger. A source whose feed could not be read gets
// SourceFailed instead of SourceFinished. The article fan-out calls ItemFailed
// from several goroutines, so an implementation must be safe for concurrent
// use.
type Reporter interface {
	SourceFinished(summary SourceSummary)
	SourceFailed(source domain.Source, err error)
	FetchStateFailed(source domain.Source, err error)
	ItemFailed(source domain.Source, item domain.FeedItem, err error)
	ChunkFailed(source domain.Source, rows int, err error)
}
