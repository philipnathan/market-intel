package domain

import "time"

// FeedItem is one entry as it appears in an RSS or Atom feed, before it becomes
// an Article. It is a parse result, so it carries no persistence tags and no
// source metadata: the crawler fills the source id and the language when it
// writes the item.
type FeedItem struct {
	// GUID is the feed's own identifier, kept verbatim when present. Feeds reuse
	// or omit it, so it never decides whether an item is a duplicate.
	GUID string
	// URL is the link exactly as the feed carries it, kept for debugging and for
	// the stored article record.
	URL string
	// CanonicalURL is URL in normalized form, the value deduplication compares.
	// It is empty when the link cannot be normalized, and such an item is
	// skipped instead of being stored.
	CanonicalURL string
	// Title is the entry headline as the feed publishes it.
	Title string
	// Author is the byline the feed publishes; empty when the feed has none.
	Author string
	// Summary is the feed's short description, usually a sentence or two.
	Summary string
	// Content is the entry body as the feed publishes it, often HTML. It is empty
	// when the feed carries only a summary; whether that is enough or the article
	// page must be downloaded is decided by the extraction step.
	Content string
	// PublishedAt is when the entry was published, in UTC, or nil when the feed
	// gives no usable date.
	PublishedAt *time.Time
}

// FeedResult is the outcome of one feed read: the conditional-GET validators to
// store and the parsed items, or NotModified when the server answered 304.
// Validators belong to a successful parse, so a broken feed is not skipped by a
// later 304.
type FeedResult struct {
	// NotModified is true for a 304; Items is then empty.
	NotModified bool
	// ETag and LastModified are the validators to store. They come from the
	// response when present and are carried over from the request otherwise.
	ETag         string
	LastModified string
	// Items are the parsed entries of a 200 response.
	Items []FeedItem
}
