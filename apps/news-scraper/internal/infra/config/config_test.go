package config_test

import (
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/config"
)

// envNames lists every variable the loader reads. Tests start from a clean
// environment and restore whatever the developer had set.
var envNames = []string{
	"NEWS_SCRAPER_APP_ENV",
	"NEWS_SCRAPER_LOG_LEVEL",
	"NEWS_SCRAPER_LOG_FORMAT",
	"NEWS_SCRAPER_DB_URL",
	"NEWS_SCRAPER_DB_MAX_OPEN_CONNS",
	"NEWS_SCRAPER_DB_MAX_IDLE_CONNS",
	"NEWS_SCRAPER_FEED_TIMEOUT",
	"NEWS_SCRAPER_FEED_MAX_BODY_BYTES",
	"NEWS_SCRAPER_EXTRACT_TIMEOUT",
	"NEWS_SCRAPER_EXTRACT_MAX_BODY_BYTES",
	"NEWS_SCRAPER_EXTRACT_MIN_FEED_CONTENT_CHARS",
	"NEWS_SCRAPER_EXTRACT_RETRY_ATTEMPTS",
	"NEWS_SCRAPER_EXTRACT_RETRY_BASE_DELAY",
	"NEWS_SCRAPER_CRAWLER_SOURCE_CONCURRENCY",
	"NEWS_SCRAPER_CRAWLER_ARTICLE_CONCURRENCY",
	"NEWS_SCRAPER_CRAWLER_DOMAIN_RPS",
	"NEWS_SCRAPER_CRAWLER_DOMAIN_BURST",
	"NEWS_SCRAPER_CRAWLER_CHUNK_SIZE",
	"NEWS_SCRAPER_SCHEDULER_INTERVAL",
	"NEWS_SCRAPER_SCHEDULER_SHUTDOWN_TIMEOUT",
}

// testDBURL is a valid connection string used by tests that do not care about
// the URL itself.
const testDBURL = "postgres://user:pass@localhost:5432/news?sslmode=disable"

// clearEnv unsets every variable the loader reads and restores the previous
// values when the test finishes, so the result never depends on the shell.
func clearEnv(t *testing.T) {
	t.Helper()

	for _, name := range envNames {
		value, wasSet := os.LookupEnv(name)
		if err := os.Unsetenv(name); err != nil {
			t.Fatalf("unset %s: %v", name, err)
		}
		t.Cleanup(func() {
			var err error
			if wasSet {
				err = os.Setenv(name, value)
			} else {
				err = os.Unsetenv(name)
			}
			if err != nil {
				t.Errorf("restore %s: %v", name, err)
			}
		})
	}
}

// assertConfig compares whole configurations through reflection so a future
// slice or map field cannot silently break the comparison.
func assertConfig(t *testing.T, got, want config.Config) {
	t.Helper()

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Load() = %+v, want %+v", got, want)
	}
}

func TestLoadDefaults(t *testing.T) {
	clearEnv(t)

	got, err := config.Load()
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}
	assertConfig(t, got, config.Default())
}

func TestLoadFeedEnv(t *testing.T) {
	clearEnv(t)
	t.Setenv("NEWS_SCRAPER_FEED_TIMEOUT", "45s")
	t.Setenv("NEWS_SCRAPER_FEED_MAX_BODY_BYTES", "524288")

	got, err := config.Load()
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}

	wantFeed := config.FeedConfig{
		Timeout:      45 * time.Second,
		MaxBodyBytes: 524288,
	}
	if got.Feed != wantFeed {
		t.Fatalf("feed = %+v, want %+v", got.Feed, wantFeed)
	}
}

