package config_test

import (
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
	assertConfig(t, got, want)
}
