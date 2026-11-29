// Package domain holds the crawler's core types and sentinel errors. It imports
// nothing from this project, so every layer can depend on it.
package domain

import "github.com/rotisserie/eris"

var (
	// ErrNotFound reports that a requested record does not exist.
	ErrNotFound = eris.New("not found")
	// ErrAlreadyExists reports that a record with the same natural key exists.
	ErrAlreadyExists = eris.New("already exists")
	// ErrInvalidURL reports that a URL cannot be used as an article or feed URL.
	ErrInvalidURL = eris.New("invalid url")
)
