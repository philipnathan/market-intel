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
)
