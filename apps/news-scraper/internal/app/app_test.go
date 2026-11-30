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
)

// fakeScheduler stands in for the periodic crawl loop so the app test needs no
// timers or database.
type fakeScheduler struct {
	runs int
	run  func(context.Context) error
}

func (f *fakeScheduler) Run(ctx context.Context) error {
	f.runs++

	if f.run != nil {
		return f.run(ctx)
	}

	return nil
}

func TestRunStartsAndStopsTheScheduler(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New("info", "json", &buf)
	sched := &fakeScheduler{}

	if err := app.New(config.Default(), logger, sched).Run(context.Background()); err != nil {
		t.Fatalf("Run() returned error: %v", err)
	}

	if sched.runs != 1 {
		t.Fatalf("scheduler runs = %d, want 1", sched.runs)
	}

	out := buf.String()
	for _, want := range []string{
		"news scraper starting",
		`"env":"development"`,
		`"interval"`,
		"news scraper stopping",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output %q does not contain %q", out, want)
		}
	}
	if strings.Contains(out, "crawl finished") {
		t.Fatalf("app logged a crawl summary; the reporter owns it: %q", out)
	}
}

func TestRunTreatsACancelledSchedulerAsACleanStop(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New("info", "json", &buf)

	sched := &fakeScheduler{run: func(context.Context) error {
		return fmt.Errorf("scheduler: %w", context.Canceled)
	}}

	if err := app.New(config.Default(), logger, sched).Run(context.Background()); err != nil {
		t.Fatalf("Run() returned error: %v", err)
	}

	out := buf.String()
	for _, want := range []string{"news scraper starting", "news scraper stopping"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output %q does not contain %q", out, want)
		}
	}
}

func TestRunReturnsASchedulerError(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New("info", "json", &buf)

	boom := errors.New("scheduler failed")
	sched := &fakeScheduler{run: func(context.Context) error { return boom }}

	err := app.New(config.Default(), logger, sched).Run(context.Background())
	if !errors.Is(err, boom) {
		t.Fatalf("Run() error = %v, want the scheduler error", err)
	}

	if !strings.Contains(buf.String(), "news scraper starting") {
		t.Fatalf("output %q does not contain the start line", buf.String())
	}
}
