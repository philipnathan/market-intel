package article

import (
	"testing"
	"time"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

func TestInsertStatementBindsEveryValueAsAParameter(t *testing.T) {
	published := time.Date(2026, 11, 28, 9, 30, 0, 0, time.FixedZone("WIB", 7*60*60))
	category := "politics"

	batch := []domain.Article{
		{
			SourceID:     1,
			GUID:         "guid-1",
			URL:          "https://example.com/a?utm_source=feed",
			CanonicalURL: "https://example.com/a",
			Title:        "First",
			Author:       "Alice",
			Language:     "en",
			Summary:      "summary",
			Content:      "content",
			PublishedAt:  &published,
		},
		{
			SourceID:     1,
			URL:          "https://example.com/b",
			CanonicalURL: "https://example.com/b",
			Title:        "Second",
			Language:     "id",
			Category:     &category,
		},
	}

	want := "INSERT INTO articles (" + insertColumnNames + ") VALUES " +
		"($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12), " +
		"($13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24) " +
		"ON CONFLICT (source_id, canonical_url) DO NOTHING"

	query, args := insertStatement(batch)

	if query != want {
		t.Fatalf("query =\n%s\nwant\n%s", query, want)
	}
	if len(args) != 2*len(insertColumns) {
		t.Fatalf("len(args) = %d, want %d", len(args), 2*len(insertColumns))
	}

	if got := args[9].(time.Time); !got.Equal(published) || got.Location() != time.UTC {
		t.Fatalf("published_at = %v (%v), want UTC %v", got, got.Location(), published.UTC())
	}
	if args[10] != nil {
		t.Fatalf("category = %v, want nil (SQL NULL)", args[10])
	}
	if args[11] != nil {
		t.Fatalf("categorized_at = %v, want nil (SQL NULL)", args[11])
	}
	if got := args[22]; got != category {
		t.Fatalf("category = %v, want %q", got, category)
	}
	if got := args[3]; got != batch[0].CanonicalURL {
		t.Fatalf("canonical_url = %v, want %q", got, batch[0].CanonicalURL)
	}
}
