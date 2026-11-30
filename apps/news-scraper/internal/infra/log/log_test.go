package log_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/log"
)

func decodeEntry(t *testing.T, line string) map[string]any {
	t.Helper()

	var entry map[string]any
	if err := json.Unmarshal([]byte(line), &entry); err != nil {
		t.Fatalf("decode log line %q: %v", line, err)
	}
	return entry
}

func TestNewJSON(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New("info", "json", &buf)

	logger.Info("hello", "feed", "example")

	entry := decodeEntry(t, buf.String())
	if got := entry["msg"]; got != "hello" {
		t.Fatalf("msg = %v, want hello", got)
	}
	if got := entry["level"]; got != "INFO" {
		t.Fatalf("level = %v, want INFO", got)
	}
	if got := entry["feed"]; got != "example" {
		t.Fatalf("feed = %v, want example", got)
	}
	if _, ok := entry["source"]; ok {
		t.Fatal("log entry has a source field, want AddSource disabled")
	}
}

func TestNewText(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New("info", "text", &buf)

	logger.Info("hello", "feed", "example")

	out := buf.String()
	for _, want := range []string{"level=INFO", "msg=hello", "feed=example"} {
		if !strings.Contains(out, want) {
			t.Fatalf("text output %q does not contain %q", out, want)
		}
	}
}

func TestLevelFiltering(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New("warn", "json", &buf)

	logger.Info("hidden")
	logger.Warn("shown")

	out := buf.String()
	if strings.Contains(out, "hidden") {
		t.Fatalf("info line was written at warn level: %q", out)
	}
	if !strings.Contains(out, "shown") {
		t.Fatalf("warn line was not written: %q", out)
	}
}

func TestTimestampsAreUTC(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New("info", "json", &buf)

	logger.Info("hello")

	entry := decodeEntry(t, buf.String())
	raw, ok := entry["time"].(string)
	if !ok {
		t.Fatalf("time field = %v, want a string", entry["time"])
	}
	if !strings.HasSuffix(raw, "Z") {
		t.Fatalf("time %q does not end with Z", raw)
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t.Fatalf("parse time %q: %v", raw, err)
	}
	if parsed.Location() != time.UTC {
		t.Fatalf("time location = %v, want UTC", parsed.Location())
	}
}

func TestErr(t *testing.T) {
	t.Run("eris error keeps message and stack", func(t *testing.T) {
		var buf bytes.Buffer
		logger := log.New("info", "json", &buf)
		base := eris.New("boom")
		wrapped := eris.Wrap(eris.Wrap(base, "outer"), "middle")

		log.Err(logger, "crawl failed", wrapped, slog.String("feed", "example"))

		entry := decodeEntry(t, buf.String())
		if got := entry["level"]; got != "ERROR" {
			t.Fatalf("level = %v, want ERROR", got)
		}
		if got, want := entry["error"], "middle: outer: boom"; got != want {
			t.Fatalf("error = %v, want %s", got, want)
		}
		stack, ok := entry["error_stack"].(string)
		if !ok || stack == "" {
			t.Fatalf("error_stack = %v, want a non-empty string", entry["error_stack"])
		}
		if !strings.Contains(stack, "boom") || !strings.Contains(stack, "log_test.go") {
			t.Fatalf("error_stack %q does not contain the message and the call site", stack)
		}
		if got := entry["feed"]; got != "example" {
			t.Fatalf("feed = %v, want example", got)
		}
	})

	t.Run("plain error has no stack", func(t *testing.T) {
		var buf bytes.Buffer
		logger := log.New("info", "json", &buf)

		log.Err(logger, "failed", errors.New("plain failure"))

		entry := decodeEntry(t, buf.String())
		if got := entry["error"]; got != "plain failure" {
			t.Fatalf("error = %v, want plain failure", got)
		}
		stack, ok := entry["error_stack"].(string)
		if !ok || !strings.Contains(stack, "plain failure") {
			t.Fatalf("error_stack = %v, want the plain error message", entry["error_stack"])
		}
	})

	t.Run("nil error has no error fields", func(t *testing.T) {
		var buf bytes.Buffer
		logger := log.New("info", "json", &buf)

		log.Err(logger, "failed", nil, slog.String("feed", "example"))

		entry := decodeEntry(t, buf.String())
		if _, ok := entry["error"]; ok {
			t.Fatal("nil error wrote an error field")
		}
		if _, ok := entry["error_stack"]; ok {
			t.Fatal("nil error wrote an error_stack field")
		}
		if got := entry["feed"]; got != "example" {
			t.Fatalf("feed = %v, want example", got)
		}
	})
}

func TestErrAt(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New("info", "json", &buf)

	log.ErrAt(
		logger,
		slog.LevelWarn,
		"skip article",
		eris.Wrap(eris.New("no content"), "extract"),
		slog.String("url", "https://example.com/a"),
	)

	entry := decodeEntry(t, buf.String())
	if got := entry["level"]; got != "WARN" {
		t.Fatalf("level = %v, want WARN", got)
	}
	if got, want := entry["error"], "extract: no content"; got != want {
		t.Fatalf("error = %v, want %s", got, want)
	}
	stack, ok := entry["error_stack"].(string)
	if !ok || stack == "" {
		t.Fatalf("error_stack = %v, want a non-empty string", entry["error_stack"])
	}
	if got := entry["url"]; got != "https://example.com/a" {
		t.Fatalf("url = %v, want the attribute", got)
	}
}

func TestBootstrap(t *testing.T) {
	var buf bytes.Buffer
	logger := log.Bootstrap(&buf)

	logger.Info("config failed")

	out := buf.String()
	for _, want := range []string{"level=INFO", "msg=\"config failed\""} {
		if !strings.Contains(out, want) {
			t.Fatalf("bootstrap output %q does not contain %q", out, want)
		}
	}
	if timeField := strings.Fields(out)[0]; !strings.HasSuffix(timeField, "Z") {
		t.Fatalf("bootstrap time %q is not in UTC", timeField)
	}
}

func TestErisIsAfterWrapping(t *testing.T) {
	sentinel := eris.New("sentinel")
	wrapped := eris.Wrap(eris.Wrap(sentinel, "first"), "second")

	if !eris.Is(wrapped, sentinel) {
		t.Fatal("wrapped sentinel does not match with eris.Is")
	}
	if eris.Is(wrapped, eris.New("other")) {
		t.Fatal("unrelated error matched with eris.Is")
	}
}
