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
}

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

func TestLoadFromFile(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    config.Config
	}{
		{
			name:    "full file",
			content: "app:\n  env: production\nlog:\n  level: debug\n  format: text\n",
			want: config.Config{
				App: config.AppConfig{Env: "production"},
				Log: config.LogConfig{Level: "debug", Format: "text"},
			},
		},
		{
			name:    "partial file keeps defaults",
			content: "log:\n  level: warn\n",
			want: config.Config{
				App: config.AppConfig{Env: "development"},
				Log: config.LogConfig{Level: "warn", Format: "json"},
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
	path := writeConfigFile(t, "app:\n  env: production\nlog:\n  level: warn\n  format: json\n")
	t.Setenv("NEWS_SCRAPER_APP_ENV", "test")
	t.Setenv("NEWS_SCRAPER_LOG_FORMAT", "text")

	got, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}
	want := config.Config{
		App: config.AppConfig{Env: "test"},
		Log: config.LogConfig{Level: "warn", Format: "text"},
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
			},
		},
		{
			name: "empty app.env",
			cfg: config.Config{
				App: config.AppConfig{Env: ""},
				Log: config.LogConfig{Level: "info", Format: "json"},
			},
			wantErr: "app.env",
		},
		{
			name: "unknown log level",
			cfg: config.Config{
				App: config.AppConfig{Env: "development"},
				Log: config.LogConfig{Level: "verbose", Format: "json"},
			},
			wantErr: "log.level",
		},
		{
			name: "unknown log format",
			cfg: config.Config{
				App: config.AppConfig{Env: "development"},
				Log: config.LogConfig{Level: "info", Format: "xml"},
			},
			wantErr: "log.format",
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

	got, err := config.Load("")
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}
	want := config.Config{
		App: config.AppConfig{Env: "production"},
		Log: config.LogConfig{Level: "error", Format: "text"},
	}
	if got != want {
		t.Fatalf("Load() = %+v, want %+v", got, want)
	}
}
