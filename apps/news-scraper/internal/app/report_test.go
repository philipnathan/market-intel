package app

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/log"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/crawler"
)

func TestReporterCrawlFinishedWritesTheSummary(t *testing.T) {
	var buf bytes.Buffer
	report := newReporter(log.New("info", "json", &buf))

	report.CrawlFinished(crawler.CrawlSummary{
		Sources:          2,
		UnchangedSources: 1,
		FailedSources:    0,
		Counts:           crawler.Counts{Found: 4, Extracted: 3, Inserted: 3},
		Duration:         2 * time.Second,
	})

	out := buf.String()
	for _, want := range []string{
		"crawl finished",
		`"sources":2`,
		`"unchanged_sources":1`,
		`"found":4`,
		`"inserted":3`,
		`"duration"`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output %q does not contain %q", out, want)
		}
	}
}

func TestReporterSchedulerEventsUseTheRightLevels(t *testing.T) {
	var buf bytes.Buffer
	report := newReporter(log.New("info", "json", &buf))

	report.CrawlStarted()
	report.CrawlSkipped(3 * time.Second)
	report.ShutdownTimedOut(time.Second)

	out := buf.String()
	for _, want := range []string{
		`scheduled crawl started`,
		"scheduled crawl skipped",
		`"running_for"`,
		"shutdown timed out",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output %q does not contain %q", out, want)
		}
	}

	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 {
		t.Fatalf("log lines = %d, want 3: %q", len(lines), out)
	}
	if !strings.Contains(lines[0], `"level":"INFO"`) {
		t.Fatalf("start line level = %q, want INFO", lines[0])
	}
	if !strings.Contains(lines[1], `"level":"INFO"`) {
		t.Fatalf("skip line level = %q, want INFO", lines[1])
	}
	if !strings.Contains(lines[2], `"level":"WARN"`) {
		t.Fatalf("timeout line level = %q, want WARN", lines[2])
	}
}

func TestReporterCrawlFailedLogsOnceWithStack(t *testing.T) {
	var buf bytes.Buffer
	report := newReporter(log.New("info", "json", &buf))

	report.CrawlFailed(errors.New("list enabled sources"))

	out := buf.String()
	if got := strings.Count(out, "scheduled crawl failed"); got != 1 {
		t.Fatalf("failure lines = %d, want 1: %q", got, out)
	}
	for _, want := range []string{
		`"level":"ERROR"`,
		`"error":"list enabled sources"`,
		`"error_stack"`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output %q does not contain %q", out, want)
		}
	}
}

func TestReporterCrawlFailedHandlesANilError(t *testing.T) {
	var buf bytes.Buffer
	report := newReporter(log.New("info", "json", &buf))

	report.CrawlFailed(nil)

	out := buf.String()
	if !strings.Contains(out, "scheduled crawl failed") {
		t.Fatalf("output %q does not contain the failure line", out)
	}
	if strings.Contains(out, `"error"`) || strings.Contains(out, `"error_stack"`) {
		t.Fatalf("nil error wrote error fields: %q", out)
	}
}
