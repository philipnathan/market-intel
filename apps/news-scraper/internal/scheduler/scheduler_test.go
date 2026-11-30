package scheduler_test

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/scheduler"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/service/crawler"
)

// fakeCrawler lets each test decide what one crawl does.
type fakeCrawler struct {
	run func(context.Context) (crawler.CrawlSummary, error)
}

func (f fakeCrawler) CrawlAll(ctx context.Context) (crawler.CrawlSummary, error) {
	return f.run(ctx)
}

// fakeReporter records every scheduler event and signals it on a buffered
// channel, so a test can wait for an event without reading logs or sleeping.
type fakeReporter struct {
	mu       sync.Mutex
	started  int
	skipped  []time.Duration
	finished []crawler.CrawlSummary
	failures []error
	timeouts []time.Duration

	startedCh  chan struct{}
	skippedCh  chan time.Duration
	finishedCh chan crawler.CrawlSummary
	failedCh   chan error
	timeoutCh  chan time.Duration
}

const reporterBuffer = 16

func newFakeReporter() *fakeReporter {
	return &fakeReporter{
		startedCh:  make(chan struct{}, reporterBuffer),
		skippedCh:  make(chan time.Duration, reporterBuffer),
		finishedCh: make(chan crawler.CrawlSummary, reporterBuffer),
		failedCh:   make(chan error, reporterBuffer),
		timeoutCh:  make(chan time.Duration, reporterBuffer),
	}
}

func (r *fakeReporter) CrawlStarted() {
	r.mu.Lock()
	r.started++
	r.mu.Unlock()

	r.startedCh <- struct{}{}
}

func (r *fakeReporter) CrawlSkipped(runningFor time.Duration) {
	r.mu.Lock()
	r.skipped = append(r.skipped, runningFor)
	r.mu.Unlock()

	r.skippedCh <- runningFor
}

func (r *fakeReporter) CrawlFinished(summary crawler.CrawlSummary) {
	r.mu.Lock()
	r.finished = append(r.finished, summary)
	r.mu.Unlock()

	r.finishedCh <- summary
}

func (r *fakeReporter) CrawlFailed(err error) {
	r.mu.Lock()
	r.failures = append(r.failures, err)
	r.mu.Unlock()

	r.failedCh <- err
}

func (r *fakeReporter) ShutdownTimedOut(runningFor time.Duration) {
	r.mu.Lock()
	r.timeouts = append(r.timeouts, runningFor)
	r.mu.Unlock()

	r.timeoutCh <- runningFor
}

type reporterCounts struct {
	started  int
	skipped  int
	finished int
	failed   int
	timeouts int
}

func (r *fakeReporter) counts() reporterCounts {
	r.mu.Lock()
	defer r.mu.Unlock()

	return reporterCounts{
		started:  r.started,
		skipped:  len(r.skipped),
		finished: len(r.finished),
		failed:   len(r.failures),
		timeouts: len(r.timeouts),
	}
}

// startScheduler runs s in a goroutine and returns a stop function that cancels
// the context and waits for Run to return. Cleanup calls it as a safety net, so
// a failing assertion cannot leave the scheduler goroutine behind.
func startScheduler(t *testing.T, s *scheduler.Scheduler) func() {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)

	go func() {
		done <- s.Run(ctx)
	}()

	var once sync.Once

	stop := func() {
		once.Do(func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("Run() returned error: %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Error("Run() did not return after cancellation")
			}
		})
	}

	t.Cleanup(stop)

	return stop
}

// waitFor waits for one event. The timeout is a failure guard, not a wait for
// the behavior under test.
func waitFor[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()

	select {
	case value := <-ch:
		return value
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s", what)

		var zero T
		return zero
	}
}

func TestRunCrawlsImmediatelyAndThenOnTicks(t *testing.T) {
	summary := crawler.CrawlSummary{
		Sources: 2,
		Counts:  crawler.Counts{Found: 4, Inserted: 3},
	}

	var calls atomic.Int32

	crawl := fakeCrawler{run: func(context.Context) (crawler.CrawlSummary, error) {
		calls.Add(1)
		return summary, nil
	}}
	reporter := newFakeReporter()
	ticks := make(chan time.Time)

	stop := startScheduler(t, scheduler.New(scheduler.Options{
		Interval:        time.Hour,
		ShutdownTimeout: time.Second,
		Crawler:         crawl,
		Reporter:        reporter,
		Ticks:           ticks,
	}))

	waitFor(t, reporter.startedCh, "the first crawl to start")
	if got := waitFor(t, reporter.finishedCh, "the first crawl to finish"); !reflect.DeepEqual(got, summary) {
		t.Fatalf("first summary = %+v, want %+v", got, summary)
	}

	ticks <- time.Now()

	waitFor(t, reporter.startedCh, "the second crawl to start")
	if got := waitFor(t, reporter.finishedCh, "the second crawl to finish"); !reflect.DeepEqual(got, summary) {
		t.Fatalf("second summary = %+v, want %+v", got, summary)
	}

	stop()

	if got := calls.Load(); got != 2 {
		t.Fatalf("crawler calls = %d, want 2", got)
	}
	if got := reporter.counts(); got != (reporterCounts{started: 2, finished: 2}) {
		t.Fatalf("reporter counts = %+v, want two clean runs", got)
	}
}

