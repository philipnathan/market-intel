package app_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/app"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/config"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/log"
)

func TestRunStopsOnCancelledContext(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New("info", "json", &buf)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := app.New(config.Default(), logger).Run(ctx); err != nil {
		t.Fatalf("Run() returned error: %v", err)
	}

	out := buf.String()
	if !strings.Contains(out, "news scraper starting") {
		t.Fatalf("output does not contain the start line: %q", out)
	}
	if !strings.Contains(out, "news scraper stopping") {
		t.Fatalf("output does not contain the stop line: %q", out)
	}
	if got := strings.Count(out, "\n"); got != 2 {
		t.Fatalf("wrote %d log lines, want exactly 2", got)
	}
}
