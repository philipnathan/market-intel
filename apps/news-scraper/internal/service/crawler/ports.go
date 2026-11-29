// Package crawler holds the crawl flow for one source and the interfaces it
// needs from the outside. The interfaces are declared here, on the consumer
// side, and implemented by the repository package, so this package can be tested
// with fakes. The exact set is confirmed when the crawl flow is written.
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