func TestLoadExtractEnv(t *testing.T) {
	clearEnv(t)
	t.Setenv("NEWS_SCRAPER_EXTRACT_TIMEOUT", "20s")
	t.Setenv("NEWS_SCRAPER_EXTRACT_MAX_BODY_BYTES", "1048576")
	t.Setenv("NEWS_SCRAPER_EXTRACT_MIN_FEED_CONTENT_CHARS", "1200")
	t.Setenv("NEWS_SCRAPER_EXTRACT_RETRY_ATTEMPTS", "2")
	t.Setenv("NEWS_SCRAPER_EXTRACT_RETRY_BASE_DELAY", "250ms")

	got, err := config.Load()
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}

	wantExtract := config.ExtractConfig{
		Timeout:             20 * time.Second,
		MaxBodyBytes:        1048576,
		MinFeedContentChars: 1200,
		RetryAttempts:       2,
		RetryBaseDelay:      250 * time.Millisecond,
	}
	if got.Extract != wantExtract {
		t.Fatalf("extract = %+v, want %+v", got.Extract, wantExtract)
	}
}

func TestLoadCrawlerEnv(t *testing.T) {
	clearEnv(t)
	t.Setenv("NEWS_SCRAPER_CRAWLER_SOURCE_CONCURRENCY", "3")
	t.Setenv("NEWS_SCRAPER_CRAWLER_ARTICLE_CONCURRENCY", "6")
	t.Setenv("NEWS_SCRAPER_CRAWLER_DOMAIN_RPS", "2.5")
	t.Setenv("NEWS_SCRAPER_CRAWLER_DOMAIN_BURST", "4")
	t.Setenv("NEWS_SCRAPER_CRAWLER_CHUNK_SIZE", "250")

	got, err := config.Load()
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}

	wantCrawler := config.CrawlerConfig{
		SourceConcurrency:  3,
		ArticleConcurrency: 6,
		DomainRPS:          2.5,
		DomainBurst:        4,
		ChunkSize:          250,
	}
	if got.Crawler != wantCrawler {
		t.Fatalf("crawler = %+v, want %+v", got.Crawler, wantCrawler)
	}
}

