//go:build integration

// Package testdb gives the integration tests of one package a disposable
// PostgreSQL: it starts a container, provisions the role and schema the local
// compose instance has, applies the migrations and stops the container when the
// tests finish. Tests never touch the shared development database.
package testdb

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/rotisserie/eris"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/philipnathan/market-intel/apps/news-scraper/migrations"
)

const (
	image        = "postgres:18-alpine"
	databaseName = "market_intel"
	adminUser    = "postgres"
	adminPass    = "postgres"

	// The application role and password are the local development credentials
	// from the compose provisioning script, not secrets.
	appUser = "news_scraper"
	appPass = "news_scraper"

	startTimeout = 3 * time.Minute
	stopTimeout  = 30 * time.Second
)

// provisionStatements mirror the initialisation script the compose instance
// runs: the app connects as its own role and its unqualified objects, including
// goose's version table, stay inside the app's schema.
var provisionStatements = []string{
	`DO $$
	BEGIN
	    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'news_scraper') THEN
	        CREATE ROLE news_scraper LOGIN PASSWORD 'news_scraper';
	    END IF;
	END
	$$;`,
	`ALTER ROLE news_scraper SET search_path = news, public;`,
	`CREATE SCHEMA IF NOT EXISTS news AUTHORIZATION news_scraper;`,
}

// dsn is the connection string of the running container, set by Main.
var dsn string

// Main starts the database, runs the tests of the package and stops the
// container. Call it from TestMain:
//
//	func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }
func Main(m *testing.M) int {
	ctx, cancel := context.WithTimeout(context.Background(), startTimeout)
	defer cancel()

	db, err := start(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "integration database: %v\n", err)
		return 1
	}

	dsn = db.dsn

	code := m.Run()

	stopCtx, stopCancel := context.WithTimeout(context.Background(), stopTimeout)
	defer stopCancel()

	if err := db.container.Terminate(stopCtx); err != nil {
		fmt.Fprintf(os.Stderr, "integration database: terminate container: %v\n", err)
	}

	return code
}

// DSN returns the connection string of the running container as the
// application role. It is only set after Main started the database.
func DSN() string {
	return dsn
}

type database struct {
	container *postgres.PostgresContainer
	dsn       string
}

// start runs the container, provisions the role and schema, applies the
// migrations as the application role and returns the connection string.
func start(ctx context.Context) (_ *database, err error) {
	container, err := postgres.Run(ctx, image,
		postgres.WithDatabase(databaseName),
		postgres.WithUsername(adminUser),
		postgres.WithPassword(adminPass),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		return nil, eris.Wrap(err, "start postgres container")
	}

	defer func() {
		if err != nil {
			stopCtx, cancel := context.WithTimeout(context.Background(), stopTimeout)
			defer cancel()
			_ = container.Terminate(stopCtx)
		}
	}()

	if err := provision(ctx, container); err != nil {
		return nil, err
	}

	appDSN, err := appConnectionString(ctx, container)
	if err != nil {
		return nil, err
	}

	if err := migrate(ctx, appDSN); err != nil {
		return nil, err
	}

	return &database{container: container, dsn: appDSN}, nil
}

// provision creates the role, the schema and the role's search_path as the
// container's own superuser.
func provision(ctx context.Context, container *postgres.PostgresContainer) error {
	adminDSN, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return eris.Wrap(err, "read admin connection string")
	}

	admin, err := sql.Open("pgx", adminDSN)
	if err != nil {
		return eris.Wrap(err, "open admin connection")
	}
	defer func() { _ = admin.Close() }()

	if err := admin.PingContext(ctx); err != nil {
		return eris.Wrap(err, "ping admin connection")
	}

	for _, statement := range provisionStatements {
		if _, err := admin.ExecContext(ctx, statement); err != nil {
			return eris.Wrap(err, "provision role and schema")
		}
	}

	return nil
}

// appConnectionString builds the DSN the application would use in development,
// so the tests connect as the real role and prove the schema boundary.
func appConnectionString(ctx context.Context, container *postgres.PostgresContainer) (string, error) {
	host, err := container.Host(ctx)
	if err != nil {
		return "", eris.Wrap(err, "read container host")
	}

	port, err := container.MappedPort(ctx, "5432/tcp")
	if err != nil {
		return "", eris.Wrap(err, "read container port")
	}

	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable",
		appUser, appPass, host, port.Port(), databaseName), nil
}

// migrate applies the embedded migration files through the goose library, so
// the tests run exactly the SQL the goose command line runs.
func migrate(ctx context.Context, appDSN string) error {
	appDB, err := sql.Open("pgx", appDSN)
	if err != nil {
		return eris.Wrap(err, "open application connection")
	}
	defer func() { _ = appDB.Close() }()

	if err := appDB.PingContext(ctx); err != nil {
		return eris.Wrap(err, "ping application connection")
	}

	goose.SetBaseFS(migrations.FS)
	goose.SetLogger(goose.NopLogger())

	if err := goose.SetDialect("postgres"); err != nil {
		return eris.Wrap(err, "set goose dialect")
	}
	if err := goose.UpContext(ctx, appDB, "."); err != nil {
		return eris.Wrap(err, "apply migrations")
	}

	return nil
}
