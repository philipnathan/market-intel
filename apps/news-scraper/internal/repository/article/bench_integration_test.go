//go:build integration

package article_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/config"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/database"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/database/testdb"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/repository/article"
)

const benchmarkRows = 1000

// benchmarkBody is roughly 2 KB per article, so the comparison includes the
// payload a real article sends to the database.
var benchmarkBody = strings.Repeat("Synthetic article body for the write benchmark. ", 48)

// BenchmarkBulkInsert measures the crawl's write path: the batch is split into
// the configured chunk size and each chunk is one multi-row statement.
func BenchmarkBulkInsert(b *testing.B) {
	ctx := context.Background()
	db, repo, sourceID := setupArticleBenchmark(b)
	rows := benchmarkArticles(sourceID)
	chunkSize := config.Default().Crawler.ChunkSize

	b.ReportAllocs()
	b.ResetTimer()

	for index := 0; index < b.N; index++ {
		b.StopTimer()
		truncateBenchmarkArticles(b, db)
		b.StartTimer()

		started := time.Now()
		inserted := insertInChunks(b, ctx, repo, rows, chunkSize)
		elapsed := time.Since(started)

		b.StopTimer()
		if inserted != int64(len(rows)) {
			b.Fatalf("inserted = %d, want %d", inserted, len(rows))
		}
		b.ReportMetric(float64(inserted)/elapsed.Seconds(), "rows/s")
		b.StartTimer()
	}
}

// BenchmarkRowByRowInsert measures the same rows written one statement at a
// time inside one transaction and with a prepared statement, so the comparison
// is about round trips rather than commit overhead.
func BenchmarkRowByRowInsert(b *testing.B) {
	ctx := context.Background()
	db, _, sourceID := setupArticleBenchmark(b)
	rows := benchmarkArticles(sourceID)

	const insertStatement = `
INSERT INTO articles (
    source_id, guid, url, canonical_url, title, author,
    language, summary, content, published_at, category, categorized_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULL, NULL)
ON CONFLICT (source_id, canonical_url) DO NOTHING`

	b.ReportAllocs()
	b.ResetTimer()

	for index := 0; index < b.N; index++ {
		b.StopTimer()
		truncateBenchmarkArticles(b, db)
		b.StartTimer()

		started := time.Now()
		inserted := insertOneByOne(b, ctx, db, insertStatement, rows)
		elapsed := time.Since(started)

		b.StopTimer()
		if inserted != int64(len(rows)) {
			b.Fatalf("inserted = %d, want %d", inserted, len(rows))
		}
		b.ReportMetric(float64(inserted)/elapsed.Seconds(), "rows/s")
		b.StartTimer()
	}
}

// setupArticleBenchmark opens a connection to the disposable database, starts
// from a clean schema and stores the source every article belongs to.
func setupArticleBenchmark(b *testing.B) (*database.DB, *article.Repository, int64) {
	b.Helper()

	db, err := database.Open(context.Background(), database.Options{
		DSN:          testdb.DSN(),
		MaxOpenConns: 4,
		MaxIdleConns: 2,
	}, nil)
	if err != nil {
		b.Fatalf("open database: %v", err)
	}
	b.Cleanup(func() {
		if err := db.Close(); err != nil {
			b.Errorf("close database: %v", err)
		}
	})

	ctx := context.Background()
	if _, err := db.SQL.ExecContext(ctx, "TRUNCATE articles, sources RESTART IDENTITY CASCADE"); err != nil {
		b.Fatalf("clean database: %v", err)
	}

	var sourceID int64

	err = db.SQL.QueryRowContext(ctx, `
		INSERT INTO sources (slug, name, feed_url, language, enabled)
		VALUES ('benchmark', 'Benchmark', 'https://benchmark.example/feed.xml', 'en', true)
		RETURNING id`,
	).Scan(&sourceID)
	if err != nil {
		b.Fatalf("seed source: %v", err)
	}

	return db, article.New(db.GORM, db.SQL), sourceID
}

// benchmarkArticles builds the same synthetic batch for both benchmarks.
func benchmarkArticles(sourceID int64) []domain.Article {
	published := time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)

	rows := make([]domain.Article, 0, benchmarkRows)
	for index := 0; index < benchmarkRows; index++ {
		link := fmt.Sprintf("https://benchmark.example/articles/%d", index)
		rows = append(rows, domain.Article{
			SourceID:     sourceID,
			GUID:         fmt.Sprintf("guid-%d", index),
			URL:          link + "?utm_source=rss",
			CanonicalURL: link,
			Title:        fmt.Sprintf("Article %d", index),
			Author:       "Benchmark Author",
			Language:     "en",
			Summary:      "Synthetic summary",
			Content:      benchmarkBody,
			PublishedAt:  &published,
		})
	}

	return rows
}

// insertInChunks writes the batch with one multi-row statement per chunk, the
// way a crawl writes a source's articles.
func insertInChunks(
	b *testing.B,
	ctx context.Context,
	repo *article.Repository,
	rows []domain.Article,
	chunkSize int,
) int64 {
	b.Helper()

	var inserted int64

	for start := 0; start < len(rows); start += chunkSize {
		end := min(start+chunkSize, len(rows))

		count, err := repo.BulkInsert(ctx, rows[start:end])
		if err != nil {
			b.Fatalf("bulk insert chunk: %v", err)
		}

		inserted += count
	}

	return inserted
}

// insertOneByOne writes the batch with one prepared statement per row inside a
// single transaction.
func insertOneByOne(
	b *testing.B,
	ctx context.Context,
	db *database.DB,
	statement string,
	rows []domain.Article,
) int64 {
	b.Helper()

	tx, err := db.SQL.BeginTx(ctx, nil)
	if err != nil {
		b.Fatalf("begin transaction: %v", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	prepared, err := tx.PrepareContext(ctx, statement)
	if err != nil {
		b.Fatalf("prepare statement: %v", err)
	}
	defer func() {
		_ = prepared.Close()
	}()

	var inserted int64

	for _, row := range rows {
		result, err := prepared.ExecContext(ctx,
			row.SourceID, row.GUID, row.URL, row.CanonicalURL, row.Title, row.Author,
			row.Language, row.Summary, row.Content, row.PublishedAt,
		)
		if err != nil {
			b.Fatalf("insert row: %v", err)
		}

		affected, err := result.RowsAffected()
		if err != nil {
			b.Fatalf("count row: %v", err)
		}

		inserted += affected
	}

	if err := tx.Commit(); err != nil {
		b.Fatalf("commit transaction: %v", err)
	}

	return inserted
}

func truncateBenchmarkArticles(b *testing.B, db *database.DB) {
	b.Helper()

	if _, err := db.SQL.ExecContext(context.Background(), "TRUNCATE articles RESTART IDENTITY"); err != nil {
		b.Fatalf("truncate articles: %v", err)
	}
}
