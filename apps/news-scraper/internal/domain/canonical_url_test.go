package domain_test

import (
	"strings"
	"testing"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

func TestCanonicalURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "already canonical url",
			raw:  "https://example.com/news/article",
			want: "https://example.com/news/article",
		},
		{
			name: "lowercases scheme and host but keeps the path",
			raw:  "HTTPS://Example.COM/News/Article",
			want: "https://example.com/News/Article",
		},
		{
			name: "drops the default https port",
			raw:  "https://example.com:443/news",
			want: "https://example.com/news",
		},
		{
			name: "drops the default http port",
			raw:  "http://example.com:80/news",
			want: "http://example.com/news",
		},
		{
			name: "keeps a non-default https port",
			raw:  "https://example.com:8443/news",
			want: "https://example.com:8443/news",
		},
		{
			name: "keeps a non-default http port and the root path",
			raw:  "http://example.com:8080",
			want: "http://example.com:8080/",
		},
		{
			name: "drops the fragment",
			raw:  "https://example.com/news#comments",
			want: "https://example.com/news",
		},
		{
			name: "drops every tracking parameter",
			raw:  "https://example.com/news?utm_source=a&utm_medium=b&utm_campaign=c&utm_term=d&utm_content=e&fbclid=f&gclid=g&mc_cid=h&mc_eid=i&igshid=j&yclid=k",
			want: "https://example.com/news",
		},
		{
			name: "keeps a meaningful parameter next to a tracking one",
			raw:  "https://example.com/news?id=123&utm_source=feed",
			want: "https://example.com/news?id=123",
		},
		{
			name: "sorts parameters by name",
			raw:  "https://example.com/news?b=2&a=1",
			want: "https://example.com/news?a=1&b=2",
		},
		{
			name: "sorts repeated values of one parameter",
			raw:  "https://example.com/news?tag=z&tag=a",
			want: "https://example.com/news?tag=a&tag=z",
		},
		{
			name: "sorts mixed parameters and values",
			raw:  "https://example.com/news?id=2&id=1&a=3",
			want: "https://example.com/news?a=3&id=1&id=2",
		},
		{
			name: "drops an empty query",
			raw:  "https://example.com/news?",
			want: "https://example.com/news",
		},
		{
			name: "keeps the bare host as the root path",
			raw:  "https://example.com",
			want: "https://example.com/",
		},
		{
			name: "keeps the root path",
			raw:  "https://example.com/",
			want: "https://example.com/",
		},
		{
			name: "strips a trailing slash",
			raw:  "https://example.com/news/",
			want: "https://example.com/news",
		},
		{
			name: "strips a trailing slash without changing the path case",
			raw:  "https://example.com/News/",
			want: "https://example.com/News",
		},
		{
			name: "strips the fragment and the slash together",
			raw:  "https://example.com/News/?utm_source=feed#top",
			want: "https://example.com/News",
		},
		{
			name: "preserves an escaped path",
			raw:  "https://example.com/a%20b",
			want: "https://example.com/a%20b",
		},
		{
			name: "encodes a decoded query value",
			raw:  "https://example.com/news?q=hello%20world",
			want: "https://example.com/news?q=hello+world",
		},
		{
			name: "drops credentials",
			raw:  "https://user:secret@example.com/news",
			want: "https://example.com/news",
		},
		{
			name: "keeps an ipv6 host and drops its default port",
			raw:  "https://[2001:DB8::1]:443/news",
			want: "https://[2001:db8::1]/news",
		},
		{
			name: "keeps an ipv6 host and a non-default port",
			raw:  "https://[2001:db8::1]:8443/news",
			want: "https://[2001:db8::1]:8443/news",
		},
		{
			name: "keeps a unicode host in lowercase",
			raw:  "https://München.example/news",
			want: "https://münchen.example/news",
		},
		{
			name: "normalizes a real antaranews link",
			raw:  "https://www.antaranews.com/berita/123456/contoh-berita/?utm_source=rss&utm_medium=referral#komentar",
			want: "https://www.antaranews.com/berita/123456/contoh-berita",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.CanonicalURL(tt.raw)
			if err != nil {
				t.Fatalf("CanonicalURL(%q) returned an error: %v", tt.raw, err)
			}
			if got != tt.want {
				t.Fatalf("CanonicalURL(%q) = %q, want %q", tt.raw, got, tt.want)
			}

			again, err := domain.CanonicalURL(got)
			if err != nil {
				t.Fatalf("CanonicalURL(%q) is not stable: %v", got, err)
			}
			if again != got {
				t.Fatalf("CanonicalURL(%q) = %q on the second pass, want %q", got, again, got)
			}
		})
	}
}

func TestCanonicalURLRejectsInvalidInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
	}{
		{name: "empty string", raw: ""},
		{name: "only spaces", raw: "   "},
		{name: "relative url", raw: "example.com/news"},
		{name: "absolute path", raw: "/news/article"},
		{name: "javascript scheme", raw: "javascript:alert(1)"},
		{name: "ftp scheme", raw: "ftp://example.com/feed"},
		{name: "no host", raw: "https:///news/article"},
		{name: "empty authority", raw: "http://"},
		{name: "missing scheme", raw: "://example.com/news"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.CanonicalURL(tt.raw)
			if err == nil {
				t.Fatalf("CanonicalURL(%q) = %q, want an error", tt.raw, got)
			}
			if got != "" {
				t.Fatalf("CanonicalURL(%q) returned %q together with an error", tt.raw, got)
			}
			if !eris.Is(err, domain.ErrInvalidURL) {
				t.Fatalf("CanonicalURL(%q) error does not match ErrInvalidURL: %v", tt.raw, err)
			}
		})
	}
}

func TestCanonicalURLErrorDoesNotEchoCredentials(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
	}{
		{name: "scheme rejected", raw: "ftp://user:secret@example.com/news"},
		{name: "host missing", raw: "https://user:secret@/news"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := domain.CanonicalURL(tt.raw)
			if err == nil {
				t.Fatalf("CanonicalURL(%q) returned no error", tt.raw)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatalf("error message leaks the password: %v", err)
			}
		})
	}
}
