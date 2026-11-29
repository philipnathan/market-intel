package domain_test

import (
	"testing"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

func TestSentinelMessagesAndWrapping(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "not found", err: domain.ErrNotFound, want: "not found"},
		{name: "already exists", err: domain.ErrAlreadyExists, want: "already exists"},
		{name: "invalid url", err: domain.ErrInvalidURL, want: "invalid url"},
		{name: "response too large", err: domain.ErrResponseTooLarge, want: "response too large"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.want {
				t.Fatalf("message = %q, want %q", got, tt.want)
			}

			wrapped := eris.Wrap(eris.Wrap(tt.err, "repository"), "service")
			if !eris.Is(wrapped, tt.err) {
				t.Fatalf("wrapped %q does not match its sentinel with eris.Is", tt.want)
			}
		})
	}
}

func TestSentinelsDoNotMatchEachOther(t *testing.T) {
	if eris.Is(domain.ErrNotFound, domain.ErrAlreadyExists) {
		t.Fatal("ErrNotFound matched ErrAlreadyExists")
	}
	if eris.Is(nil, domain.ErrNotFound) {
		t.Fatal("nil error matched ErrNotFound")
	}
}
