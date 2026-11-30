package feed

import (
	"context"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

// Read performs one conditional fetch and parses a 200 answer. An unchanged
// feed is a result with NotModified set, not an error, so a crawl can record
// the check and stop that source. Validators are returned only with a
// successful parse; the caller stores them after it has the items.
func (c *Client) Read(ctx context.Context, feedURL, etag, lastModified string) (domain.FeedResult, error) {
	response, err := c.Fetch(ctx, Request{URL: feedURL, ETag: etag, LastModified: lastModified})
	if err != nil {
		return domain.FeedResult{}, err
	}

	result := domain.FeedResult{
		NotModified:  response.NotModified,
		ETag:         response.ETag,
		LastModified: response.LastModified,
	}
	if response.NotModified {
		return result, nil
	}

	items, err := Parse(feedURL, response.Body)
	if err != nil {
		return domain.FeedResult{}, err
	}
	result.Items = items

	return result, nil
}
