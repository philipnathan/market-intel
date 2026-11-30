// Package content resolves the full text of one feed item. It owns the policy
// that decides whether the feed's own content is enough or the article page
// must be downloaded, and the order in which a failed page falls back to the
// feed. Downloading and HTML extraction belong to infra/extract; this package
// calls only the interface it declares.
package content
