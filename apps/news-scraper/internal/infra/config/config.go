// Package config loads the application configuration from built-in defaults,
// an optional YAML file and environment variables.
//
// The order is fixed: defaults, then the YAML file, then the environment, and
// finally validation. A value set in more than one place follows the most
// specific source, and a bad value fails at startup instead of surfacing much
// later during a crawl.
package config

import (
	"bytes"
	"errors"
	"io"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/rotisserie/eris"
	"gopkg.in/yaml.v3"
)

const (
	envConfigPath     = "NEWS_SCRAPER_CONFIG"
	envAppEnv         = "NEWS_SCRAPER_APP_ENV"
	envLogLevel       = "NEWS_SCRAPER_LOG_LEVEL"
	envLogFormat      = "NEWS_SCRAPER_LOG_FORMAT"
	envDBURL          = "NEWS_SCRAPER_DB_URL"
	envDBMaxOpenConns = "NEWS_SCRAPER_DB_MAX_OPEN_CONNS"
	envDBMaxIdleConns = "NEWS_SCRAPER_DB_MAX_IDLE_CONNS"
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
)

var (
	appEnvs    = []string{"development", "test", "production"}
	logLevels  = []string{"debug", "info", "warn", "error"}
	logFormats = []string{"json", "text"}
)

// Config is the complete configuration of the crawler.
type Config struct {
	App AppConfig `yaml:"app"`
	Log LogConfig `yaml:"log"`
	DB  DBConfig  `yaml:"db"`
}

// AppConfig describes the running application.
type AppConfig struct {
	// Env is the deployment environment: development, test or production.
	Env string `yaml:"env"`
}

// LogConfig describes the structured logger.
type LogConfig struct {
	// Level is the minimum level that is written: debug, info, warn or error.
	Level string `yaml:"level"`
	// Format is the output encoding: json or text.
	Format string `yaml:"format"`
}

// DBConfig describes the PostgreSQL connection pool.
type DBConfig struct {
	// URL is the PostgreSQL connection string.
	URL string `yaml:"url"`
	// MaxOpenConns is the maximum number of open connections in the pool.
	MaxOpenConns int `yaml:"max_open_conns"`
	// MaxIdleConns is the maximum number of idle connections kept in the pool.
	MaxIdleConns int `yaml:"max_idle_conns"`
}

// Default returns the configuration used when no file and no environment
// variable is present.
func Default() Config {
	return Config{
		App: AppConfig{Env: defaultAppEnv},
		Log: LogConfig{Level: defaultLogLevel, Format: defaultLogFormat},
		DB: DBConfig{
			URL:          defaultDBURL,
			MaxOpenConns: defaultDBMaxOpenConns,
			MaxIdleConns: defaultDBMaxIdleConns,
		},
	}
}

// Load builds a Config from defaults, the YAML file at path and the
// environment. An empty path falls back to NEWS_SCRAPER_CONFIG; when that is
// empty too, no file is read and the defaults stay in place.
func Load(path string) (Config, error) {
	cfg := Default()

	if path == "" {
		path = os.Getenv(envConfigPath)
	}
	if path != "" {
		if err := loadFile(path, &cfg); err != nil {
			return Config{}, err
		}
	}
	if err := applyEnv(&cfg); err != nil {
		return Config{}, err
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

// Validate reports the first value that is not allowed, naming the field so a
// typo in the YAML file is easy to find.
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

// loadFile decodes the YAML file into cfg. Unknown keys are rejected, because a
// misspelled key would otherwise be ignored and the default would silently win.
// An empty file leaves the defaults untouched.
func loadFile(path string, cfg *Config) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return eris.Wrapf(err, "read config file %q", path)
	}

	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(cfg); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return eris.Wrapf(err, "decode config file %q", path)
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

// checkAllowed returns an error that names the field, the rejected value and
// the values the field accepts.
func checkAllowed(field, value string, allowed []string) error {
	if slices.Contains(allowed, value) {
		return nil
	}

	return eris.Errorf("%s: %q is invalid; accepted values: %s", field, value, strings.Join(allowed, ", "))
}
