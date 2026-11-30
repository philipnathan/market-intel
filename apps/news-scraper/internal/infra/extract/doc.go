// Package extract downloads article pages and turns them into plain text. It
// owns the HTTP details: timeouts, response size limits, the browser
// User-Agent, redirects, content-type checks, charset decoding, robots.txt,
// bounded retries and readability-style extraction.
//
// It never decides whether a page is worth downloading; the service layer owns
// that policy. New performs no I/O, so the first request happens on the first
// Extract call.
package extract
