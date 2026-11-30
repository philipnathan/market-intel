// Package config loads the application configuration from built-in defaults
// and NEWS_SCRAPER_* environment variables.
//
// The order is fixed: defaults, then the environment, and finally validation. A
// value set in more than one place follows the environment, and a bad value
// fails at startup instead of surfacing much later during a crawl.
package config

import (
	"math"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rotisserie/eris"
)

const (
	envAppEnv         = "NEWS_SCRAPER_APP_ENV"
	envLogLevel       = "NEWS_SCRAPER_LOG_LEVEL"
	envLogFormat      = "NEWS_SCRAPER_LOG_FORMAT"
	envDBURL          = "NEWS_SCRAPER_DB_URL"
	envDBMaxOpenConns = "NEWS_SCRAPER_DB_MAX_OPEN_CONNS"
	envDBMaxIdleConns = "NEWS_SCRAPER_DB_MAX_IDLE_CONNS"
	envFeedTimeout    = "NEWS_SCRAPER_FEED_TIMEOUT"
	envFeedMaxBytes   = "NEWS_SCRAPER_FEED_MAX_BODY_BYTES"

	envExtractTimeout        = "NEWS_SCRAPER_EXTRACT_TIMEOUT"
	envExtractMaxBytes       = "NEWS_SCRAPER_EXTRACT_MAX_BODY_BYTES"
	envExtractMinFeedChars   = "NEWS_SCRAPER_EXTRACT_MIN_FEED_CONTENT_CHARS"
	envExtractRetryAttempts  = "NEWS_SCRAPER_EXTRACT_RETRY_ATTEMPTS"
	envExtractRetryBaseDelay = "NEWS_SCRAPER_EXTRACT_RETRY_BASE_DELAY"

	envCrawlerSourceConcurrency  = "NEWS_SCRAPER_CRAWLER_SOURCE_CONCURRENCY"
	envCrawlerArticleConcurrency = "NEWS_SCRAPER_CRAWLER_ARTICLE_CONCURRENCY"
	envCrawlerDomainRPS          = "NEWS_SCRAPER_CRAWLER_DOMAIN_RPS"
	envCrawlerDomainBurst        = "NEWS_SCRAPER_CRAWLER_DOMAIN_BURST"
	envCrawlerChunkSize          = "NEWS_SCRAPER_CRAWLER_CHUNK_SIZE"

	envSchedulerInterval        = "NEWS_SCRAPER_SCHEDULER_INTERVAL"
	envSchedulerShutdownTimeout = "NEWS_SCRAPER_SCHEDULER_SHUTDOWN_TIMEOUT"
)

const (
	defaultAppEnv    = "development"
	defaultLogLevel  = "info"
	defaultLogFormat = "json"

	// The default database URL points at the compose instance started with
	// `make up` from the repository root. The password is a local development
	// credential, not a secret; other environments set NEWS_SCRAPER_DB_URL.
	defaultDBURL          = "postgres://news_scraper:news_scraper@localhost:5433/market_intel?sslmode=disable"
	defaultDBMaxOpenConns = 10
	defaultDBMaxIdleConns = 5

	// Feed defaults are deliberately conservative: a feed that takes longer than
	// 15 seconds or is larger than 2 MiB is treated as a failure instead of
	// holding a worker or growing memory without bound.
	defaultFeedTimeout  = 15 * time.Second
	defaultFeedMaxBytes = 2 * 1024 * 1024
	minFeedMaxBytes     = 1024

	// Extraction defaults are more generous than the feed limits because an
	// article page is larger than a feed and the readability pass happens after
	// the download. Two retries (three attempts) cover a short network blip
	// without turning one article into a long stall.
	defaultExtractTimeout        = 15 * time.Second
	defaultExtractMaxBytes       = 5 * 1024 * 1024
	defaultExtractMinFeedChars   = 800
	defaultExtractRetryAttempts  = 3
	defaultExtractRetryBaseDelay = time.Second
	minExtractMaxBytes           = 1024
	maxExtractRetryAttempts      = 5
	maxExtractRetryBaseDelay     = 30 * time.Second

	// The crawl defaults keep one publisher at one request per second, with a
	// small source and article fan-out so a slow feed cannot occupy every
	// worker. The chunk size stays far below PostgreSQL's bind-parameter limit
	// for the twelve columns a bulk insert writes.
	defaultCrawlerSourceConcurrency  = 4
	defaultCrawlerArticleConcurrency = 4
	defaultCrawlerDomainRPS          = 1.0
	defaultCrawlerDomainBurst        = 1
	defaultCrawlerChunkSize          = 500
	minCrawlerConcurrency            = 1
	maxCrawlerConcurrency            = 8
	maxCrawlerDomainRPS              = 10.0
	minCrawlerDomainBurst            = 1
	maxCrawlerDomainBurst            = 10
	minCrawlerChunkSize              = 1
	maxCrawlerChunkSize              = 1000

	// The first crawl starts as soon as the application starts; these values
	// apply to later triggers. The interval floor stops a typo from turning the
	// service into a stress test, and the shutdown timeout is a backstop for a
	// crawl that ignores cancellation.
	defaultSchedulerInterval        = 15 * time.Minute
	defaultSchedulerShutdownTimeout = 30 * time.Second
	minSchedulerInterval            = time.Minute
	maxSchedulerInterval            = 24 * time.Hour
	maxSchedulerShutdownTimeout     = 5 * time.Minute
)

