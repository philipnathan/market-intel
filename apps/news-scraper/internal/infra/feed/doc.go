// Package feed fetches RSS and Atom feeds over HTTP and turns a response body
// into domain items. Fetching and parsing are separate so each can be tested
// without the other, and this package is the only place that talks to the
// network.
package feed
