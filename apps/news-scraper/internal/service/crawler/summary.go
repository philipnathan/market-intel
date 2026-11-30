package crawler

import "time"

// Counts is what one source produced during a crawl. The crawl summary adds the
// per-source totals on top of these fields.
type Counts struct {
	// Found is every item the feed carried.
	Found int
	// SkippedInvalid counts items whose link could not be normalized. They are
	// never fetched or stored.
	SkippedInvalid int
	// SkippedDuplicate counts a repeated canonical URL inside one feed.
	SkippedDuplicate int
	// SkippedExisting counts items already stored for the source.
	SkippedExisting int
	// Extracted counts items whose content was resolved successfully.
	Extracted int
	// FailedItems counts items whose content could not be resolved.
	FailedItems int
	// FailedWrites counts articles in chunks the bulk insert rejected.
	FailedWrites int
	// Inserted is the number of rows the database actually wrote.
	Inserted int64
	// Conflicted is the number of rows skipped because the deduplication key
	// already existed at write time.
	Conflicted int64
}

// SourceSummary is the outcome of one source job. It is the value a crawl
// reports for that source, so the per-source log line and the aggregate line
// describe the same fields.
type SourceSummary struct {
	Slug string
	Name string
	Counts
	// Unchanged is true for a 304: the feed was checked but not parsed.
	Unchanged bool
	// Duration is how long the source job took, including its waits.
	Duration time.Duration
}
