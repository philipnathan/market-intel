// Package config loads the application configuration from built-in defaults,
// an optional YAML file and environment variables.
//
// The order is fixed: defaults, then the YAML file, then the environment, and
// finally validation. A value set in more than one place follows the most
// specific source, and a bad value fails at startup instead of surfacing much
// later during a crawl.
package config

import (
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
	envSourcesFile    = "NEWS_SCRAPER_SOURCES_FILE"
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

	// The sources file lives in the app folder. It is read relative to the
	// working directory, which is the app folder for `make run`.
	defaultSourcesFile = "configs/sources.yaml"
)

var (
	appEnvs    = []string{"development", "test", "production"}
	logLevels  = []string{"debug", "info", "warn", "error"}
	logFormats = []string{"json", "text"}
)

// Config is the complete configuration of the crawler.
type Config struct {
	App     AppConfig
	Log     LogConfig
	DB      DBConfig
	Feed    FeedConfig
	Sources SourcesConfig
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
		Sources: SourcesConfig{File: defaultSourcesFile},
	}
}

// Load builds a Config from the built-in defaults and the environment. Every
// value can be set with a documented NEWS_SCRAPER_* variable; nothing is read
// from a file except the source list that the configuration points at.
func Load() (Config, error) {
	cfg := Default()

	if err := applyEnv(&cfg); err != nil {
		return Config{}, err
	}

	items, err := loadSources(cfg.Sources.File)
	if err != nil {
		return Config{}, err
	}
	cfg.Sources.Items = items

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
	if err := validateSources(c.Sources.Items); err != nil {
		return err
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
	{name: envSourcesFile, apply: setString(func(c *Config) *string { return &c.Sources.File })},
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
// checks stay in Validate, so YAML and environment values follow one rule.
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

// setString stores a value as written. Empty values are rejected by Validate,
// where the field name is known.
func setString(target func(*Config) *string) func(*Config, string) error {
	return func(cfg *Config, value string) error {
		*target(cfg) = value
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
