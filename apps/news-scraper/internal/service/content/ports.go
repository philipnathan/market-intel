package content

import "context"

// PageExtractor downloads one article page and returns its normalized plain
// text. infra/extract.Client implements it. A page failure belongs to one
// article; the resolver decides whether feed content can replace it.
type PageExtractor interface {
	Extract(ctx context.Context, pageURL, selector string) (string, error)
}
