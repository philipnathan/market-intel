package domain_test

import (
	"context"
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
		{name: "robots disallowed", err: domain.ErrRobotsDisallowed, want: "robots.txt disallows the page"},
		{name: "unsupported content", err: domain.ErrUnsupportedContent, want: "unsupported content type"},
		{name: "no content", err: domain.ErrNoContent, want: "no article content"},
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

func TestWrappedContextCancellation(t *testing.T) {
	wrapped := eris.Wrap(eris.Wrap(context.Canceled, "fetch page"), "extract content")

	if !eris.Is(wrapped, context.Canceled) {
		t.Fatal("wrapped context.Canceled does not match context.Canceled with eris.Is")
	}
}

func TestSentinelsDoNotMatchEachOther(t *testing.T) {
	sentinels := []struct {
		name string
		err  error
	}{
		{name: "not found", err: domain.ErrNotFound},
		{name: "already exists", err: domain.ErrAlreadyExists},
		{name: "invalid url", err: domain.ErrInvalidURL},
		{name: "response too large", err: domain.ErrResponseTooLarge},
		{name: "robots disallowed", err: domain.ErrRobotsDisallowed},
		{name: "unsupported content", err: domain.ErrUnsupportedContent},
		{name: "no content", err: domain.ErrNoContent},
	}

	for i, left := range sentinels {
		for j, right := range sentinels {
			if i == j {
				continue
			}
			if eris.Is(left.err, right.err) {
				t.Errorf("%s matched %s", left.name, right.name)
			}
		}
	}

	if eris.Is(nil, domain.ErrNotFound) {
		t.Fatal("nil error matched ErrNotFound")
	}
}
