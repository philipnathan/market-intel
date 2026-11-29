package database

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func newTestGORMLogger(t *testing.T) (*gormLogger, *bytes.Buffer) {
	t.Helper()

	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	return newGORMLogger(log), &buf
}

func decodeLine(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()

	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("decode log line %q: %v", buf.String(), err)
	}

	return line
}

func TestGORMLoggerTrace(t *testing.T) {
	tests := []struct {
		name      string
		begin     time.Time
		err       error
		wantLevel string
		wantMsg   string
	}{
		{
			name:      "normal query",
			begin:     time.Now(),
			wantLevel: "DEBUG",
			wantMsg:   "gorm query",
		},
		{
			name:      "slow query",
			begin:     time.Now().Add(-time.Second),
			wantLevel: "WARN",
			wantMsg:   "slow gorm query",
		},
		{
			name:      "failed query",
			begin:     time.Now(),
			err:       errors.New("boom"),
			wantLevel: "ERROR",
			wantMsg:   "gorm query failed",
		},
		{
			name:      "record not found is not a failure",
			begin:     time.Now(),
			err:       gorm.ErrRecordNotFound,
			wantLevel: "DEBUG",
			wantMsg:   "gorm query",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gl, buf := newTestGORMLogger(t)
			gl.Trace(context.Background(), tt.begin, func() (string, int64) { return "SELECT 1", 1 }, tt.err)

			line := decodeLine(t, buf)
			if got := line["level"]; got != tt.wantLevel {
				t.Errorf("level = %v, want %s", got, tt.wantLevel)
			}
			if got := line["msg"]; got != tt.wantMsg {
				t.Errorf("msg = %v, want %s", got, tt.wantMsg)
			}
			if got := line["sql"]; got != "SELECT 1" {
				t.Errorf("sql = %v, want SELECT 1", got)
			}
			if got := line["rows"]; got != float64(1) {
				t.Errorf("rows = %v, want 1", got)
			}
			if _, ok := line["elapsed"]; !ok {
				t.Error("elapsed field is missing")
			}
			if tt.err != nil && !errors.Is(tt.err, gorm.ErrRecordNotFound) {
				if got := line["error"]; got != "boom" {
					t.Errorf("error = %v, want boom", got)
				}
			}
		})
	}
}

func TestGORMLoggerMethodsUseSlogLevels(t *testing.T) {
	tests := []struct {
		name      string
		call      func(*gormLogger)
		wantLevel string
		wantMsg   string
	}{
		{
			name:      "info",
			call:      func(l *gormLogger) { l.Info(context.Background(), "value %d", 1) },
			wantLevel: "DEBUG",
			wantMsg:   "value 1",
		},
		{
			name:      "warn",
			call:      func(l *gormLogger) { l.Warn(context.Background(), "value %s", "x") },
			wantLevel: "WARN",
			wantMsg:   "value x",
		},
		{
			name:      "error",
			call:      func(l *gormLogger) { l.Error(context.Background(), "value %t", true) },
			wantLevel: "ERROR",
			wantMsg:   "value true",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gl, buf := newTestGORMLogger(t)
			tt.call(gl)

			line := decodeLine(t, buf)
			if got := line["level"]; got != tt.wantLevel {
				t.Errorf("level = %v, want %s", got, tt.wantLevel)
			}
			if got := line["msg"]; got != tt.wantMsg {
				t.Errorf("msg = %v, want %s", got, tt.wantMsg)
			}
		})
	}
}

func TestGORMLoggerSilentWritesNothing(t *testing.T) {
	gl, buf := newTestGORMLogger(t)
	silent := gl.LogMode(logger.Silent)

	silent.Info(context.Background(), "hidden")
	silent.Trace(context.Background(), time.Now(), func() (string, int64) { return "SELECT 1", 0 }, nil)

	if buf.Len() != 0 {
		t.Fatalf("silent logger wrote %q", buf.String())
	}
}
