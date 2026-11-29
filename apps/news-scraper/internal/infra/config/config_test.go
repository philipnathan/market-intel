package config_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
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
	"NEWS_SCRAPER_SOURCES_FILE",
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

func writeFile(t *testing.T, name, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}

	return path
}

// assertConfig compares whole configurations. Config holds the loaded source
// list, so it cannot be compared with ==.
func assertConfig(t *testing.T, got, want config.Config) {
	t.Helper()

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Load() = %+v, want %+v", got, want)
	}
}

// sourceYAML returns one sources-file entry. Tests replace single fields to
// keep the invalid cases focused.
func sourceYAML(slug, name, feedURL, siteURL, language, enabled string) string {
	return fmt.Sprintf(`  - slug: %q
    name: %q
    feed_url: %q
    site_url: %q
    language: %q
    enabled: %s
`, slug, name, feedURL, siteURL, language, enabled)
}

// validSource returns a source that passes validation, so a test only has to
// change the field under test.
func validSource(slug string) config.SourceConfig {
	return config.SourceConfig{
		Slug:     slug,
		Name:     "Source " + slug,
		FeedURL:  "https://" + slug + ".example/feed.xml",
		SiteURL:  "https://" + slug + ".example",
		Language: "en",
		Enabled:  true,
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

func TestLoadSourcesFile(t *testing.T) {
	clearEnv(t)

	sources := writeFile(t, "sources.yaml", `sources:
`+sourceYAML("alpha", "Alpha", "https://alpha.example/feed.xml", "https://alpha.example", "id", "true")+
		sourceYAML("beta", "Beta", "https://beta.example/feed.xml", "", "en", "false"))
	t.Setenv("NEWS_SCRAPER_SOURCES_FILE", sources)

	got, err := config.Load()
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}

	want := []config.SourceConfig{
		{Slug: "alpha", Name: "Alpha", FeedURL: "https://alpha.example/feed.xml", SiteURL: "https://alpha.example", Language: "id", Enabled: true},
		{Slug: "beta", Name: "Beta", FeedURL: "https://beta.example/feed.xml", Language: "en", Enabled: false},
	}
	if !reflect.DeepEqual(got.Sources.Items, want) {
		t.Fatalf("sources = %+v, want %+v", got.Sources.Items, want)
	}

	entity := got.Sources.Items[0].ToDomain()
	wantEntity := domain.Source{
		Slug:     "alpha",
		Name:     "Alpha",
		FeedURL:  "https://alpha.example/feed.xml",
		SiteURL:  "https://alpha.example",
		Language: "id",
		Enabled:  true,
	}
	if !reflect.DeepEqual(entity, wantEntity) {
		t.Fatalf("ToDomain() = %+v, want %+v", entity, wantEntity)
	}
}

// TestTrackedSourcesFile keeps the file that ships with the app loadable: its
// slugs and feed URLs must stay unique and valid as sources are added.
func TestTrackedSourcesFile(t *testing.T) {
	clearEnv(t)
	t.Setenv("NEWS_SCRAPER_SOURCES_FILE", "../../../configs/sources.yaml")

	got, err := config.Load()
	if err != nil {
		t.Fatalf("Load() of configs/sources.yaml returned error: %v", err)
	}
	if len(got.Sources.Items) < 12 {
		t.Fatalf("loaded %d sources, want at least the 12 ANTARA feeds", len(got.Sources.Items))
	}

	bySlug := make(map[string]config.SourceConfig, len(got.Sources.Items))
	for _, item := range got.Sources.Items {
		bySlug[item.Slug] = item
	}
	terkini, ok := bySlug["antara-terkini"]
	if !ok {
		t.Fatal("configs/sources.yaml does not contain antara-terkini")
	}
	if terkini.FeedURL != "https://www.antaranews.com/rss/terkini.xml" || terkini.Language != "id" || !terkini.Enabled {
		t.Fatalf("antara-terkini = %+v, want the enabled ANTARA feed in Indonesian", terkini)
	}
}

func TestLoadFeedAndSourcesEnv(t *testing.T) {
	clearEnv(t)

	sources := writeFile(t, "sources.yaml", "sources:\n"+
		sourceYAML("gamma", "Gamma", "https://gamma.example/feed.xml", "", "en", "true"))
	t.Setenv("NEWS_SCRAPER_FEED_TIMEOUT", "45s")
	t.Setenv("NEWS_SCRAPER_FEED_MAX_BODY_BYTES", "524288")
	t.Setenv("NEWS_SCRAPER_SOURCES_FILE", sources)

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
	if len(got.Sources.Items) != 1 || got.Sources.Items[0].Slug != "gamma" {
		t.Fatalf("sources = %+v, want the one entry from NEWS_SCRAPER_SOURCES_FILE", got.Sources.Items)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name    string
		sources string
		env     map[string]string
		wantErr []string
	}{
		{
			name: "unknown key in the sources file",
			sources: "sources:\n  - slug: alpha\n    name: Alpha\n" +
				"    feed_url: https://alpha.example/feed.xml\n    language: en\n    enabled: true\n    extra: 1\n",
			wantErr: []string{"extra"},
		},
		{
			name:    "malformed sources file",
			sources: "sources: [\n",
			wantErr: []string{"decode sources file"},
		},
		{
			name:    "source without a slug",
			sources: "sources:\n" + sourceYAML("", "Alpha", "https://alpha.example/feed.xml", "", "en", "true"),
			wantErr: []string{"slug must not be empty"},
		},
		{
			name:    "source without a name",
			sources: "sources:\n" + sourceYAML("alpha", "", "https://alpha.example/feed.xml", "", "en", "true"),
			wantErr: []string{"name must not be empty"},
		},
		{
			name:    "source without a language",
			sources: "sources:\n" + sourceYAML("alpha", "Alpha", "https://alpha.example/feed.xml", "", "", "true"),
			wantErr: []string{"language must not be empty"},
		},
		{
			name:    "source with an invalid feed url",
			sources: "sources:\n" + sourceYAML("alpha", "Alpha", "not-a-url", "", "en", "true"),
			wantErr: []string{"feed_url", "http"},
		},
		{
			name:    "source with an invalid site url",
			sources: "sources:\n" + sourceYAML("alpha", "Alpha", "https://alpha.example/feed.xml", "ftp://alpha.example", "en", "true"),
			wantErr: []string{"site_url", "http"},
		},
		{
			name: "duplicate slug",
			sources: "sources:\n" +
				sourceYAML("alpha", "Alpha", "https://alpha.example/feed.xml", "", "en", "true") +
				sourceYAML("alpha", "Alpha two", "https://alpha2.example/feed.xml", "", "en", "true"),
			wantErr: []string{"slug", "used more than once"},
		},
		{
			name: "duplicate feed url",
			sources: "sources:\n" +
				sourceYAML("alpha", "Alpha", "https://alpha.example/feed.xml", "", "en", "true") +
				sourceYAML("beta", "Beta", "https://alpha.example/feed.xml", "", "en", "true"),
			wantErr: []string{"feed_url", "used more than once"},
		},
		{
			name:    "missing explicit sources file",
			env:     map[string]string{"NEWS_SCRAPER_SOURCES_FILE": "/nonexistent/sources.yaml"},
			wantErr: []string{"read sources file"},
		},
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

			env := tt.env
			if tt.sources != "" {
				if env == nil {
					env = map[string]string{}
				}
				env["NEWS_SCRAPER_SOURCES_FILE"] = writeFile(t, "sources.yaml", tt.sources)
			}
			for name, value := range env {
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
			name: "duplicate source slug",
			prepare: func(cfg *config.Config) {
				cfg.Sources.Items = []config.SourceConfig{validSource("alpha"), validSource("alpha")}
			},
			wantErr: "slug",
		},
		{
			name: "duplicate source feed url",
			prepare: func(cfg *config.Config) {
				second := validSource("beta")
				second.FeedURL = "https://alpha.example/feed.xml"
				cfg.Sources.Items = []config.SourceConfig{validSource("alpha"), second}
			},
			wantErr: "feed_url",
		},
		{
			name: "source without a name",
			prepare: func(cfg *config.Config) {
				broken := validSource("alpha")
				broken.Name = ""
				cfg.Sources.Items = []config.SourceConfig{broken}
			},
			wantErr: "name",
		},
		{
			name: "source with a relative feed url",
			prepare: func(cfg *config.Config) {
				broken := validSource("alpha")
				broken.FeedURL = "/feed.xml"
				cfg.Sources.Items = []config.SourceConfig{broken}
			},
			wantErr: "feed_url",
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
