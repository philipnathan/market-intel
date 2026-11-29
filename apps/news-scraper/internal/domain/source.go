package domain

import "time"

// Source is one configured feed together with the state of its last successful
// fetch. Configuration owns the metadata columns; a crawl only writes back the
// fetch state.
type Source struct {
	// ID is the generated primary key and the only stable reference to a source.
	ID int64 `gorm:"column:id"`
	// Slug is the short stable name from configuration, unique across sources.
	Slug string `gorm:"column:slug"`
	// Name is the human-readable source name from configuration.
	Name string `gorm:"column:name"`
	// FeedURL is the RSS or Atom address. It is the natural key used to match a
	// configured source against an existing row.
	FeedURL string `gorm:"column:feed_url"`
	// SiteURL is the source's home page, stored for attribution; empty when the
	// configuration does not provide it.
	SiteURL string `gorm:"column:site_url"`
	// Language is the content language declared in configuration, not guessed.
	Language string `gorm:"column:language"`
	// Enabled tells a crawl whether to fetch this source.
	Enabled bool `gorm:"column:enabled"`
	// ETag is the ETag header of the last successful feed response, kept verbatim
	// so it can be replayed unchanged in If-None-Match. Empty means "never seen".
	ETag string `gorm:"column:etag"`
	// LastModified is the Last-Modified header kept the same way, replayed in
	// If-Modified-Since.
	LastModified string `gorm:"column:last_modified"`
	// LastFetchedAt is when the feed was last fetched successfully. It is nil
	// until the first successful fetch.
	LastFetchedAt *time.Time `gorm:"column:last_fetched_at"`
	// CreatedAt and UpdatedAt are maintained by the database and by the
	// repository; both are UTC.
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time `gorm:"column:updated_at;autoUpdateTime"`
}
