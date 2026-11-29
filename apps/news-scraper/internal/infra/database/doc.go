// Package database owns the PostgreSQL connection pool that GORM and raw SQL
// share. It is opened once at startup, closed when the process stops, and its
// handles are passed to the repositories.
package database
