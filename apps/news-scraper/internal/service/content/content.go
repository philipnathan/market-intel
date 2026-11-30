package content

import (
	"context"
	"unicode/utf8"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/htmltext"
)

// Resolver applies the feed-versus-page policy for one feed item.
type Resolver struct {
	pages               PageExtractor
	minFeedContentChars int
}

// New returns a Resolver. It stores its dependencies and performs no I/O.
func New(pages PageExtractor, minFeedContentChars int) *Resolver {
	return &Resolver{
		pages:               pages,
		minFeedContentChars: minFeedContentChars,
	}
}

// Resolve returns the fullest plain text available for one item. Feed content
// at or above the threshold is used without a page request. Otherwise the page
// is extracted and the longer of page and feed text wins, so a paywall or a
// JavaScript stub cannot replace a fuller feed body. When the page fails, the
// feed text is the fallback; summary is never promoted to content. The error
// belongs to this item only and keeps the page failure in its chain.
func (r *Resolver) Resolve(ctx context.Context, item domain.FeedItem, selector string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	feedText := htmltext.PlainText(item.Content)
	if r.minFeedContentChars > 0 && utf8.RuneCountInString(feedText) >= r.minFeedContentChars {
		return feedText, nil
	}

	label := itemLabel(item)
	if item.CanonicalURL == "" {
		if feedText != "" {
			return feedText, nil
		}

		return "", eris.Wrapf(domain.ErrNoContent, "resolve %q: no canonical url and no feed content", label)
	}

	pageText, pageErr := r.pages.Extract(ctx, item.CanonicalURL, selector)
	if err := ctx.Err(); err != nil {
		return "", err
	}

	pageText = htmltext.Normalize(pageText)
	if pageErr == nil && pageText != "" {
		if feedText == "" || utf8.RuneCountInString(pageText) > utf8.RuneCountInString(feedText) {
			return pageText, nil
		}

		return feedText, nil
	}

	if feedText != "" {
		return feedText, nil
	}
	if pageErr != nil {
		return "", eris.Wrapf(pageErr, "resolve %q", label)
	}

	return "", eris.Wrapf(domain.ErrNoContent, "resolve %q: no article content", label)
}

// itemLabel names the item in an error without echoing credentials. Canonical
// URLs have already dropped userinfo; the title is the fallback.
func itemLabel(item domain.FeedItem) string {
	if item.CanonicalURL != "" {
		return item.CanonicalURL
	}
	if item.Title != "" {
		return item.Title
	}

	return "feed item"
}
