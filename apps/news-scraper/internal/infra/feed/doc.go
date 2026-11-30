// Package feed fetches RSS and Atom feeds over HTTP and turns a response body
// into domain items. Fetching and parsing are separate so each can be tested
// without the other. Article pages are fetched by infra/extract; this package
// only talks to feed endpoints.
package feed
