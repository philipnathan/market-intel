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
	// Failed is true when a source-level error stopped the source before its
	// items could all be written. The counts may then be partial.
	Failed bool
	// Duration is how long the source job took, including its waits.
	Duration time.Duration
}

// CrawlSummary is the aggregate result of one crawl over every enabled source.
type CrawlSummary struct {
	// Sources is how many enabled sources the crawl started with.
	Sources int
	// UnchangedSources counts feeds that answered 304.
	UnchangedSources int
	// FailedSources counts sources stopped by a source-level error.
	FailedSources int
	Counts
	// Duration is how long the whole crawl took.
	Duration time.Duration
}

// add accumulates one source's counts into the receiver.
func (c *Counts) add(other Counts) {
	c.Found += other.Found
	c.SkippedInvalid += other.SkippedInvalid
	c.SkippedDuplicate += other.SkippedDuplicate
	c.SkippedExisting += other.SkippedExisting
	c.Extracted += other.Extracted
	c.FailedItems += other.FailedItems
	c.FailedWrites += other.FailedWrites
	c.Inserted += other.Inserted
	c.Conflicted += other.Conflicted
}
