package domain

import "time"

// Article is one stored article: the fields the feed provides, the text
// extracted from the article page, and the fields a later categorization step
// fills in.
type Article struct {
	// ID is the generated primary key.
	ID int64 `gorm:"column:id"`
	// SourceID is the feed the article came from. Together with CanonicalURL it
	// is the deduplication key, enforced by a database constraint.
	SourceID int64 `gorm:"column:source_id"`
	// GUID is the feed's own identifier, stored when present. Feeds reuse or omit
	// it, so it is not part of the uniqueness rule.
	GUID string `gorm:"column:guid"`
	// URL is the link exactly as the feed carried it, kept for debugging.
	URL string `gorm:"column:url"`
	// CanonicalURL is the normalized link used for deduplication.
	CanonicalURL string `gorm:"column:canonical_url"`
	// Title is the article headline as published by the feed.
	Title string `gorm:"column:title"`
	// Author is the byline from the feed; empty when the feed omits it.
	Author string `gorm:"column:author"`
	// Language is the source language, not detected per article.
	Language string `gorm:"column:language"`
	// Summary is the feed's short description as plain text; empty when the
	// feed has none.
	Summary string `gorm:"column:summary"`
	// Content is the article body as plain text: the feed content when it is
	// substantial, otherwise the extracted page text. An item with no text is
	// skipped, so a stored article normally has content.
	Content string `gorm:"column:content"`
	// PublishedAt is nil when the feed carries no publication date.
	PublishedAt *time.Time `gorm:"column:published_at"`
	// Category and CategorizedAt are written by the later categorization step;
	// both are nil until then.
	Category      *string    `gorm:"column:category"`
	CategorizedAt *time.Time `gorm:"column:categorized_at"`
	// CreatedAt and UpdatedAt are maintained by the database; both are UTC.
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time `gorm:"column:updated_at;autoUpdateTime"`
}