func TestRunSkipsATickWhileACrawlRuns(t *testing.T) {
	release := make(chan struct{})
	crawlStarted := make(chan struct{}, 2)

	var calls, active, peak atomic.Int32

	crawl := fakeCrawler{run: func(ctx context.Context) (crawler.CrawlSummary, error) {
		calls.Add(1)
		running := active.Add(1)
		defer active.Add(-1)

		for {
			observed := peak.Load()
			if running <= observed || peak.CompareAndSwap(observed, running) {
				break
			}
		}

		crawlStarted <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
			return crawler.CrawlSummary{}, ctx.Err()
		}

		return crawler.CrawlSummary{Sources: 1}, nil
	}}
	reporter := newFakeReporter()
	ticks := make(chan time.Time)

	stop := startScheduler(t, scheduler.New(scheduler.Options{
		Interval:        time.Hour,
		ShutdownTimeout: time.Second,
		Crawler:         crawl,
		Reporter:        reporter,
		Ticks:           ticks,
	}))

	waitFor(t, crawlStarted, "the first crawl to block")

	ticks <- time.Now()
	if elapsed := waitFor(t, reporter.skippedCh, "the first skipped tick"); elapsed < 0 {
		t.Fatalf("skipped duration = %s, want it not negative", elapsed)
	}

	ticks <- time.Now()
	if elapsed := waitFor(t, reporter.skippedCh, "the second skipped tick"); elapsed < 0 {
		t.Fatalf("skipped duration = %s, want it not negative", elapsed)
	}

	if got := calls.Load(); got != 1 {
		t.Fatalf("crawler calls during the run = %d, want 1", got)
	}
	if got := reporter.counts().finished; got != 0 {
		t.Fatalf("finished events during the run = %d, want 0", got)
	}

	close(release)
	waitFor(t, reporter.finishedCh, "the first crawl to finish")

	if got := calls.Load(); got != 1 {
		t.Fatalf("crawler calls after the first result = %d, want 1; a skipped tick must not be queued", got)
	}

	ticks <- time.Now()
	waitFor(t, crawlStarted, "the second crawl to start")
	waitFor(t, reporter.finishedCh, "the second crawl to finish")

	stop()

	if got := calls.Load(); got != 2 {
		t.Fatalf("crawler calls = %d, want 2", got)
	}
	if got := peak.Load(); got != 1 {
		t.Fatalf("concurrency peak = %d, want 1", got)
	}
	if got := reporter.counts(); got != (reporterCounts{started: 2, skipped: 2, finished: 2}) {
		t.Fatalf("reporter counts = %+v, want two runs and two skips", got)
	}
}

func TestRunReportsACrawlFailureAndKeepsGoing(t *testing.T) {
	boom := errors.New("list enabled sources")

	var calls atomic.Int32

	crawl := fakeCrawler{run: func(context.Context) (crawler.CrawlSummary, error) {
		if calls.Add(1) == 1 {
			return crawler.CrawlSummary{}, boom
		}

		return crawler.CrawlSummary{Sources: 1}, nil
	}}
	reporter := newFakeReporter()
	ticks := make(chan time.Time)

	stop := startScheduler(t, scheduler.New(scheduler.Options{
		Interval:        time.Hour,
		ShutdownTimeout: time.Second,
		Crawler:         crawl,
		Reporter:        reporter,
		Ticks:           ticks,
	}))

	waitFor(t, reporter.startedCh, "the first crawl to start")
	if err := waitFor(t, reporter.failedCh, "the first crawl to fail"); !errors.Is(err, boom) {
		t.Fatalf("failure = %v, want %v", err, boom)
	}

	ticks <- time.Now()

	waitFor(t, reporter.startedCh, "the second crawl to start")
	waitFor(t, reporter.finishedCh, "the second crawl to finish")

	stop()

	if got := calls.Load(); got != 2 {
		t.Fatalf("crawler calls = %d, want 2", got)
	}
	if got := reporter.counts(); got != (reporterCounts{started: 2, finished: 1, failed: 1}) {
		t.Fatalf("reporter counts = %+v, want one failure and one clean run", got)
	}
}

