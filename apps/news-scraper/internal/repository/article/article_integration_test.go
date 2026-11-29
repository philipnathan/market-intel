//go:build integration

package article_test

import (
	"context"
	"errors"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/database"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/database/testdb"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/repository/article"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/crawler"
)

// The repository must satisfy the interface the crawl flow declares.
var _ crawler.ArticleRepository = (*article.Repository)(nil)

func TestMain(m *testing.M) {
	os.Exit(testdb.Main(m))
}

func TestBulkInsertWritesBatchAndSkipsStoredRows(t *testing.T) {
	ctx := context.Background()
	repo, db := openRepository(t, ctx)
	sourceID := seedSource(t, ctx, db, "antara")

	published := time.Date(2026, 11, 28, 9, 30, 0, 0, time.FixedZone("WIB", 7*60*60))

	batch := []domain.Article{
		{
			SourceID:     sourceID,
			GUID:         "guid-one",
			URL:          "https://example.com/one?utm_source=rss",
			CanonicalURL: "https://example.com/one",
			Title:        "One",
			Author:       "Alice",
			Language:     "en",
			Summary:      "summary one",
			Content:      "content one",
			PublishedAt:  &published,
		},
		{
			SourceID:     sourceID,
			URL:          "https://example.com/two",
			CanonicalURL: "https://example.com/two",
			Title:        "Two",
			Language:     "en",
			Content:      "content two",
		},
	}

	inserted, err := repo.BulkInsert(ctx, batch)
	if err != nil {
		t.Fatalf("bulk insert: %v", err)
	}
	if inserted != 2 {
		t.Fatalf("inserted = %d, want 2", inserted)
	}

	inserted, err = repo.BulkInsert(ctx, batch)
	if err != nil {
		t.Fatalf("bulk insert again: %v", err)
	}
	if inserted != 0 {
		t.Fatalf("second identical batch inserted = %d, want 0", inserted)
	}

	mixed := append(batch[:1:1], domain.Article{
		SourceID:     sourceID,
		URL:          "https://example.com/three",
		CanonicalURL: "https://example.com/three",
		Title:        "Three",
		Language:     "en",
	})
	inserted, err = repo.BulkInsert(ctx, mixed)
	if err != nil {
		t.Fatalf("bulk insert mixed batch: %v", err)
	}
	if inserted != 1 {
		t.Fatalf("mixed batch inserted = %d, want 1", inserted)
	}

	stored, err := repo.GetByCanonicalURL(ctx, sourceID, "https://example.com/one")
	if err != nil {
		t.Fatalf("get one: %v", err)
	}
	if stored.Title != "One" || stored.Content != "content one" || stored.Author != "Alice" {
		t.Fatalf("stored article = %+v, want the values from the batch", stored)
	}
	if stored.URL != "https://example.com/one?utm_source=rss" {
		t.Fatalf("url = %q, want the feed link unchanged", stored.URL)
	}
	if stored.PublishedAt == nil || !stored.PublishedAt.Equal(published) {
		t.Fatalf("published_at = %v, want %v", stored.PublishedAt, published.UTC())
	}
	if stored.CreatedAt.IsZero() {
		t.Fatal("created_at is zero, want the database default")
	}

	unfilled, err := repo.GetByCanonicalURL(ctx, sourceID, "https://example.com/two")
	if err != nil {
		t.Fatalf("get two: %v", err)
	}
	if unfilled.PublishedAt != nil {
		t.Fatalf("published_at = %v, want SQL NULL", unfilled.PublishedAt)
	}
	if unfilled.Category != nil || unfilled.CategorizedAt != nil {
		t.Fatalf("category/categorized_at = %v/%v, want SQL NULL",
			unfilled.Category, unfilled.CategorizedAt)
	}
}

func TestBulkInsertSkipsDuplicatesInsideOneBatch(t *testing.T) {
	ctx := context.Background()
	repo, db := openRepository(t, ctx)
	sourceID := seedSource(t, ctx, db, "antara")

	batch := []domain.Article{
		{SourceID: sourceID, URL: "https://example.com/a", CanonicalURL: "https://example.com/a", Title: "First", Language: "en"},
		{SourceID: sourceID, URL: "https://example.com/a?ref=rss", CanonicalURL: "https://example.com/a", Title: "Second", Language: "en"},
	}

	inserted, err := repo.BulkInsert(ctx, batch)
	if err != nil {
		t.Fatalf("bulk insert: %v", err)
	}
	if inserted != 1 {
		t.Fatalf("inserted = %d, want 1", inserted)
	}

	var count int
	if err := db.SQL.QueryRowContext(ctx, "SELECT count(*) FROM articles").Scan(&count); err != nil {
		t.Fatalf("count articles: %v", err)
	}
	if count != 1 {
		t.Fatalf("stored rows = %d, want 1", count)
	}
}

