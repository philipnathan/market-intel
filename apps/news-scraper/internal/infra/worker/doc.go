// Package worker bounds how much of a crawl runs at once.
//
// Pool runs a known number of jobs with a fixed concurrency limit. It keeps no
// goroutine between calls and has no queue or Close, so the caller's context is
// the only stop path. One Pool can be shared by every source, because each Do
// call carries its own limit; that is what gives each source its own article
// fan-out without a pool per source.
//
// Limiter paces requests per host. It also keeps no goroutine: the host map
// lives for the life of the Limiter, which stays small because one crawl sees
// at most its sources plus the hosts of their articles. A long-lived process
// that crawls many hosts would need an eviction policy.
package worker
