//go:build integration

package source_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/database"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/database/testdb"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/repository/source"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/crawler"
)

// The repository must satisfy the interface the crawl flow declares. The test
// package is the only place that sees both sides.
var _ crawler.SourceRepository = (*source.Repository)(nil)

func TestMain(m *testing.M) {
	os.Exit(testdb.Main(m))
}

func TestUpsertCreatesThenRefreshesMetadata(t *testing.T) {
	ctx := context.Background()
	repo := openRepository(t, ctx)

	const feedURL = "https://www.antaranews.com/rss/terkini.xml"

	created, err := repo.Upsert(ctx, domain.Source{
		Slug:     "antara",
		Name:     "ANTARA News",
		FeedURL:  feedURL,
		SiteURL:  "https://www.antaranews.com",
		Language: "id",
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("upsert new source: %v", err)
	}
	if created.ID == 0 {
		t.Fatal("upsert returned id 0")
	}
	if created.CreatedAt.IsZero() {
		t.Fatal("upsert returned a zero created_at")
	}

	fetchedAt := time.Now().UTC().Truncate(time.Microsecond)
	if err := repo.SaveFetchState(ctx, created.ID, `W/"v1"`, "Sat, 28 Nov 2026 09:00:00 GMT", fetchedAt); err != nil {
		t.Fatalf("save fetch state: %v", err)
	}

	refreshed, err := repo.Upsert(ctx, domain.Source{
		Slug:     "antara",
		Name:     "ANTARA",
		FeedURL:  feedURL,
		SiteURL:  "https://antaranews.com",
		Language: "id",
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("upsert existing source: %v", err)
	}
	if refreshed.ID != created.ID {
		t.Fatalf("upsert changed the id from %d to %d", created.ID, refreshed.ID)
	}

	stored, err := repo.GetByFeedURL(ctx, feedURL)
	if err != nil {
		t.Fatalf("get by feed url: %v", err)
	}
	if stored.Name != "ANTARA" || stored.SiteURL != "https://antaranews.com" {
		t.Fatalf("metadata = %q / %q, want the refreshed configuration", stored.Name, stored.SiteURL)
	}
	if stored.ETag != `W/"v1"` {
		t.Fatalf("etag = %q, want the stored header verbatim", stored.ETag)
	}
	if stored.LastModified != "Sat, 28 Nov 2026 09:00:00 GMT" {
		t.Fatalf("last_modified = %q, want the stored header verbatim", stored.LastModified)
	}
	if stored.LastFetchedAt == nil || !stored.LastFetchedAt.Equal(fetchedAt) {
		t.Fatalf("last_fetched_at = %v, want %v", stored.LastFetchedAt, fetchedAt)
	}
}

func TestGetByFeedURLReportsNotFound(t *testing.T) {
	ctx := context.Background()
	repo := openRepository(t, ctx)

	_, err := repo.GetByFeedURL(ctx, "https://example.com/missing.xml")
	if !eris.Is(err, domain.ErrNotFound) {
		t.Fatalf("error = %v, want domain.ErrNotFound", err)
	}
}

func TestListEnabledHidesDisabledSources(t *testing.T) {
	ctx := context.Background()
	repo := openRepository(t, ctx)

	sources := []domain.Source{
		{Slug: "gamma", Name: "Gamma", FeedURL: "https://gamma.example/rss", Language: "en", Enabled: true},
		{Slug: "beta", Name: "Beta", FeedURL: "https://beta.example/rss", Language: "en", Enabled: false},
		{Slug: "alpha", Name: "Alpha", FeedURL: "https://alpha.example/rss", Language: "id", Enabled: true},
	}
	for _, item := range sources {
		if _, err := repo.Upsert(ctx, item); err != nil {
			t.Fatalf("upsert %s: %v", item.Slug, err)
		}
	}

	enabled, err := repo.ListEnabled(ctx)
	if err != nil {
		t.Fatalf("list enabled: %v", err)
	}

	want := []string{"alpha", "gamma"}
	if len(enabled) != len(want) {
		t.Fatalf("enabled sources = %d, want %d", len(enabled), len(want))
	}
	for i, slug := range want {
		if enabled[i].Slug != slug {
			t.Fatalf("enabled[%d].slug = %q, want %q (ordered by slug)", i, enabled[i].Slug, slug)
		}
	}
}

func TestSaveFetchStateReportsMissingSource(t *testing.T) {
	ctx := context.Background()
	repo := openRepository(t, ctx)

	err := repo.SaveFetchState(ctx, 1, "etag", "last-modified", time.Now())
	if !eris.Is(err, domain.ErrNotFound) {
		t.Fatalf("error = %v, want domain.ErrNotFound", err)
	}
}

// openRepository returns a repository on a clean database: every test starts
// without the rows another test created.
func openRepository(t *testing.T, ctx context.Context) *source.Repository {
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

	return source.New(db.GORM)
}