func TestRunReturnsWhenCancelledWhileIdle(t *testing.T) {
	var calls atomic.Int32

	crawl := fakeCrawler{run: func(context.Context) (crawler.CrawlSummary, error) {
		calls.Add(1)
		return crawler.CrawlSummary{}, nil
	}}
	reporter := newFakeReporter()

	stop := startScheduler(t, scheduler.New(scheduler.Options{
		Interval:        time.Hour,
		ShutdownTimeout: time.Second,
		Crawler:         crawl,
		Reporter:        reporter,
		Ticks:           make(chan time.Time),
	}))

	waitFor(t, reporter.finishedCh, "the first crawl to finish")

	stop()

	if got := calls.Load(); got != 1 {
		t.Fatalf("crawler calls = %d, want 1", got)
	}
	if got := reporter.counts(); got != (reporterCounts{started: 1, finished: 1}) {
		t.Fatalf("reporter counts = %+v, want one clean run", got)
	}
}

func TestRunStartsNothingWithACancelledContext(t *testing.T) {
	var calls atomic.Int32

	crawl := fakeCrawler{run: func(context.Context) (crawler.CrawlSummary, error) {
		calls.Add(1)
		return crawler.CrawlSummary{}, nil
	}}
	reporter := newFakeReporter()

	s := scheduler.New(scheduler.Options{
		Interval:        time.Hour,
		ShutdownTimeout: time.Second,
		Crawler:         crawl,
		Reporter:        reporter,
		Ticks:           make(chan time.Time),
	})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := s.Run(ctx); err != nil {
		t.Fatalf("Run() returned error: %v", err)
	}

	if got := calls.Load(); got != 0 {
		t.Fatalf("crawler calls = %d, want 0", got)
	}
	if got := reporter.counts(); got != (reporterCounts{}) {
		t.Fatalf("reporter counts = %+v, want no events", got)
	}
}

func TestRunCancellationDuringACrawlIsACleanStop(t *testing.T) {
	crawlStarted := make(chan struct{}, 1)
	crawlDone := make(chan struct{}, 1)

	crawl := fakeCrawler{run: func(ctx context.Context) (crawler.CrawlSummary, error) {
		crawlStarted <- struct{}{}
		<-ctx.Done()
		crawlDone <- struct{}{}

		return crawler.CrawlSummary{}, ctx.Err()
	}}
	reporter := newFakeReporter()

	stop := startScheduler(t, scheduler.New(scheduler.Options{
		Interval:        time.Hour,
		ShutdownTimeout: time.Second,
		Crawler:         crawl,
		Reporter:        reporter,
		Ticks:           make(chan time.Time),
	}))

	waitFor(t, crawlStarted, "the crawl to start")

	stop()
	waitFor(t, crawlDone, "the cancelled crawl to return")

	if got := reporter.counts(); got != (reporterCounts{started: 1}) {
		t.Fatalf("reporter counts = %+v, want only the start event", got)
	}
}

func TestRunShutdownTimeoutAbandonsACrawl(t *testing.T) {
	release := make(chan struct{})
	crawlStarted := make(chan struct{}, 1)
	crawlDone := make(chan struct{}, 1)

	crawl := fakeCrawler{run: func(context.Context) (crawler.CrawlSummary, error) {
		crawlStarted <- struct{}{}
		<-release
		crawlDone <- struct{}{}

		return crawler.CrawlSummary{}, nil
	}}
	reporter := newFakeReporter()

	stop := startScheduler(t, scheduler.New(scheduler.Options{
		Interval:        time.Hour,
		ShutdownTimeout: 20 * time.Millisecond,
		Crawler:         crawl,
		Reporter:        reporter,
		Ticks:           make(chan time.Time),
	}))

	waitFor(t, crawlStarted, "the crawl to start")

	stop()
	if elapsed := waitFor(t, reporter.timeoutCh, "the shutdown timeout"); elapsed < 0 {
		t.Fatalf("timeout duration = %s, want it not negative", elapsed)
	}

	close(release)
	waitFor(t, crawlDone, "the abandoned crawl to finish")

	if got := reporter.counts(); got != (reporterCounts{started: 1, timeouts: 1}) {
		t.Fatalf("reporter counts = %+v, want one abandoned run", got)
	}
}

func TestNewWithZeroTimingAndNilTicksRuns(t *testing.T) {
	crawl := fakeCrawler{run: func(context.Context) (crawler.CrawlSummary, error) {
		return crawler.CrawlSummary{}, nil
	}}
	reporter := newFakeReporter()

	stop := startScheduler(t, scheduler.New(scheduler.Options{
		Crawler:  crawl,
		Reporter: reporter,
	}))

	waitFor(t, reporter.finishedCh, "the first crawl to finish")

	stop()

	if got := reporter.counts(); got != (reporterCounts{started: 1, finished: 1}) {
		t.Fatalf("reporter counts = %+v, want one clean run", got)
	}
}
