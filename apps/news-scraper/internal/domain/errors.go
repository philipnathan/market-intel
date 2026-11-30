package domain

import "github.com/rotisserie/eris"

var (
	// ErrNotFound reports that a requested record does not exist.
	ErrNotFound = eris.New("not found")
	// ErrAlreadyExists reports that a record with the same natural key exists.
	ErrAlreadyExists = eris.New("already exists")
	// ErrInvalidURL reports that a URL cannot be used as an article or feed URL.
	ErrInvalidURL = eris.New("invalid url")
	// ErrResponseTooLarge reports that an HTTP response exceeded the configured
	// size limit. The body is not parsed.
	ErrResponseTooLarge = eris.New("response too large")
	// ErrRobotsDisallowed reports that robots.txt forbids fetching an article
	// page. The page is not requested and the failure cannot be fixed by
	// retrying; it belongs to one article, so the caller skips it and continues
	// with the rest of the source.
	ErrRobotsDisallowed = eris.New("robots.txt disallows the page")
	// ErrUnsupportedContent reports that a response is not an HTML article page
	// and must not be parsed. Retrying the same URL would return the same type,
	// so it is a permanent failure for that article only.
	ErrUnsupportedContent = eris.New("unsupported content type")
	// ErrNoContent reports that extraction produced no visible article text.
	// The caller may fall back to the feed's own content; the failure is per
	// article, not a reason to stop the source.
	ErrNoContent = eris.New("no article content")
)
