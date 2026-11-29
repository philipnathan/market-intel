package database

import (
	"context"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"
)

func TestOpenFailsOnUnreachableDatabase(t *testing.T) {
	dsn := unreachableDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	db, err := Open(ctx, Options{DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1}, slog.New(slog.DiscardHandler))
	if err == nil {
		_ = db.Close()
		t.Fatal("Open() returned nil error for an unreachable database")
	}
	if !strings.Contains(err.Error(), "database") {
		t.Fatalf("error = %q, want a message about the database", err)
	}
}

// unreachableDSN reserves a local port, releases it and returns a DSN for it,
// so the connection is refused quickly instead of waiting for a timeout.
func unreachableDSN(t *testing.T) string {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen on a free port: %v", err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}

	return "postgres://user:pass@" + addr + "/news?sslmode=disable"
}
