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
	"os"
	"slices"
	"strings"

	"github.com/rotisserie/eris"
	"gopkg.in/yaml.v3"
)

const (
	envConfigPath = "NEWS_SCRAPER_CONFIG"
	envAppEnv     = "NEWS_SCRAPER_APP_ENV"
	envLogLevel   = "NEWS_SCRAPER_LOG_LEVEL"
	envLogFormat  = "NEWS_SCRAPER_LOG_FORMAT"
)

const (
	defaultAppEnv    = "development"
	defaultLogLevel  = "info"
	defaultLogFormat = "json"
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

// Default returns the configuration used when no file and no environment
// variable is present.
func Default() Config {
	return Config{
		App: AppConfig{Env: defaultAppEnv},
		Log: LogConfig{Level: defaultLogLevel, Format: defaultLogFormat},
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
	return checkAllowed("log.format", c.Log.Format, logFormats)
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
	name    string
	field   string
	allowed []string
	set     func(*Config, string)
}

var envBindings = []envBinding{
	{name: envAppEnv, field: "app.env", allowed: appEnvs, set: func(c *Config, value string) { c.App.Env = value }},
	{name: envLogLevel, field: "log.level", allowed: logLevels, set: func(c *Config, value string) { c.Log.Level = value }},
	{name: envLogFormat, field: "log.format", allowed: logFormats, set: func(c *Config, value string) { c.Log.Format = value }},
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
		if err := checkAllowed(binding.field, value, binding.allowed); err != nil {
			return eris.Wrapf(err, "environment variable %s", binding.name)
		}
		binding.set(cfg, value)
	}

	return nil
}

// checkAllowed returns an error that names the field, the rejected value and
// the values the field accepts.
func checkAllowed(field, value string, allowed []string) error {
	if slices.Contains(allowed, value) {
		return nil
	}

	return eris.Errorf("%s: %q is invalid; accepted values: %s", field, value, strings.Join(allowed, ", "))
}
