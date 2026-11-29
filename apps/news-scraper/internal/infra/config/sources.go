package config

import (
	"bytes"
	"errors"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/rotisserie/eris"
	"gopkg.in/yaml.v3"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

// SourcesConfig points at the file that declares the feeds to crawl.
type SourcesConfig struct {
	// File is the YAML file holding the source list. An empty value means the
	// crawler runs without sources.
	File string
	// Items holds the feeds loaded from File. The file never sets it; the loader
	// fills it after reading File.
	Items []SourceConfig
}

// SourceConfig is one feed as declared in the sources file.
type SourceConfig struct {
	// Slug is the short stable name, unique across sources.
	Slug string `yaml:"slug"`
	// Name is the human-readable source name used in logs and attribution.
	Name string `yaml:"name"`
	// FeedURL is the RSS or Atom address and the natural key of the source.
	FeedURL string `yaml:"feed_url"`
	// SiteURL is the source's home page, used for attribution; optional.
	SiteURL string `yaml:"site_url"`
	// Language is the content language written to every article of this source.
	Language string `yaml:"language"`
	// Enabled tells a crawl whether to fetch this feed. A missing key means
	// false, so a source is only crawled when the file says so explicitly.
	Enabled bool `yaml:"enabled"`
}

// ToDomain maps a configured feed to the entity the repository stores. Only the
// configured metadata is copied; the id and the conditional-GET state belong to
// the database row and must survive a configuration refresh.
func (s SourceConfig) ToDomain() domain.Source {
	return domain.Source{
		Slug:     s.Slug,
		Name:     s.Name,
		FeedURL:  s.FeedURL,
		SiteURL:  s.SiteURL,
		Language: s.Language,
		Enabled:  s.Enabled,
	}
}

// sourcesFile mirrors the YAML document. The wrapper leaves room for
// document-level options later without reshaping the list.
type sourcesFile struct {
	Sources []SourceConfig `yaml:"sources"`
}

// loadSources reads and validates the sources file. An empty path, and the
// default path when the file is absent, both mean "no sources": a checkout
// without the file can still start the binary. A path named explicitly must
// exist, so a typo is reported instead of silently crawling nothing.
func loadSources(path string) ([]SourceConfig, error) {
	if path == "" {
		return nil, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && path == defaultSourcesFile {
			return nil, nil
		}
		return nil, eris.Wrapf(err, "read sources file %q", path)
	}

	var file sourcesFile
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&file); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		return nil, eris.Wrapf(err, "decode sources file %q", path)
	}

	if err := validateSources(file.Sources); err != nil {
		return nil, eris.Wrapf(err, "sources file %q", path)
	}

	return file.Sources, nil
}

// validateSources enforces the same rules the database enforces: one row per
// slug and per feed URL, each with the fields an article needs for attribution.
func validateSources(sources []SourceConfig) error {
	slugs := make(map[string]struct{}, len(sources))
	feedURLs := make(map[string]struct{}, len(sources))

	for i, source := range sources {
		position := "sources[" + strconv.Itoa(i) + "]"

		if strings.TrimSpace(source.Slug) == "" {
			return eris.Errorf("%s: slug must not be empty", position)
		}
		if _, ok := slugs[source.Slug]; ok {
			return eris.Errorf("%s: slug %q is used more than once", position, source.Slug)
		}
		slugs[source.Slug] = struct{}{}

		if strings.TrimSpace(source.Name) == "" {
			return eris.Errorf("source %q: name must not be empty", source.Slug)
		}
		if strings.TrimSpace(source.Language) == "" {
			return eris.Errorf("source %q: language must not be empty", source.Slug)
		}
		if err := validateHTTPURL("source "+strconv.Quote(source.Slug)+" feed_url", source.FeedURL); err != nil {
			return err
		}
		if _, ok := feedURLs[source.FeedURL]; ok {
			return eris.Errorf("source %q: feed_url %q is used more than once", source.Slug, source.FeedURL)
		}
		feedURLs[source.FeedURL] = struct{}{}

		if source.SiteURL != "" {
			if err := validateHTTPURL("source "+strconv.Quote(source.Slug)+" site_url", source.SiteURL); err != nil {
				return err
			}
		}
	}

	return nil
}

// validateHTTPURL accepts only an absolute http or https URL. The value is
// described, never echoed, because a configured URL can carry credentials.
func validateHTTPURL(field, raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return eris.Errorf("%s: must be an absolute http or https URL", field)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return eris.Errorf("%s: scheme must be http or https", field)
	}
	if parsed.Host == "" {
		return eris.Errorf("%s: must include a host", field)
	}

	return nil
}
