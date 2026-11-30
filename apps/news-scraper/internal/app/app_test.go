package app_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/app"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/config"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/log"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/crawler"
)

// fakeCrawler stands in for the crawl flow so the app test needs no database.
type fakeCrawler struct {
	summary crawler.CrawlSummary
	err     error
	calls   int
}

func (f *fakeCrawler) CrawlAll(_ context.Context) (crawler.CrawlSummary, error) {
	f.calls++

	return f.summary, f.err
}

func TestRunLogsTheSummaryAndStops(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New("info", "json", &buf)

	crawl := &fakeCrawler{
		summary: crawler.CrawlSummary{
			Sources: 2,
			Counts:  crawler.Counts{Found: 4, Inserted: 3},
		},
	}

	if err := app.New(config.Default(), logger, crawl).Run(context.Background()); err != nil {
		t.Fatalf("Run() returned error: %v", err)
	}

	if crawl.calls != 1 {
		t.Fatalf("crawl calls = %d, want 1", crawl.calls)
	}

	out := buf.String()
	for _, want := range []string{
		"news scraper starting",
		"crawl finished",
		`"sources":2`,
		`"inserted":3`,
		"news scraper stopping",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output %q does not contain %q", out, want)
		}
	}
}

func TestRunTreatsACancelledCrawlAsACleanStop(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New("info", "json", &buf)

	crawl := &fakeCrawler{err: fmt.Errorf("crawl: %w", context.Canceled)}

	if err := app.New(config.Default(), logger, crawl).Run(context.Background()); err != nil {
		t.Fatalf("Run() returned error: %v", err)
	}

	out := buf.String()
	for _, want := range []string{"news scraper starting", "news scraper stopping"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output %q does not contain %q", out, want)
		}
	}
	if strings.Contains(out, "crawl finished") {
		t.Fatalf("cancelled crawl logged a summary: %q", out)
	}
}

func TestRunReturnsACrawlError(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New("info", "json", &buf)

	boom := errors.New("crawl failed")
	crawl := &fakeCrawler{err: boom}

	err := app.New(config.Default(), logger, crawl).Run(context.Background())
	if !errors.Is(err, boom) {
		t.Fatalf("Run() error = %v, want the crawl error", err)
	}

	out := buf.String()
	if !strings.Contains(out, "news scraper starting") {
		t.Fatalf("output %q does not contain the start line", out)
	}
	if strings.Contains(out, "crawl finished") {
		t.Fatalf("failed crawl logged a summary: %q", out)
	}
}
