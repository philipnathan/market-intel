// Package article stores extracted articles in PostgreSQL. Reads go through
// GORM; the write path is one parameterized multi-row statement, because a
// crawl inserts a whole batch at once and a round trip per row would dominate
// the cost of a crawl.
package article

import (
	"context"
	"database/sql"

	"github.com/rotisserie/eris"
	"gorm.io/gorm"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

// Repository reads articles through the shared GORM handle and writes batches
// through the raw SQL connection of the same pool.
type Repository struct {
	db    *gorm.DB
	sqlDB *sql.DB
}

// New returns a repository that uses db for reads and sqlDB for the bulk write.
// Both must come from the application's one pool.
func New(db *gorm.DB, sqlDB *sql.DB) *Repository {
	return &Repository{db: db, sqlDB: sqlDB}
}

// ExistingCanonicalURLs returns the subset of canonicalURLs already stored for
// the source. An empty input is answered without a query.
func (r *Repository) ExistingCanonicalURLs(ctx context.Context, sourceID int64, canonicalURLs []string) ([]string, error) {
	if len(canonicalURLs) == 0 {
		return nil, nil
	}

	var stored []string

	err := r.db.WithContext(ctx).
		Model(&domain.Article{}).
		Where("source_id = ?", sourceID).
		Where("canonical_url IN ?", canonicalURLs).
		Pluck("canonical_url", &stored).Error
	if err != nil {
		return nil, eris.Wrap(err, "list stored canonical urls")
	}

	return stored, nil
}

// GetByCanonicalURL returns the stored article for that source and normalized
// URL. A missing row is reported as domain.ErrNotFound.
func (r *Repository) GetByCanonicalURL(ctx context.Context, sourceID int64, canonicalURL string) (domain.Article, error) {
	var stored domain.Article

	err := r.db.WithContext(ctx).
		Where("source_id = ?", sourceID).
		Where("canonical_url = ?", canonicalURL).
		First(&stored).Error
	if err != nil {
		if eris.Is(err, gorm.ErrRecordNotFound) {
			return domain.Article{}, eris.Wrapf(domain.ErrNotFound, "article %q of source %d", canonicalURL, sourceID)
		}

		return domain.Article{}, eris.Wrap(err, "get article by canonical url")
	}

	return stored, nil
}

// BulkInsert writes the batch as one statement and reports how many rows were
// inserted. A row whose (source, canonical URL) is already stored is skipped
// without an error, so re-crawling a feed is idempotent. The caller decides how
// large a batch is.
func (r *Repository) BulkInsert(ctx context.Context, articles []domain.Article) (int64, error) {
	if len(articles) == 0 {
		return 0, nil
	}

	query, args := insertStatement(articles)

	result, err := r.sqlDB.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, eris.Wrap(err, "bulk insert articles")
	}

	inserted, err := result.RowsAffected()
	if err != nil {
		return 0, eris.Wrap(err, "count inserted articles")
	}

	return inserted, nil
}
