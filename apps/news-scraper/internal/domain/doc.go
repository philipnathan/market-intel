// Package domain holds the crawler's core types and sentinel errors. It imports
// nothing from this project, so every layer can depend on it.
//
// The persistence tags on the entity structs are plain struct tags: they tell
// the repository how a field maps to a column without the package importing a
// database library.
package domain