var (
	appEnvs    = []string{"development", "test", "production"}
	logLevels  = []string{"debug", "info", "warn", "error"}
	logFormats = []string{"json", "text"}
)

// Config is the complete configuration of the crawler.
type Config struct {
	App       AppConfig
	Log       LogConfig
	DB        DBConfig
	Feed      FeedConfig
	Extract   ExtractConfig
	Crawler   CrawlerConfig
	Scheduler SchedulerConfig
}

// AppConfig describes the running application.
type AppConfig struct {
	// Env is the deployment environment: development, test or production.
	Env string
}

// LogConfig describes the structured logger.
type LogConfig struct {
	// Level is the minimum level that is written: debug, info, warn or error.
	Level string
	// Format is the output encoding: json or text.
	Format string
}

// DBConfig describes the PostgreSQL connection pool.
type DBConfig struct {
	// URL is the PostgreSQL connection string.
	URL string
	// MaxOpenConns is the maximum number of open connections in the pool.
	MaxOpenConns int
	// MaxIdleConns is the maximum number of idle connections kept in the pool.
	MaxIdleConns int
}

// FeedConfig describes how feeds are fetched.
type FeedConfig struct {
	// Timeout is the whole request budget: connect, headers and body.
	Timeout time.Duration
	// MaxBodyBytes caps how much of a feed response is read. A larger response is
	// an error rather than a partial parse.
	MaxBodyBytes int64
}

// ExtractConfig describes how article pages are downloaded and extracted.
type ExtractConfig struct {
	// Timeout is the per-attempt request budget: connect, headers and body.
	// Retries are bounded separately by RetryAttempts and the caller's context.
	Timeout time.Duration
	// MaxBodyBytes caps how much of an article page is read. A larger response is
	// an error rather than a partial parse.
	MaxBodyBytes int64
	// MinFeedContentChars is the rune count of feed content that is long enough
	// to skip the page download. Zero always downloads. It is only a download
	// trigger, not a minimum article length: a short article extracted from the
	// page is still stored.
	MinFeedContentChars int
	// RetryAttempts is the total number of attempts, including the first one.
	// One means no retry.
	RetryAttempts int
	// RetryBaseDelay is the first backoff. It doubles on each retry.
	RetryBaseDelay time.Duration
}

// CrawlerConfig describes how a crawl uses concurrency, paces requests and
// writes batches.
type CrawlerConfig struct {
	// SourceConcurrency is the number of sources crawled at once. It is also
	// the upper bound of chunk writers, which keeps them below the database
	// pool.
	SourceConcurrency int
	// ArticleConcurrency is the number of articles one source resolves at
	// once. Every source gets this budget; the per-host limiter controls the
	// actual request rate.
	ArticleConcurrency int
	// DomainRPS is the sustained request rate allowed per host.
	DomainRPS float64
	// DomainBurst is how many requests one host may receive back to back before
	// the sustained rate applies.
	DomainBurst int
	// ChunkSize is how many articles one bulk insert statement writes.
	ChunkSize int
}

// SchedulerConfig describes when crawls run and how long shutdown may wait.
type SchedulerConfig struct {
	// Interval is the time between scheduled crawl triggers. The first crawl
	// starts immediately when the application starts.
	Interval time.Duration
	// ShutdownTimeout bounds how long a cancelled crawl may take to end before
	// the application stops without it.
	ShutdownTimeout time.Duration
}

