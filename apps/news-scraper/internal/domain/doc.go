// Package domain holds the crawler's core vocabulary: its entities, the
// sentinel errors that describe how operations fail, and the pure rules that
// define what the data means. It imports nothing from this project, so every
// layer can depend on it.
//
// The files are grouped by concern:
//
//   - article.go and source.go hold the persisted entities. Their persistence
//     tags are plain struct tags, so the package does not import a database
//     library.
//   - feed_item.go holds FeedItem, one entry parsed from a feed before it
//     becomes an Article.
//   - errors.go holds the sentinel errors, matched with eris.Is.
//   - canonical_url.go turns a link into the normalized form that deduplication
//     compares.
//
// Anything that talks to the network, the database or the clock belongs to
// another package; a value transformation that encodes a business rule belongs
// here.
package domain
