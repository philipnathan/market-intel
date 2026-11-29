package database

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const slowQueryThreshold = 200 * time.Millisecond

// gormLogger writes GORM's messages through slog, so queries and errors share
// the application log sink instead of GORM's own stdout writer.
type gormLogger struct {
	logger *slog.Logger
	level  logger.LogLevel
}

// newGORMLogger returns a logger that accepts every GORM message; the slog
// handler decides what is actually written for the configured level.
func newGORMLogger(log *slog.Logger) *gormLogger {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}

	return &gormLogger{logger: log, level: logger.Info}
}

// LogMode returns a copy with a different GORM level, as the interface requires.
func (l *gormLogger) LogMode(level logger.LogLevel) logger.Interface {
	clone := *l
	clone.level = level

	return &clone
}

func (l *gormLogger) Info(ctx context.Context, msg string, args ...any) {
	if l.level < logger.Info {
		return
	}
	l.logger.Log(ctx, slog.LevelDebug, fmt.Sprintf(msg, args...))
}

func (l *gormLogger) Warn(ctx context.Context, msg string, args ...any) {
	if l.level < logger.Warn {
		return
	}
	l.logger.Log(ctx, slog.LevelWarn, fmt.Sprintf(msg, args...))
}

func (l *gormLogger) Error(ctx context.Context, msg string, args ...any) {
	if l.level < logger.Error {
		return
	}
	l.logger.Log(ctx, slog.LevelError, fmt.Sprintf(msg, args...))
}

// Trace records one query: failures at error level, slow queries at warn level
// and the rest at debug level. A record-not-found is a normal lookup result,
// not a query failure.
func (l *gormLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	if l.level <= logger.Silent {
		return
	}

	sql, rows := fc()
	elapsed := time.Since(begin)
	attrs := []slog.Attr{
		slog.String("sql", sql),
		slog.Int64("rows", rows),
		slog.Duration("elapsed", elapsed),
	}

	switch {
	case err != nil && !errors.Is(err, gorm.ErrRecordNotFound):
		if l.level >= logger.Error {
			l.logger.LogAttrs(ctx, slog.LevelError, "gorm query failed",
				append(attrs, slog.String("error", err.Error()))...)
		}
	case elapsed > slowQueryThreshold:
		if l.level >= logger.Warn {
			l.logger.LogAttrs(ctx, slog.LevelWarn, "slow gorm query", attrs...)
		}
	default:
		if l.level >= logger.Info {
			l.logger.LogAttrs(ctx, slog.LevelDebug, "gorm query", attrs...)
		}
	}
}