// Default returns the configuration used when no environment variable is
// present.
func Default() Config {
	return Config{
		App: AppConfig{Env: defaultAppEnv},
		Log: LogConfig{Level: defaultLogLevel, Format: defaultLogFormat},
		DB: DBConfig{
			URL:          defaultDBURL,
			MaxOpenConns: defaultDBMaxOpenConns,
			MaxIdleConns: defaultDBMaxIdleConns,
		},
		Feed: FeedConfig{
			Timeout:      defaultFeedTimeout,
			MaxBodyBytes: defaultFeedMaxBytes,
		},
		Extract: ExtractConfig{
			Timeout:             defaultExtractTimeout,
			MaxBodyBytes:        defaultExtractMaxBytes,
			MinFeedContentChars: defaultExtractMinFeedChars,
			RetryAttempts:       defaultExtractRetryAttempts,
			RetryBaseDelay:      defaultExtractRetryBaseDelay,
		},
		Crawler: CrawlerConfig{
			SourceConcurrency:  defaultCrawlerSourceConcurrency,
			ArticleConcurrency: defaultCrawlerArticleConcurrency,
			DomainRPS:          defaultCrawlerDomainRPS,
			DomainBurst:        defaultCrawlerDomainBurst,
			ChunkSize:          defaultCrawlerChunkSize,
		},
		Scheduler: SchedulerConfig{
			Interval:        defaultSchedulerInterval,
			ShutdownTimeout: defaultSchedulerShutdownTimeout,
		},
	}
}