func TestLoadSchedulerEnv(t *testing.T) {
	clearEnv(t)
	t.Setenv("NEWS_SCRAPER_SCHEDULER_INTERVAL", "20m")
	t.Setenv("NEWS_SCRAPER_SCHEDULER_SHUTDOWN_TIMEOUT", "45s")

	got, err := config.Load()
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}

	wantScheduler := config.SchedulerConfig{
		Interval:        20 * time.Minute,
		ShutdownTimeout: 45 * time.Second,
	}
	if got.Scheduler != wantScheduler {
		t.Fatalf("scheduler = %+v, want %+v", got.Scheduler, wantScheduler)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantErr []string
	}{
		{
			name:    "invalid env app.env",
			env:     map[string]string{"NEWS_SCRAPER_APP_ENV": "staging"},
			wantErr: []string{"NEWS_SCRAPER_APP_ENV", "development"},
		},
		{
			name:    "invalid env log.level",
			env:     map[string]string{"NEWS_SCRAPER_LOG_LEVEL": "bogus"},
			wantErr: []string{"NEWS_SCRAPER_LOG_LEVEL", "debug"},
		},
		{
			name:    "invalid env log.format",
			env:     map[string]string{"NEWS_SCRAPER_LOG_FORMAT": "yaml"},
			wantErr: []string{"NEWS_SCRAPER_LOG_FORMAT", "json"},
		},
		{
			name:    "empty env log.level",
			env:     map[string]string{"NEWS_SCRAPER_LOG_LEVEL": ""},
			wantErr: []string{"NEWS_SCRAPER_LOG_LEVEL", "accepted values"},
		},
		{
			name:    "invalid env db.url",
			env:     map[string]string{"NEWS_SCRAPER_DB_URL": "://bad"},
			wantErr: []string{"NEWS_SCRAPER_DB_URL", "db.url"},
		},
		{
			name:    "empty env db.url",
			env:     map[string]string{"NEWS_SCRAPER_DB_URL": ""},
			wantErr: []string{"NEWS_SCRAPER_DB_URL", "db.url"},
		},
		{
			name:    "env max_open_conns is not a number",
			env:     map[string]string{"NEWS_SCRAPER_DB_MAX_OPEN_CONNS": "ten"},
			wantErr: []string{"NEWS_SCRAPER_DB_MAX_OPEN_CONNS", "not a number"},
		},
		{
			name:    "env max_idle_conns above max_open_conns",
			env:     map[string]string{"NEWS_SCRAPER_DB_MAX_IDLE_CONNS": "11"},
			wantErr: []string{"db.max_idle_conns"},
		},
		{
			name:    "invalid env feed timeout",
			env:     map[string]string{"NEWS_SCRAPER_FEED_TIMEOUT": "soon"},
			wantErr: []string{"NEWS_SCRAPER_FEED_TIMEOUT", "duration"},
		},
		{
			name:    "zero env feed timeout",
			env:     map[string]string{"NEWS_SCRAPER_FEED_TIMEOUT": "0s"},
			wantErr: []string{"feed.timeout"},
		},
		{
			name:    "env feed max body is not a number",
			env:     map[string]string{"NEWS_SCRAPER_FEED_MAX_BODY_BYTES": "lots"},
			wantErr: []string{"NEWS_SCRAPER_FEED_MAX_BODY_BYTES", "not a number"},
		},
		{
			name:    "env feed max body below the minimum",
			env:     map[string]string{"NEWS_SCRAPER_FEED_MAX_BODY_BYTES": "512"},
			wantErr: []string{"feed.max_body_bytes"},
		},
		{
			name:    "invalid env extract timeout",
			env:     map[string]string{"NEWS_SCRAPER_EXTRACT_TIMEOUT": "soon"},
			wantErr: []string{"NEWS_SCRAPER_EXTRACT_TIMEOUT", "duration"},
		},
		{
			name:    "zero env extract timeout",
			env:     map[string]string{"NEWS_SCRAPER_EXTRACT_TIMEOUT": "0s"},
			wantErr: []string{"extract.timeout"},
		},
		{
			name:    "env extract max body is not a number",
			env:     map[string]string{"NEWS_SCRAPER_EXTRACT_MAX_BODY_BYTES": "lots"},
			wantErr: []string{"NEWS_SCRAPER_EXTRACT_MAX_BODY_BYTES", "not a number"},
		},
		{
			name:    "env extract max body below the minimum",
			env:     map[string]string{"NEWS_SCRAPER_EXTRACT_MAX_BODY_BYTES": "512"},
			wantErr: []string{"extract.max_body_bytes"},
		},
		{
			name:    "env extract min feed content chars is not a number",
			env:     map[string]string{"NEWS_SCRAPER_EXTRACT_MIN_FEED_CONTENT_CHARS": "many"},
			wantErr: []string{"NEWS_SCRAPER_EXTRACT_MIN_FEED_CONTENT_CHARS", "not a number"},
		},
		{
			name:    "env extract min feed content chars is negative",
			env:     map[string]string{"NEWS_SCRAPER_EXTRACT_MIN_FEED_CONTENT_CHARS": "-1"},
			wantErr: []string{"extract.min_feed_content_chars"},
		},
		{
			name:    "env extract retry attempts is not a number",
			env:     map[string]string{"NEWS_SCRAPER_EXTRACT_RETRY_ATTEMPTS": "twice"},
			wantErr: []string{"NEWS_SCRAPER_EXTRACT_RETRY_ATTEMPTS", "not a number"},
		},
		{
			name:    "env extract retry attempts is zero",
			env:     map[string]string{"NEWS_SCRAPER_EXTRACT_RETRY_ATTEMPTS": "0"},
			wantErr: []string{"extract.retry_attempts"},
		},
		{
			name:    "env extract retry attempts is above the maximum",
			env:     map[string]string{"NEWS_SCRAPER_EXTRACT_RETRY_ATTEMPTS": "6"},
			wantErr: []string{"extract.retry_attempts"},
		},
		{
			name:    "invalid env extract retry base delay",
			env:     map[string]string{"NEWS_SCRAPER_EXTRACT_RETRY_BASE_DELAY": "fast"},
			wantErr: []string{"NEWS_SCRAPER_EXTRACT_RETRY_BASE_DELAY", "duration"},
		},
		{
			name:    "zero env extract retry base delay",
			env:     map[string]string{"NEWS_SCRAPER_EXTRACT_RETRY_BASE_DELAY": "0s"},
			wantErr: []string{"extract.retry_base_delay"},
		},
		{
			name:    "env extract retry base delay above the maximum",
			env:     map[string]string{"NEWS_SCRAPER_EXTRACT_RETRY_BASE_DELAY": "31s"},
			wantErr: []string{"extract.retry_base_delay"},
		},
		{
			name:    "env crawler source concurrency is not a number",
			env:     map[string]string{"NEWS_SCRAPER_CRAWLER_SOURCE_CONCURRENCY": "many"},
			wantErr: []string{"NEWS_SCRAPER_CRAWLER_SOURCE_CONCURRENCY", "not a number"},
		},
		{
			name:    "env crawler source concurrency is zero",
			env:     map[string]string{"NEWS_SCRAPER_CRAWLER_SOURCE_CONCURRENCY": "0"},
			wantErr: []string{"crawler.source_concurrency"},
		},
		{
			name:    "env crawler source concurrency is above the maximum",
			env:     map[string]string{"NEWS_SCRAPER_CRAWLER_SOURCE_CONCURRENCY": "9"},
			wantErr: []string{"crawler.source_concurrency"},
		},
		{
			name:    "env crawler article concurrency is zero",
			env:     map[string]string{"NEWS_SCRAPER_CRAWLER_ARTICLE_CONCURRENCY": "0"},
			wantErr: []string{"crawler.article_concurrency"},
		},
		{
			name:    "env crawler article concurrency is above the maximum",
			env:     map[string]string{"NEWS_SCRAPER_CRAWLER_ARTICLE_CONCURRENCY": "9"},
			wantErr: []string{"crawler.article_concurrency"},
		},
		{
			name:    "env crawler domain rps is not a number",
			env:     map[string]string{"NEWS_SCRAPER_CRAWLER_DOMAIN_RPS": "fast"},
			wantErr: []string{"NEWS_SCRAPER_CRAWLER_DOMAIN_RPS", "not a number"},
		},
		{
			name:    "env crawler domain rps is zero",
			env:     map[string]string{"NEWS_SCRAPER_CRAWLER_DOMAIN_RPS": "0"},
			wantErr: []string{"crawler.domain_rps"},
		},
		{
			name:    "env crawler domain rps is negative",
			env:     map[string]string{"NEWS_SCRAPER_CRAWLER_DOMAIN_RPS": "-1"},
			wantErr: []string{"crawler.domain_rps"},
		},
		{
			name:    "env crawler domain rps is above the maximum",
			env:     map[string]string{"NEWS_SCRAPER_CRAWLER_DOMAIN_RPS": "11"},
			wantErr: []string{"crawler.domain_rps"},
		},
		{
			name:    "env crawler domain burst is zero",
			env:     map[string]string{"NEWS_SCRAPER_CRAWLER_DOMAIN_BURST": "0"},
			wantErr: []string{"crawler.domain_burst"},
		},
		{
			name:    "env crawler domain burst is above the maximum",
			env:     map[string]string{"NEWS_SCRAPER_CRAWLER_DOMAIN_BURST": "11"},
			wantErr: []string{"crawler.domain_burst"},
		},
		{
			name:    "env crawler chunk size is zero",
			env:     map[string]string{"NEWS_SCRAPER_CRAWLER_CHUNK_SIZE": "0"},
			wantErr: []string{"crawler.chunk_size"},
		},
		{
			name:    "env crawler chunk size is above the maximum",
			env:     map[string]string{"NEWS_SCRAPER_CRAWLER_CHUNK_SIZE": "1001"},
			wantErr: []string{"crawler.chunk_size"},
		},
		{
			name:    "env crawler domain rps is NaN",
			env:     map[string]string{"NEWS_SCRAPER_CRAWLER_DOMAIN_RPS": "NaN"},
			wantErr: []string{"crawler.domain_rps"},
		},
		{
			name:    "env crawler domain rps is infinite",
			env:     map[string]string{"NEWS_SCRAPER_CRAWLER_DOMAIN_RPS": "Inf"},
			wantErr: []string{"crawler.domain_rps"},
		},
		{
			name:    "invalid env scheduler interval",
			env:     map[string]string{"NEWS_SCRAPER_SCHEDULER_INTERVAL": "soon"},
			wantErr: []string{"NEWS_SCRAPER_SCHEDULER_INTERVAL", "duration"},
		},
		{
			name:    "zero env scheduler interval",
			env:     map[string]string{"NEWS_SCRAPER_SCHEDULER_INTERVAL": "0s"},
			wantErr: []string{"scheduler.interval"},
		},
		{
			name:    "env scheduler interval below the minimum",
			env:     map[string]string{"NEWS_SCRAPER_SCHEDULER_INTERVAL": "59s"},
			wantErr: []string{"scheduler.interval"},
		},
		{
			name:    "env scheduler interval above the maximum",
			env:     map[string]string{"NEWS_SCRAPER_SCHEDULER_INTERVAL": "25h"},
			wantErr: []string{"scheduler.interval"},
		},
		{
			name:    "invalid env scheduler shutdown timeout",
			env:     map[string]string{"NEWS_SCRAPER_SCHEDULER_SHUTDOWN_TIMEOUT": "later"},
			wantErr: []string{"NEWS_SCRAPER_SCHEDULER_SHUTDOWN_TIMEOUT", "duration"},
		},
		{
			name:    "zero env scheduler shutdown timeout",
			env:     map[string]string{"NEWS_SCRAPER_SCHEDULER_SHUTDOWN_TIMEOUT": "0s"},
			wantErr: []string{"scheduler.shutdown_timeout"},
		},
		{
			name:    "env scheduler shutdown timeout above the maximum",
			env:     map[string]string{"NEWS_SCRAPER_SCHEDULER_SHUTDOWN_TIMEOUT": "5m1s"},
			wantErr: []string{"scheduler.shutdown_timeout"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnv(t)
			for name, value := range tt.env {
				t.Setenv(name, value)
			}

			_, err := config.Load()
			if err == nil {
				t.Fatal("Load() returned nil error, want an error")
			}
			for _, want := range tt.wantErr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want it to contain %q", err, want)
				}
			}
		})
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(cfg *config.Config)
		wantErr string
	}{
		{
			name: "defaults",
		},
		{
			name: "production with text log",
			prepare: func(cfg *config.Config) {
				cfg.App.Env = "production"
				cfg.Log = config.LogConfig{Level: "error", Format: "text"}
			},
		},
		{
			name:    "empty app.env",
			prepare: func(cfg *config.Config) { cfg.App.Env = "" },
			wantErr: "app.env",
		},
		{
			name:    "unknown log level",
			prepare: func(cfg *config.Config) { cfg.Log.Level = "verbose" },
			wantErr: "log.level",
		},
		{
			name:    "unknown log format",
			prepare: func(cfg *config.Config) { cfg.Log.Format = "xml" },
			wantErr: "log.format",
		},
		{
			name:    "empty db.url",
			prepare: func(cfg *config.Config) { cfg.DB = config.DBConfig{MaxOpenConns: 10, MaxIdleConns: 5} },
			wantErr: "db.url",
		},
		{
			name: "db.url with a foreign scheme",
			prepare: func(cfg *config.Config) {
				cfg.DB = config.DBConfig{URL: "mysql://localhost/news", MaxOpenConns: 10, MaxIdleConns: 5}
			},
			wantErr: "db.url",
		},
		{
			name: "db.url without host",
			prepare: func(cfg *config.Config) {
				cfg.DB = config.DBConfig{URL: "postgres:///news", MaxOpenConns: 10, MaxIdleConns: 5}
			},
			wantErr: "db.url",
		},
		{
			name: "db.url without database name",
			prepare: func(cfg *config.Config) {
				cfg.DB = config.DBConfig{URL: "postgres://localhost:5432/", MaxOpenConns: 10, MaxIdleConns: 5}
			},
			wantErr: "db.url",
		},
		{
			name:    "max_open_conns zero",
			prepare: func(cfg *config.Config) { cfg.DB = config.DBConfig{URL: testDBURL} },
			wantErr: "db.max_open_conns",
		},
		{
			name: "max_idle_conns negative",
			prepare: func(cfg *config.Config) {
				cfg.DB = config.DBConfig{URL: testDBURL, MaxOpenConns: 10, MaxIdleConns: -1}
			},
			wantErr: "db.max_idle_conns",
		},
		{
			name: "max_idle_conns above max_open_conns",
			prepare: func(cfg *config.Config) {
				cfg.DB = config.DBConfig{URL: testDBURL, MaxOpenConns: 10, MaxIdleConns: 11}
			},
			wantErr: "db.max_idle_conns",
		},
		{
			name: "max_idle_conns equal to max_open_conns",
			prepare: func(cfg *config.Config) {
				cfg.DB = config.DBConfig{URL: testDBURL, MaxOpenConns: 10, MaxIdleConns: 10}
			},
		},
		{
			name:    "feed timeout zero",
			prepare: func(cfg *config.Config) { cfg.Feed.Timeout = 0 },
			wantErr: "feed.timeout",
		},
		{
			name:    "feed timeout negative",
			prepare: func(cfg *config.Config) { cfg.Feed.Timeout = -time.Second },
			wantErr: "feed.timeout",
		},
		{
			name:    "feed max body below the minimum",
			prepare: func(cfg *config.Config) { cfg.Feed.MaxBodyBytes = 512 },
			wantErr: "feed.max_body_bytes",
		},
		{
			name:    "extract timeout zero",
			prepare: func(cfg *config.Config) { cfg.Extract.Timeout = 0 },
			wantErr: "extract.timeout",
		},
		{
			name:    "extract timeout negative",
			prepare: func(cfg *config.Config) { cfg.Extract.Timeout = -time.Second },
			wantErr: "extract.timeout",
		},
		{
			name:    "extract max body below the minimum",
			prepare: func(cfg *config.Config) { cfg.Extract.MaxBodyBytes = 512 },
			wantErr: "extract.max_body_bytes",
		},
		{
			name:    "extract min feed content chars negative",
			prepare: func(cfg *config.Config) { cfg.Extract.MinFeedContentChars = -1 },
			wantErr: "extract.min_feed_content_chars",
		},
		{
			name: "extract min feed content chars zero is allowed",
			prepare: func(cfg *config.Config) {
				cfg.Extract.MinFeedContentChars = 0
			},
		},
		{
			name:    "extract retry attempts zero",
			prepare: func(cfg *config.Config) { cfg.Extract.RetryAttempts = 0 },
			wantErr: "extract.retry_attempts",
		},
		{
			name:    "extract retry attempts above the maximum",
			prepare: func(cfg *config.Config) { cfg.Extract.RetryAttempts = 6 },
			wantErr: "extract.retry_attempts",
		},
		{
			name: "extract retry attempts at the lower bound",
			prepare: func(cfg *config.Config) {
				cfg.Extract.RetryAttempts = 1
			},
		},
		{
			name: "extract retry attempts at the upper bound",
			prepare: func(cfg *config.Config) {
				cfg.Extract.RetryAttempts = 5
			},
		},
		{
			name:    "extract retry base delay zero",
			prepare: func(cfg *config.Config) { cfg.Extract.RetryBaseDelay = 0 },
			wantErr: "extract.retry_base_delay",
		},
		{
			name:    "extract retry base delay negative",
			prepare: func(cfg *config.Config) { cfg.Extract.RetryBaseDelay = -time.Second },
			wantErr: "extract.retry_base_delay",
		},
		{
			name:    "extract retry base delay above the maximum",
			prepare: func(cfg *config.Config) { cfg.Extract.RetryBaseDelay = 31 * time.Second },
			wantErr: "extract.retry_base_delay",
		},
		{
			name: "extract retry base delay at the upper bound",
			prepare: func(cfg *config.Config) {
				cfg.Extract.RetryBaseDelay = 30 * time.Second
			},
		},
		{
			name:    "crawler source concurrency zero",
			prepare: func(cfg *config.Config) { cfg.Crawler.SourceConcurrency = 0 },
			wantErr: "crawler.source_concurrency",
		},
		{
			name:    "crawler source concurrency above the maximum",
			prepare: func(cfg *config.Config) { cfg.Crawler.SourceConcurrency = 9 },
			wantErr: "crawler.source_concurrency",
		},
		{
			name: "crawler source concurrency at the bounds",
			prepare: func(cfg *config.Config) {
				cfg.Crawler.SourceConcurrency = 1
				cfg.Crawler.ArticleConcurrency = 8
			},
		},
		{
			name:    "crawler article concurrency zero",
			prepare: func(cfg *config.Config) { cfg.Crawler.ArticleConcurrency = 0 },
			wantErr: "crawler.article_concurrency",
		},
		{
			name:    "crawler article concurrency above the maximum",
			prepare: func(cfg *config.Config) { cfg.Crawler.ArticleConcurrency = 9 },
			wantErr: "crawler.article_concurrency",
		},
		{
			name:    "crawler domain rps zero",
			prepare: func(cfg *config.Config) { cfg.Crawler.DomainRPS = 0 },
			wantErr: "crawler.domain_rps",
		},
		{
			name:    "crawler domain rps negative",
			prepare: func(cfg *config.Config) { cfg.Crawler.DomainRPS = -1 },
			wantErr: "crawler.domain_rps",
		},
		{
			name:    "crawler domain rps above the maximum",
			prepare: func(cfg *config.Config) { cfg.Crawler.DomainRPS = 10.5 },
			wantErr: "crawler.domain_rps",
		},
		{
			name: "crawler domain rps at the upper bound",
			prepare: func(cfg *config.Config) {
				cfg.Crawler.DomainRPS = 10
			},
		},
		{
			name:    "crawler domain burst zero",
			prepare: func(cfg *config.Config) { cfg.Crawler.DomainBurst = 0 },
			wantErr: "crawler.domain_burst",
		},
		{
			name:    "crawler domain burst above the maximum",
			prepare: func(cfg *config.Config) { cfg.Crawler.DomainBurst = 11 },
			wantErr: "crawler.domain_burst",
		},
		{
			name: "crawler domain burst at the upper bound",
			prepare: func(cfg *config.Config) {
				cfg.Crawler.DomainBurst = 10
			},
		},
		{
			name:    "crawler chunk size zero",
			prepare: func(cfg *config.Config) { cfg.Crawler.ChunkSize = 0 },
			wantErr: "crawler.chunk_size",
		},
		{
			name:    "crawler chunk size above the maximum",
			prepare: func(cfg *config.Config) { cfg.Crawler.ChunkSize = 1001 },
			wantErr: "crawler.chunk_size",
		},
		{
			name: "crawler chunk size at the bounds",
			prepare: func(cfg *config.Config) {
				cfg.Crawler.ChunkSize = 1
			},
		},
		{
			name:    "crawler domain rps is NaN",
			prepare: func(cfg *config.Config) { cfg.Crawler.DomainRPS = math.NaN() },
			wantErr: "crawler.domain_rps",
		},
		{
			name:    "scheduler interval zero",
			prepare: func(cfg *config.Config) { cfg.Scheduler.Interval = 0 },
			wantErr: "scheduler.interval",
		},
		{
			name:    "scheduler interval below the minimum",
			prepare: func(cfg *config.Config) { cfg.Scheduler.Interval = 59 * time.Second },
			wantErr: "scheduler.interval",
		},
		{
			name:    "scheduler interval above the maximum",
			prepare: func(cfg *config.Config) { cfg.Scheduler.Interval = 25 * time.Hour },
			wantErr: "scheduler.interval",
		},
		{
			name: "scheduler interval at the bounds",
			prepare: func(cfg *config.Config) {
				cfg.Scheduler.Interval = time.Minute
			},
		},
		{
			name: "scheduler interval at the upper bound",
			prepare: func(cfg *config.Config) {
				cfg.Scheduler.Interval = 24 * time.Hour
			},
		},
		{
			name:    "scheduler shutdown timeout zero",
			prepare: func(cfg *config.Config) { cfg.Scheduler.ShutdownTimeout = 0 },
			wantErr: "scheduler.shutdown_timeout",
		},
		{
			name:    "scheduler shutdown timeout negative",
			prepare: func(cfg *config.Config) { cfg.Scheduler.ShutdownTimeout = -time.Second },
			wantErr: "scheduler.shutdown_timeout",
		},
		{
			name:    "scheduler shutdown timeout above the maximum",
			prepare: func(cfg *config.Config) { cfg.Scheduler.ShutdownTimeout = 5*time.Minute + time.Second },
			wantErr: "scheduler.shutdown_timeout",
		},
		{
			name: "scheduler shutdown timeout at the bounds",
			prepare: func(cfg *config.Config) {
				cfg.Scheduler.ShutdownTimeout = time.Second
			},
		},
		{
			name: "scheduler shutdown timeout at the upper bound",
			prepare: func(cfg *config.Config) {
				cfg.Scheduler.ShutdownTimeout = 5 * time.Minute
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.Default()
			if tt.prepare != nil {
				tt.prepare(&cfg)
			}

			err := cfg.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() returned error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("Validate() returned nil error, want an error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %q, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoadEnvOverridesDefaults(t *testing.T) {
	clearEnv(t)
	t.Setenv("NEWS_SCRAPER_APP_ENV", "production")
	t.Setenv("NEWS_SCRAPER_LOG_LEVEL", "error")
	t.Setenv("NEWS_SCRAPER_LOG_FORMAT", "text")
	t.Setenv("NEWS_SCRAPER_DB_URL", testDBURL)
	t.Setenv("NEWS_SCRAPER_DB_MAX_OPEN_CONNS", "25")
	t.Setenv("NEWS_SCRAPER_DB_MAX_IDLE_CONNS", "12")
	t.Setenv("NEWS_SCRAPER_FEED_MAX_BODY_BYTES", "1048576")
	t.Setenv("NEWS_SCRAPER_EXTRACT_TIMEOUT", "20s")
	t.Setenv("NEWS_SCRAPER_EXTRACT_MAX_BODY_BYTES", "2097152")
	t.Setenv("NEWS_SCRAPER_EXTRACT_MIN_FEED_CONTENT_CHARS", "1200")
	t.Setenv("NEWS_SCRAPER_EXTRACT_RETRY_ATTEMPTS", "2")
	t.Setenv("NEWS_SCRAPER_EXTRACT_RETRY_BASE_DELAY", "250ms")
	t.Setenv("NEWS_SCRAPER_CRAWLER_SOURCE_CONCURRENCY", "3")
	t.Setenv("NEWS_SCRAPER_CRAWLER_ARTICLE_CONCURRENCY", "6")
	t.Setenv("NEWS_SCRAPER_CRAWLER_DOMAIN_RPS", "2.5")
	t.Setenv("NEWS_SCRAPER_CRAWLER_DOMAIN_BURST", "4")
	t.Setenv("NEWS_SCRAPER_CRAWLER_CHUNK_SIZE", "250")
	t.Setenv("NEWS_SCRAPER_SCHEDULER_INTERVAL", "20m")
	t.Setenv("NEWS_SCRAPER_SCHEDULER_SHUTDOWN_TIMEOUT", "45s")

	got, err := config.Load()
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}
	want := config.Default()
	want.App = config.AppConfig{Env: "production"}
	want.Log = config.LogConfig{Level: "error", Format: "text"}
	want.DB = config.DBConfig{
		URL:          testDBURL,
		MaxOpenConns: 25,
		MaxIdleConns: 12,
	}
	want.Feed.MaxBodyBytes = 1048576
	want.Extract = config.ExtractConfig{
		Timeout:             20 * time.Second,
		MaxBodyBytes:        2097152,
		MinFeedContentChars: 1200,
		RetryAttempts:       2,
		RetryBaseDelay:      250 * time.Millisecond,
	}
	want.Crawler = config.CrawlerConfig{
		SourceConcurrency:  3,
		ArticleConcurrency: 6,
		DomainRPS:          2.5,
		DomainBurst:        4,
		ChunkSize:          250,
	}
	want.Scheduler = config.SchedulerConfig{
		Interval:        20 * time.Minute,
		ShutdownTimeout: 45 * time.Second,
	}
	assertConfig(t, got, want)
}