func TestDirectDuplicateInsertIsRejectedByTheDatabase(t *testing.T) {
	ctx := context.Background()
	repo, db := openRepository(t, ctx)
	sourceID := seedSource(t, ctx, db, "antara")

	inserted, err := repo.BulkInsert(ctx, []domain.Article{
		{SourceID: sourceID, URL: "https://example.com/a", CanonicalURL: "https://example.com/a", Title: "First", Language: "en"},
	})
	if err != nil || inserted != 1 {
		t.Fatalf("bulk insert = %d, %v; want 1, nil", inserted, err)
	}

	// A plain insert bypasses the bulk write's ON CONFLICT clause, so the
	// database itself must refuse the duplicate.
	_, err = db.SQL.ExecContext(ctx, `
		INSERT INTO articles (source_id, url, canonical_url, title, language)
		VALUES ($1, $2, $3, $4, $5)`,
		sourceID, "https://example.com/a?other=1", "https://example.com/a", "Duplicate", "en",
	)

	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("error = %v, want a PostgreSQL error", err)
	}
	if pgErr.Code != "23505" {
		t.Fatalf("sqlstate = %s, want 23505", pgErr.Code)
	}
	if pgErr.ConstraintName != "articles_source_canonical_url_key" {
		t.Fatalf("constraint = %q, want articles_source_canonical_url_key", pgErr.ConstraintName)
	}
}

func TestExistingCanonicalURLs(t *testing.T) {
	ctx := context.Background()
	repo, db := openRepository(t, ctx)
	sourceID := seedSource(t, ctx, db, "antara")
	otherSourceID := seedSource(t, ctx, db, "globalvoices")

	_, err := repo.BulkInsert(ctx, []domain.Article{
		{SourceID: sourceID, URL: "https://example.com/a", CanonicalURL: "https://example.com/a", Title: "A", Language: "en"},
		{SourceID: sourceID, URL: "https://example.com/b", CanonicalURL: "https://example.com/b", Title: "B", Language: "en"},
	})
	if err != nil {
		t.Fatalf("bulk insert: %v", err)
	}

	stored, err := repo.ExistingCanonicalURLs(ctx, sourceID, []string{
		"https://example.com/a",
		"https://example.com/b",
		"https://example.com/c",
	})
	if err != nil {
		t.Fatalf("existing canonical urls: %v", err)
	}

	sort.Strings(stored)
	want := []string{"https://example.com/a", "https://example.com/b"}
	if len(stored) != len(want) {
		t.Fatalf("stored = %v, want %v", stored, want)
	}
	for i := range want {
		if stored[i] != want[i] {
			t.Fatalf("stored[%d] = %q, want %q", i, stored[i], want[i])
		}
	}

	empty, err := repo.ExistingCanonicalURLs(ctx, sourceID, nil)
	if err != nil {
		t.Fatalf("empty input: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("empty input returned %v, want no rows", empty)
	}

	other, err := repo.ExistingCanonicalURLs(ctx, otherSourceID, []string{"https://example.com/a"})
	if err != nil {
		t.Fatalf("other source: %v", err)
	}
	if len(other) != 0 {
		t.Fatalf("other source returned %v, want no rows", other)
	}
}

func TestGetByCanonicalURLReportsNotFound(t *testing.T) {
	ctx := context.Background()
	repo, db := openRepository(t, ctx)
	sourceID := seedSource(t, ctx, db, "antara")

	_, err := repo.GetByCanonicalURL(ctx, sourceID, "https://example.com/missing")
	if !eris.Is(err, domain.ErrNotFound) {
		t.Fatalf("error = %v, want domain.ErrNotFound", err)
	}
}

// openRepository returns a repository on a clean database.
func openRepository(t *testing.T, ctx context.Context) (*article.Repository, *database.DB) {
	t.Helper()

	db, err := database.Open(ctx, database.Options{
		DSN:          testdb.DSN(),
		MaxOpenConns: 2,
		MaxIdleConns: 1,
	}, nil)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}

	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})

	if _, err := db.SQL.ExecContext(ctx, "TRUNCATE articles, sources RESTART IDENTITY CASCADE"); err != nil {
		t.Fatalf("clean database: %v", err)
	}

	return article.New(db.GORM, db.SQL), db
}

// seedSource stores one enabled source and returns its id, because an article
// needs a real source row.
func seedSource(t *testing.T, ctx context.Context, db *database.DB, slug string) int64 {
	t.Helper()

	var id int64

	err := db.SQL.QueryRowContext(ctx, `
		INSERT INTO sources (slug, name, feed_url, language, enabled)
		VALUES ($1, $2, $3, 'en', true)
		RETURNING id`,
		slug, slug, "https://example.com/"+slug+".xml",
	).Scan(&id)
	if err != nil {
		t.Fatalf("seed source %s: %v", slug, err)
	}

	return id
}
