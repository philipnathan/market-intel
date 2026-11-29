package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/config"
)

// envNames lists every variable the loader reads. Tests start from a clean
// environment and restore whatever the developer had set.
var envNames = []string{
	"NEWS_SCRAPER_CONFIG",
	"NEWS_SCRAPER_APP_ENV",
	"NEWS_SCRAPER_LOG_LEVEL",
	"NEWS_SCRAPER_LOG_FORMAT",
	"NEWS_SCRAPER_DB_URL",
	"NEWS_SCRAPER_DB_MAX_OPEN_CONNS",
	"NEWS_SCRAPER_DB_MAX_IDLE_CONNS",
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

func writeConfigFile(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config file: %v", err)
	}

	return path
}

// defaultDB returns the database settings a test gets when it does not touch
// the db section, so an expected Config stays focused on the field under test.
func defaultDB() config.DBConfig {
	return config.Default().DB
}

// configWithDB returns the default configuration with only the db section
// replaced, so a validation case can focus on the database fields.
func configWithDB(db config.DBConfig) config.Config {
	cfg := config.Default()
	cfg.DB = db
	return cfg
}

func TestLoadDefaults(t *testing.T) {
	clearEnv(t)

	got, err := config.Load("")
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}
	if want := config.Default(); got != want {
		t.Fatalf("Load() = %+v, want defaults %+v", got, want)
	}
}

// TestExampleConfigLoads keeps the tracked template usable: it documents every
// key and shows the built-in defaults, so loading it must produce Default().
func TestExampleConfigLoads(t *testing.T) {
	clearEnv(t)

	got, err := config.Load("../../../configs/config.example.yaml")
	if err != nil {
		t.Fatalf("Load() of config.example.yaml returned error: %v", err)
	}
	if want := config.Default(); got != want {
		t.Fatalf("config.example.yaml = %+v, want the defaults %+v", got, want)
	}
}

func TestLoadFromFile(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    config.Config
	}{
		{
			name: "full file",
			content: `app:
  env: production
log:
  level: debug
  format: text
db:
  url: postgres://user:pass@db.example:5432/news?sslmode=disable
  max_open_conns: 20
  max_idle_conns: 4
`,
			want: config.Config{
				App: config.AppConfig{Env: "production"},
				Log: config.LogConfig{Level: "debug", Format: "text"},
				DB: config.DBConfig{
					URL:          "postgres://user:pass@db.example:5432/news?sslmode=disable",
					MaxOpenConns: 20,
					MaxIdleConns: 4,
				},
			},
		},
		{
			name:    "partial file keeps defaults",
			content: "log:\n  level: warn\n",
			want: config.Config{
				App: config.AppConfig{Env: "development"},
				Log: config.LogConfig{Level: "warn", Format: "json"},
				DB:  defaultDB(),
			},
		},
		{
			name:    "empty file keeps defaults",
			content: "",
			want:    config.Default(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnv(t)

			got, err := config.Load(writeConfigFile(t, tt.content))
			if err != nil {
				t.Fatalf("Load() returned error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestLoadEnvOverridesFileAndDefaults(t *testing.T) {
	clearEnv(t)
	path := writeConfigFile(t, `app:
  env: production
log:
  level: warn
  format: json
db:
  url: postgres://file@db:5432/news
  max_open_conns: 7
  max_idle_conns: 2
`)
	t.Setenv("NEWS_SCRAPER_APP_ENV", "test")
	t.Setenv("NEWS_SCRAPER_LOG_FORMAT", "text")
	t.Setenv("NEWS_SCRAPER_DB_URL", "postgres://env@db:5432/news?sslmode=disable")
	t.Setenv("NEWS_SCRAPER_DB_MAX_OPEN_CONNS", "20")
	t.Setenv("NEWS_SCRAPER_DB_MAX_IDLE_CONNS", "10")

	got, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}
	want := config.Config{
		App: config.AppConfig{Env: "test"},
		Log: config.LogConfig{Level: "warn", Format: "text"},
		DB: config.DBConfig{
			URL:          "postgres://env@db:5432/news?sslmode=disable",
			MaxOpenConns: 20,
			MaxIdleConns: 10,
		},
	}
	if got != want {
		t.Fatalf("Load() = %+v, want %+v", got, want)
	}
}

func TestLoadUsesConfigPathFromEnv(t *testing.T) {
	clearEnv(t)
	t.Setenv("NEWS_SCRAPER_CONFIG", writeConfigFile(t, "app:\n  env: test\n"))

	got, err := config.Load("")
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}
	if got.App.Env != "test" {
		t.Fatalf("app.env = %q, want %q from NEWS_SCRAPER_CONFIG", got.App.Env, "test")
	}
}

func TestLoadFlagPathWinsOverEnvPath(t *testing.T) {
	clearEnv(t)
	t.Setenv("NEWS_SCRAPER_CONFIG", writeConfigFile(t, "app:\n  env: test\n"))
	flagPath := writeConfigFile(t, "app:\n  env: production\n")

	got, err := config.Load(flagPath)
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}
	if got.App.Env != "production" {
		t.Fatalf("app.env = %q, want %q from the explicit path", got.App.Env, "production")
	}
}

func TestLoadMissingExplicitFile(t *testing.T) {
	clearEnv(t)

	path := filepath.Join(t.TempDir(), "missing.yaml")
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("Load() returned nil error for a missing explicit file")
	}
	if !strings.Contains(err.Error(), "read config file") {
		t.Fatalf("error = %q, want a read config file message", err)
	}
}

