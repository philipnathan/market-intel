// Package log builds the application logger on top of log/slog and adds the
// one helper the error convention needs: logging an error and its stack once.
package log

import (
	"io"
	"log/slog"
	"time"

	"github.com/rotisserie/eris"
)

const (
	formatJSON = "json"
	formatText = "text"
)

// New returns a logger that writes to w with the given minimum level and
// format. The configuration is validated before this function is called, so an
// unknown value falls back to info level and JSON output instead of failing.
// Timestamps are always written in UTC and source locations stay disabled.
func New(level, format string, w io.Writer) *slog.Logger {
	opts := &slog.HandlerOptions{
		Level:       levelFrom(level),
		AddSource:   false,
		ReplaceAttr: replaceAttrUTC,
	}

	var handler slog.Handler
	if format == formatText {
		handler = slog.NewTextHandler(w, opts)
	} else {
		handler = slog.NewJSONHandler(w, opts)
	}

	return slog.New(handler)
}

// Bootstrap returns the logger used before the configuration has been read, for
// example when the config file itself cannot be loaded. It writes readable text
// to w because the real format and level are not known yet.
func Bootstrap(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{
		Level:       slog.LevelInfo,
		ReplaceAttr: replaceAttrUTC,
	}))
}

// Err logs err once at error level with its message in "error" and the eris
// stack in "error_stack", followed by the caller's attributes. A nil error logs
// only msg and the attributes. Callers must not log the same error again after
// passing it here.
func Err(logger *slog.Logger, msg string, err error, attrs ...slog.Attr) {
	ErrAt(logger, slog.LevelError, msg, err, attrs...)
}

// ErrAt is Err at the caller's level, so an expected failure can be a warning
// without duplicating the stack formatting. It understands the four standard
// levels and falls back to error for anything else.
func ErrAt(logger *slog.Logger, level slog.Level, msg string, err error, attrs ...slog.Attr) {
	args := make([]any, 0, len(attrs)+2)
	if err != nil {
		args = append(args,
			slog.String("error", err.Error()),
			slog.String("error_stack", eris.ToString(err, true)),
		)
	}
	for _, attr := range attrs {
		args = append(args, attr)
	}

	switch level {
	case slog.LevelDebug:
		logger.Debug(msg, args...)
	case slog.LevelInfo:
		logger.Info(msg, args...)
	case slog.LevelWarn:
		logger.Warn(msg, args...)
	default:
		logger.Error(msg, args...)
	}
}

// replaceAttrUTC writes the timestamp in UTC for every handler, including the
// bootstrap logger, so a log stream never mixes time zones.
func replaceAttrUTC(groups []string, attr slog.Attr) slog.Attr {
	if len(groups) == 0 && attr.Key == slog.TimeKey {
		if t, ok := attr.Value.Any().(time.Time); ok {
			return slog.Time(slog.TimeKey, t.UTC())
		}
	}
	return attr
}

func levelFrom(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
