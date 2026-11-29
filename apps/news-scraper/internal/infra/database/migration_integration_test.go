//go:build integration

package database_test

import (
	"context"
	"os"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/database"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/database/testdb"
	"github.com/philipnathan/market-intel/apps/news-scraper/migrations"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Main(m))
}

// TestMigrationsAndPoolSettings proves that the migrations create their objects
// in the app's schema, that goose recorded both versions there, that the pool
// limits from Options reach the driver, and that every down migration reverses
// its up migration.
func TestMigrationsAndPoolSettings(t *testing.T) {
	ctx := context.Background()

	db := openDatabase(t, ctx, database.Options{
		DSN:          testdb.DSN(),
		MaxOpenConns: 4,
		MaxIdleConns: 2,
	})

	if got := db.SQL.Stats().MaxOpenConnections; got != 4 {
		t.Fatalf("max open connections = %d, want 4", got)
	}

	assertTablesInSchema(t, ctx, db, "news", "sources", "articles", "goose_db_version")

	if version, err := goose.GetDBVersionContext(ctx, db.SQL); err != nil {
		t.Fatalf("read goose version: %v", err)
	} else if version != 2 {
		t.Fatalf("goose version = %d, want 2", version)
	}

	// If the test fails after this point, the cleanup still restores the schema
	// for the other tests of the package.
	t.Cleanup(func() {
		if err := goose.UpContext(context.Background(), db.SQL, "."); err != nil {
			t.Errorf("restore migrations: %v", err)
		}
	})

	if err := goose.DownToContext(ctx, db.SQL, ".", 0); err != nil {
		t.Fatalf("migrate down: %v", err)
	}

	assertTablesAbsent(t, ctx, db, "sources", "articles")

	if err := goose.UpContext(ctx, db.SQL, "."); err != nil {
		t.Fatalf("migrate up: %v", err)
	}

	assertTablesInSchema(t, ctx, db, "news", "sources", "articles")
}

func openDatabase(t *testing.T, ctx context.Context, opts database.Options) *database.DB {
	t.Helper()

	db, err := database.Open(ctx, opts, nil)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}

	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})

	goose.SetBaseFS(migrations.FS)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatalf("set goose dialect: %v", err)
	}

	return db
}

// tables returns the schema of every table among names that is visible to the
// application role.
func tables(t *testing.T, ctx context.Context, db *database.DB, names ...string) map[string]string {
	t.Helper()

	rows, err := db.SQL.QueryContext(ctx, `
		SELECT table_name, table_schema
		FROM information_schema.tables
		WHERE table_name = ANY($1)
		  AND table_schema NOT IN ('pg_catalog', 'information_schema')`,
		names,
	)
	if err != nil {
		t.Fatalf("query tables: %v", err)
	}
	defer func() { _ = rows.Close() }()

	found := make(map[string]string)

	for rows.Next() {
		var name, schema string
		if err := rows.Scan(&name, &schema); err != nil {
			t.Fatalf("scan table: %v", err)
		}
		found[name] = schema
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate tables: %v", err)
	}

	return found
}

func assertTablesInSchema(t *testing.T, ctx context.Context, db *database.DB, schema string, names ...string) {
	t.Helper()

	found := tables(t, ctx, db, names...)

	for _, name := range names {
		if got := found[name]; got != schema {
			t.Errorf("table %s is in schema %q, want %q", name, got, schema)
		}
	}
}

func assertTablesAbsent(t *testing.T, ctx context.Context, db *database.DB, names ...string) {
	t.Helper()

	found := tables(t, ctx, db, names...)

	for _, name := range names {
		if schema, ok := found[name]; ok {
			t.Errorf("table %s still exists in schema %q", name, schema)
		}
	}
}
