// Package source stores feeds and their conditional-GET state in PostgreSQL.
package source

import (
	"context"
	"time"

	"github.com/rotisserie/eris"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

// Repository reads and writes the sources table through the shared pool.
type Repository struct {
	db *gorm.DB
}

// New returns a repository that runs its queries on db, which must be the
// application's GORM handle so every layer uses one connection pool.
func New(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

// Upsert stores src and returns it with the stored id. The feed URL is the
// natural key: an existing row keeps its id and its fetch state, while the
// metadata columns take the values from configuration.
func (r *Repository) Upsert(ctx context.Context, src domain.Source) (domain.Source, error) {
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "feed_url"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"slug", "name", "site_url", "language", "enabled", "updated_at",
		}),
	}).Create(&src).Error
	if err != nil {
		return domain.Source{}, eris.Wrap(err, "upsert source")
	}

	return src, nil
}

// GetByFeedURL returns the source with that feed URL. A missing row is reported
// as domain.ErrNotFound so callers never have to know about the database
// library's sentinel.
func (r *Repository) GetByFeedURL(ctx context.Context, feedURL string) (domain.Source, error) {
	var src domain.Source

	err := r.db.WithContext(ctx).Where("feed_url = ?", feedURL).First(&src).Error
	if err != nil {
		if eris.Is(err, gorm.ErrRecordNotFound) {
			return domain.Source{}, eris.Wrapf(domain.ErrNotFound, "source with feed url %q", feedURL)
		}

		return domain.Source{}, eris.Wrap(err, "get source by feed url")
	}

	return src, nil
}

// ListEnabled returns every enabled source, ordered by slug so a crawl visits
// the same sources in the same order on every run.
func (r *Repository) ListEnabled(ctx context.Context) ([]domain.Source, error) {
	var sources []domain.Source

	err := r.db.WithContext(ctx).
		Where("enabled = ?", true).
		Order("slug").
		Find(&sources).Error
	if err != nil {
		return nil, eris.Wrap(err, "list enabled sources")
	}

	return sources, nil
}

// SaveFetchState records the headers of a successful feed fetch and when it
// happened. Only the fetch state changes: the metadata stays as configured.
func (r *Repository) SaveFetchState(ctx context.Context, id int64, etag, lastModified string, fetchedAt time.Time) error {
	result := r.db.WithContext(ctx).
		Model(&domain.Source{}).
		Where("id = ?", id).
		UpdateColumns(map[string]any{
			"etag":            etag,
			"last_modified":   lastModified,
			"last_fetched_at": fetchedAt.UTC(),
			"updated_at":      time.Now().UTC(),
		})
	if result.Error != nil {
		return eris.Wrapf(result.Error, "save fetch state of source %d", id)
	}
	if result.RowsAffected == 0 {
		return eris.Wrapf(domain.ErrNotFound, "source %d", id)
	}

	return nil
}
