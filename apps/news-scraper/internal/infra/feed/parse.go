package feed

import (
	"bytes"
	"time"

	"github.com/mmcdole/gofeed"
	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

// Parse turns a fetched feed document into domain items. The feed URL is only
// used to name the feed in an error; nothing here performs I/O.
//
// An item without a link is skipped because the canonical URL is the
// deduplication key and cannot be derived without one. An item whose link
// cannot be normalized is kept with an empty CanonicalURL, so the caller can
// count it instead of losing it silently.
func Parse(feedURL string, data []byte) ([]domain.FeedItem, error) {
	parsed, err := gofeed.NewParser().Parse(bytes.NewReader(data))
	if err != nil {
		return nil, eris.Wrapf(err, "parse feed %s", displayURL(feedURL))
	}

	items := make([]domain.FeedItem, 0, len(parsed.Items))
	for _, item := range parsed.Items {
		if item.Link == "" {
			continue
		}

		parsedItem := domain.FeedItem{
			GUID:        item.GUID,
			URL:         item.Link,
			Title:       item.Title,
			Author:      itemAuthor(item),
			Summary:     item.Description,
			Content:     item.Content,
			PublishedAt: itemPublishedAt(item),
		}
		if canonical, err := domain.CanonicalURL(item.Link); err == nil {
			parsedItem.CanonicalURL = canonical
		}

		items = append(items, parsedItem)
	}

	return items, nil
}

// itemAuthor returns the first named author, falling back to the deprecated
// single author field that older feeds still use.
func itemAuthor(item *gofeed.Item) string {
	for _, author := range item.Authors {
		if author != nil && author.Name != "" {
			return author.Name
		}
	}
	if item.Author != nil {
		return item.Author.Name
	}

	return ""
}

// itemPublishedAt prefers the publication date and falls back to the update
// date. The result is always UTC; nil means the feed gave no usable date.
func itemPublishedAt(item *gofeed.Item) *time.Time {
	published := item.PublishedParsed
	if published == nil {
		published = item.UpdatedParsed
	}
	if published == nil {
		return nil
	}

	utc := published.UTC()

	return &utc
}