func TestLoadMissingEnvConfigPath(t *testing.T) {
	clearEnv(t)
	t.Setenv("NEWS_SCRAPER_CONFIG", filepath.Join(t.TempDir(), "missing.yaml"))

	_, err := config.Load("")
	if err == nil {
		t.Fatal("Load() returned nil error for a missing NEWS_SCRAPER_CONFIG file")
	}
	if !strings.Contains(err.Error(), "read config file") {
		t.Fatalf("error = %q, want a read config file message", err)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name    string
		content string
		env     map[string]string
		wantErr []string
	}{
		{
			name:    "unknown key",
			content: "log:\n  levl: debug\n",
			wantErr: []string{"levl"},
		},
		{
			name:    "malformed yaml",
			content: "log: [\n",
			wantErr: []string{"decode config file"},
		},
		{
			name:    "invalid yaml app.env",
			content: "app:\n  env: staging\n",
			wantErr: []string{"app.env", "staging"},
		},
		{
			name:    "invalid yaml log.level",
			content: "log:\n  level: trace\n",
			wantErr: []string{"log.level", "trace"},
		},
		{
			name:    "invalid yaml log.format",
			content: "log:\n  format: xml\n",
			wantErr: []string{"log.format", "xml"},
		},
		{
			name:    "invalid yaml db.url scheme",
			content: "db:\n  url: mysql://user:pass@localhost/news\n",
			wantErr: []string{"db.url", "scheme"},
		},
		{
			name:    "empty yaml db.url",
			content: "db:\n  url: \"\"\n",
			wantErr: []string{"db.url", "must not be empty"},
		},
		{
			name:    "yaml db.url without host",
			content: "db:\n  url: postgres:///news\n",
			wantErr: []string{"db.url", "host"},
		},
		{
			name:    "yaml max_open_conns zero",
			content: "db:\n  max_open_conns: 0\n",
			wantErr: []string{"db.max_open_conns"},
		},
		{
			name:    "yaml max_idle_conns above max_open_conns",
			content: "db:\n  max_idle_conns: 11\n",
			wantErr: []string{"db.max_idle_conns"},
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
			name:    "invalid env wins over valid file",
			content: "app:\n  env: production\n",
			env:     map[string]string{"NEWS_SCRAPER_APP_ENV": "staging"},
			wantErr: []string{"NEWS_SCRAPER_APP_ENV", "staging"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnv(t)
			for name, value := range tt.env {
				t.Setenv(name, value)
			}

			_, err := config.Load(writeConfigFile(t, tt.content))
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
		cfg     config.Config
		wantErr string
	}{
		{
			name: "defaults",
			cfg:  config.Default(),
		},
		{
			name: "production with text log",
			cfg: config.Config{
				App: config.AppConfig{Env: "production"},
				Log: config.LogConfig{Level: "error", Format: "text"},
				DB:  defaultDB(),
			},
		},
		{
			name: "empty app.env",
			cfg: config.Config{
				App: config.AppConfig{Env: ""},
				Log: config.LogConfig{Level: "info", Format: "json"},
				DB:  defaultDB(),
			},
			wantErr: "app.env",
		},
		{
			name: "unknown log level",
			cfg: config.Config{
				App: config.AppConfig{Env: "development"},
				Log: config.LogConfig{Level: "verbose", Format: "json"},
				DB:  defaultDB(),
			},
			wantErr: "log.level",
		},
		{
			name: "unknown log format",
			cfg: config.Config{
				App: config.AppConfig{Env: "development"},
				Log: config.LogConfig{Level: "info", Format: "xml"},
				DB:  defaultDB(),
			},
			wantErr: "log.format",
		},
		{
			name:    "empty db.url",
			cfg:     configWithDB(config.DBConfig{URL: "", MaxOpenConns: 10, MaxIdleConns: 5}),
			wantErr: "db.url",
		},
		{
			name:    "db.url with a foreign scheme",
			cfg:     configWithDB(config.DBConfig{URL: "mysql://localhost/news", MaxOpenConns: 10, MaxIdleConns: 5}),
			wantErr: "db.url",
		},
		{
			name:    "db.url without host",
			cfg:     configWithDB(config.DBConfig{URL: "postgres:///news", MaxOpenConns: 10, MaxIdleConns: 5}),
			wantErr: "db.url",
		},
		{
			name:    "db.url without database name",
			cfg:     configWithDB(config.DBConfig{URL: "postgres://localhost:5432/", MaxOpenConns: 10, MaxIdleConns: 5}),
			wantErr: "db.url",
		},
		{
			name:    "max_open_conns zero",
			cfg:     configWithDB(config.DBConfig{URL: testDBURL, MaxOpenConns: 0, MaxIdleConns: 0}),
			wantErr: "db.max_open_conns",
		},
		{
			name:    "max_idle_conns negative",
			cfg:     configWithDB(config.DBConfig{URL: testDBURL, MaxOpenConns: 10, MaxIdleConns: -1}),
			wantErr: "db.max_idle_conns",
		},
		{
			name:    "max_idle_conns above max_open_conns",
			cfg:     configWithDB(config.DBConfig{URL: testDBURL, MaxOpenConns: 10, MaxIdleConns: 11}),
			wantErr: "db.max_idle_conns",
		},
		{
			name: "max_idle_conns equal to max_open_conns",
			cfg:  configWithDB(config.DBConfig{URL: testDBURL, MaxOpenConns: 10, MaxIdleConns: 10}),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()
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

	got, err := config.Load("")
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}
	want := config.Config{
		App: config.AppConfig{Env: "production"},
		Log: config.LogConfig{Level: "error", Format: "text"},
		DB: config.DBConfig{
			URL:          testDBURL,
			MaxOpenConns: 25,
			MaxIdleConns: 12,
		},
	}
	if got != want {
		t.Fatalf("Load() = %+v, want %+v", got, want)
	}
}