// Load builds a Config from the built-in defaults and the environment. Every
// value can be set with a documented NEWS_SCRAPER_* variable; no file is read,
// and the list of feeds is owned by the news.sources table.
func Load() (Config, error) {
	cfg := Default()

	if err := applyEnv(&cfg); err != nil {
		return Config{}, err
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

// Validate reports the first value that is not allowed, naming the field so a
// typo in an environment variable is easy to find.
func (c Config) Validate() error {
	if err := checkAllowed("app.env", c.App.Env, appEnvs); err != nil {
		return err
	}
	if err := checkAllowed("log.level", c.Log.Level, logLevels); err != nil {
		return err
	}
	if err := checkAllowed("log.format", c.Log.Format, logFormats); err != nil {
		return err
	}
	if err := validateDBURL(c.DB.URL); err != nil {
		return err
	}
	if c.DB.MaxOpenConns < 1 {
		return eris.Errorf("db.max_open_conns: %d is invalid; must be at least 1", c.DB.MaxOpenConns)
	}
	if c.DB.MaxIdleConns < 0 || c.DB.MaxIdleConns > c.DB.MaxOpenConns {
		return eris.Errorf("db.max_idle_conns: %d is invalid; allowed range is 0..%d", c.DB.MaxIdleConns, c.DB.MaxOpenConns)
	}
	if c.Feed.Timeout <= 0 {
		return eris.Errorf("feed.timeout: %s is invalid; must be positive", c.Feed.Timeout)
	}
	if c.Feed.MaxBodyBytes < minFeedMaxBytes {
		return eris.Errorf("feed.max_body_bytes: %d is invalid; must be at least %d", c.Feed.MaxBodyBytes, minFeedMaxBytes)
	}
	if c.Extract.Timeout <= 0 {
		return eris.Errorf("extract.timeout: %s is invalid; must be positive", c.Extract.Timeout)
	}
	if c.Extract.MaxBodyBytes < minExtractMaxBytes {
		return eris.Errorf("extract.max_body_bytes: %d is invalid; must be at least %d", c.Extract.MaxBodyBytes, minExtractMaxBytes)
	}
	if c.Extract.MinFeedContentChars < 0 {
		return eris.Errorf("extract.min_feed_content_chars: %d is invalid; must not be negative", c.Extract.MinFeedContentChars)
	}
	if c.Extract.RetryAttempts < 1 || c.Extract.RetryAttempts > maxExtractRetryAttempts {
		return eris.Errorf("extract.retry_attempts: %d is invalid; allowed range is 1..%d", c.Extract.RetryAttempts, maxExtractRetryAttempts)
	}
	if c.Extract.RetryBaseDelay <= 0 || c.Extract.RetryBaseDelay > maxExtractRetryBaseDelay {
		return eris.Errorf("extract.retry_base_delay: %s is invalid; must be positive and at most %s", c.Extract.RetryBaseDelay, maxExtractRetryBaseDelay)
	}
	if c.Crawler.SourceConcurrency < minCrawlerConcurrency || c.Crawler.SourceConcurrency > maxCrawlerConcurrency {
		return eris.Errorf("crawler.source_concurrency: %d is invalid; allowed range is %d..%d", c.Crawler.SourceConcurrency, minCrawlerConcurrency, maxCrawlerConcurrency)
	}
	if c.Crawler.ArticleConcurrency < minCrawlerConcurrency || c.Crawler.ArticleConcurrency > maxCrawlerConcurrency {
		return eris.Errorf("crawler.article_concurrency: %d is invalid; allowed range is %d..%d", c.Crawler.ArticleConcurrency, minCrawlerConcurrency, maxCrawlerConcurrency)
	}
	if math.IsNaN(c.Crawler.DomainRPS) || c.Crawler.DomainRPS <= 0 || c.Crawler.DomainRPS > maxCrawlerDomainRPS {
		return eris.Errorf("crawler.domain_rps: %g is invalid; allowed range is (0, %g]", c.Crawler.DomainRPS, maxCrawlerDomainRPS)
	}
	if c.Crawler.DomainBurst < minCrawlerDomainBurst || c.Crawler.DomainBurst > maxCrawlerDomainBurst {
		return eris.Errorf("crawler.domain_burst: %d is invalid; allowed range is %d..%d", c.Crawler.DomainBurst, minCrawlerDomainBurst, maxCrawlerDomainBurst)
	}
	if c.Crawler.ChunkSize < minCrawlerChunkSize || c.Crawler.ChunkSize > maxCrawlerChunkSize {
		return eris.Errorf("crawler.chunk_size: %d is invalid; allowed range is %d..%d", c.Crawler.ChunkSize, minCrawlerChunkSize, maxCrawlerChunkSize)
	}
	if c.Scheduler.Interval < minSchedulerInterval || c.Scheduler.Interval > maxSchedulerInterval {
		return eris.Errorf("scheduler.interval: %s is invalid; allowed range is %s..%s", c.Scheduler.Interval, minSchedulerInterval, maxSchedulerInterval)
	}
	if c.Scheduler.ShutdownTimeout <= 0 || c.Scheduler.ShutdownTimeout > maxSchedulerShutdownTimeout {
		return eris.Errorf("scheduler.shutdown_timeout: %s is invalid; must be positive and at most %s", c.Scheduler.ShutdownTimeout, maxSchedulerShutdownTimeout)
	}
	return nil
}

// validateDBURL checks the shape of the connection string without echoing it:
// the URL can contain a password, so an error describes the problem instead of
// the value.
func validateDBURL(raw string) error {
	if raw == "" {
		return eris.New("db.url: must not be empty")
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		return eris.New("db.url: must be a valid postgres:// or postgresql:// URL")
	}
	if parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" {
		return eris.Errorf("db.url: scheme %q is invalid; accepted schemes: postgres, postgresql", parsed.Scheme)
	}
	if parsed.Host == "" {
		return eris.New("db.url: must include a host")
	}
	if strings.TrimPrefix(parsed.Path, "/") == "" {
		return eris.New("db.url: must include a database name")
	}

	return nil
}

// envBinding connects one environment variable to one config field, so the
// overlay stays a readable table instead of reflection.
type envBinding struct {
	name  string
	apply func(*Config, string) error
}

var envBindings = []envBinding{
	{name: envAppEnv, apply: setEnum("app.env", appEnvs, func(c *Config) *string { return &c.App.Env })},
	{name: envLogLevel, apply: setEnum("log.level", logLevels, func(c *Config) *string { return &c.Log.Level })},
	{name: envLogFormat, apply: setEnum("log.format", logFormats, func(c *Config) *string { return &c.Log.Format })},
	{name: envDBURL, apply: func(c *Config, value string) error {
		if err := validateDBURL(value); err != nil {
			return err
		}
		c.DB.URL = value
		return nil
	}},
	{name: envDBMaxOpenConns, apply: setInt("db.max_open_conns", func(c *Config) *int { return &c.DB.MaxOpenConns })},
	{name: envDBMaxIdleConns, apply: setInt("db.max_idle_conns", func(c *Config) *int { return &c.DB.MaxIdleConns })},
	{name: envFeedTimeout, apply: setDuration("feed.timeout", func(c *Config) *time.Duration { return &c.Feed.Timeout })},
	{name: envFeedMaxBytes, apply: setInt64("feed.max_body_bytes", func(c *Config) *int64 { return &c.Feed.MaxBodyBytes })},
	{name: envExtractTimeout, apply: setDuration("extract.timeout", func(c *Config) *time.Duration { return &c.Extract.Timeout })},
	{name: envExtractMaxBytes, apply: setInt64("extract.max_body_bytes", func(c *Config) *int64 { return &c.Extract.MaxBodyBytes })},
	{name: envExtractMinFeedChars, apply: setInt("extract.min_feed_content_chars", func(c *Config) *int { return &c.Extract.MinFeedContentChars })},
	{name: envExtractRetryAttempts, apply: setInt("extract.retry_attempts", func(c *Config) *int { return &c.Extract.RetryAttempts })},
	{name: envExtractRetryBaseDelay, apply: setDuration("extract.retry_base_delay", func(c *Config) *time.Duration { return &c.Extract.RetryBaseDelay })},
	{name: envCrawlerSourceConcurrency, apply: setInt("crawler.source_concurrency", func(c *Config) *int { return &c.Crawler.SourceConcurrency })},
	{name: envCrawlerArticleConcurrency, apply: setInt("crawler.article_concurrency", func(c *Config) *int { return &c.Crawler.ArticleConcurrency })},
	{name: envCrawlerDomainRPS, apply: setFloat("crawler.domain_rps", func(c *Config) *float64 { return &c.Crawler.DomainRPS })},
	{name: envCrawlerDomainBurst, apply: setInt("crawler.domain_burst", func(c *Config) *int { return &c.Crawler.DomainBurst })},
	{name: envCrawlerChunkSize, apply: setInt("crawler.chunk_size", func(c *Config) *int { return &c.Crawler.ChunkSize })},
	{name: envSchedulerInterval, apply: setDuration("scheduler.interval", func(c *Config) *time.Duration { return &c.Scheduler.Interval })},
	{name: envSchedulerShutdownTimeout, apply: setDuration("scheduler.shutdown_timeout", func(c *Config) *time.Duration { return &c.Scheduler.ShutdownTimeout })},
}

// applyEnv overlays every documented variable that is present. A variable set
// to the empty string counts as present and is rejected by the table, so an
// empty value is a real misconfiguration instead of "unset".
func applyEnv(cfg *Config) error {
	for _, binding := range envBindings {
		value, ok := os.LookupEnv(binding.name)
		if !ok {
			continue
		}
		if err := binding.apply(cfg, value); err != nil {
			return eris.Wrapf(err, "environment variable %s", binding.name)
		}
	}

	return nil
}

// setEnum returns an overlay step that validates value against allowed and then
// stores it in the field returned by target.
func setEnum(field string, allowed []string, target func(*Config) *string) func(*Config, string) error {
	return func(cfg *Config, value string) error {
		if err := checkAllowed(field, value, allowed); err != nil {
			return err
		}
		*target(cfg) = value
		return nil
	}
}

// setInt returns an overlay step that parses an integer and stores it. Range
// checks stay in Validate, so every parsed value follows one rule.
func setInt(field string, target func(*Config) *int) func(*Config, string) error {
	return func(cfg *Config, value string) error {
		n, err := strconv.Atoi(value)
		if err != nil {
			return eris.Errorf("%s: %q is not a number", field, value)
		}
		*target(cfg) = n
		return nil
	}
}

// setInt64 is the same overlay step for a field wider than int.
func setInt64(field string, target func(*Config) *int64) func(*Config, string) error {
	return func(cfg *Config, value string) error {
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return eris.Errorf("%s: %q is not a number", field, value)
		}
		*target(cfg) = n
		return nil
	}
}

// setDuration parses a duration in the form time.ParseDuration accepts, such as
// "15s" or "2m".
func setDuration(field string, target func(*Config) *time.Duration) func(*Config, string) error {
	return func(cfg *Config, value string) error {
		parsed, err := time.ParseDuration(value)
		if err != nil {
			return eris.Errorf("%s: %q is not a duration such as \"15s\"", field, value)
		}
		*target(cfg) = parsed
		return nil
	}
}

// setFloat parses a decimal number and stores it. Range checks stay in
// Validate, so every parsed value follows one rule.
func setFloat(field string, target func(*Config) *float64) func(*Config, string) error {
	return func(cfg *Config, value string) error {
		n, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return eris.Errorf("%s: %q is not a number", field, value)
		}
		*target(cfg) = n
		return nil
	}
}

// checkAllowed returns an error that names the field, the rejected value and
// the values the field accepts.
func checkAllowed(field, value string, allowed []string) error {
	if slices.Contains(allowed, value) {
		return nil
	}

	return eris.Errorf("%s: %q is invalid; accepted values: %s", field, value, strings.Join(allowed, ", "))
}
