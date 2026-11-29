package database

import (
	"context"
	"database/sql"
	"log/slog"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/rotisserie/eris"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const (
	connMaxLifetime = 30 * time.Minute
	connMaxIdleTime = 5 * time.Minute
	pingTimeout     = 5 * time.Second
)

// Options describes the settings the caller controls. Timeouts that do not
// depend on the deployment stay constants in this package.
type Options struct {
	DSN          string
	MaxOpenConns int
	MaxIdleConns int
}

// DB holds the one pool used by GORM and by raw SQL.
type DB struct {
	GORM *gorm.DB
	SQL  *sql.DB
}

// Open connects to PostgreSQL, applies the pool limits and pings once, so a
// wrong DSN fails at startup instead of during the first crawl.
func Open(ctx context.Context, opts Options, logger *slog.Logger) (*DB, error) {
	sqlDB, err := sql.Open("pgx", opts.DSN)
	if err != nil {
		return nil, eris.Wrap(err, "open database pool")
	}

	sqlDB.SetMaxOpenConns(opts.MaxOpenConns)
	sqlDB.SetMaxIdleConns(opts.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(connMaxLifetime)
	sqlDB.SetConnMaxIdleTime(connMaxIdleTime)

	// Ping here, before GORM is involved, so an unreachable database is one
	// error logged once by the caller instead of a GORM initialisation error
	// followed by the caller's own line.
	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()

	if err := sqlDB.PingContext(pingCtx); err != nil {
		_ = sqlDB.Close()
		return nil, eris.Wrap(err, "ping database")
	}

	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
		NowFunc:              func() time.Time { return time.Now().UTC() },
		Logger:               newGORMLogger(logger),
		DisableAutomaticPing: true,
	})
	if err != nil {
		_ = sqlDB.Close()
		return nil, eris.Wrap(err, "open gorm")
	}

	return &DB{GORM: gormDB, SQL: sqlDB}, nil
}

// Close releases the pool. GORM and raw SQL share it, so one close is enough.
func (d *DB) Close() error {
	if d == nil || d.SQL == nil {
		return nil
	}

	return d.SQL.Close()
}
