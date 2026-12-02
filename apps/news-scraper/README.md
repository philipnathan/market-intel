# news-scraper

A Go service that periodically crawls news RSS/Atom feeds, extracts the full
article text and stores it in PostgreSQL (schema `news`) without duplicates. It
is one app of the `market-intel` monorepo and owns its own schema, migrations
and configuration.

Status: **MVP complete**. The app runs as a long-lived crawler with a
configurable interval and a clean shutdown. It exposes no HTTP API yet; a later
app will read the stored articles through an API rather than the tables.

## Contents

- [What it does](#what-it-does)
- [Architecture](#architecture)
- [Crawl flow](#crawl-flow)
- [Repository layout](#repository-layout)
- [How to run](#how-to-run)
- [Configuration](#configuration)
- [Database](#database)
- [Testing](#testing)
- [Measured results](#measured-results)
- [Mistakes avoided](#mistakes-avoided)
- [Limitations and next steps](#limitations-and-next-steps)
- [Legal and ethical notes](#legal-and-ethical-notes)

## What it does

- polls every enabled feed in `news.sources` on a configurable interval;
- uses conditional GET (`ETag` / `If-Modified-Since`) so unchanged feeds cost a
  304 and no body;
- normalizes each article URL and skips anything already stored before
  downloading a page;
- takes the full body from the feed when it is substantial, otherwise downloads
  the page and extracts the main text with readability;
- respects `robots.txt`, retries only transient failures with bounded backoff,
  and paces requests per host;
- writes each source's batch in chunks with one multi-row `INSERT`, and never
  creates a duplicate row;
- isolates failures: one bad feed, article or chunk does not stop the rest;
- stops cleanly on SIGINT/SIGTERM, cancelling in-flight work through `context`.

Out of scope for the MVP: a REST API, AI categorization, a queue, metrics,
deployment and a web UI. The schema already has nullable `category` and
`categorized_at` columns for the later categorization step.

## Architecture

```
cmd/scraper
    │  wires config, database, services, signals
    ▼
internal/app ───────────────────────────────► internal/scheduler
    │  lifecycle + one reporter                    │  first crawl, then every interval
    │  (crawl and scheduler events)                │  at most one crawl at a time
    │                                              ▼
    │                                       internal/service/crawler
    │                                         │  CrawlAll: one job per source
    │                                         │  ports for repository, feed, content,
    │                                         │  worker and reporter
    │                                         ▼
    │                                       internal/domain
    │
    ├── internal/repository/{source,article}   implement the crawler ports
    └── internal/infra/{config,database,feed,extract,worker,log}
```

Rules that keep the layers honest:

- `domain` imports nothing from this project: entities, canonical URL rules and
  sentinel errors only.
- `service` declares the interfaces it needs; `repository` and `infra`
  implement them. `service` never imports `repository` or `infra`.
- Only `internal/app` and `cmd` know every layer.
- `scheduler` is an entry point above `service`; it owns the timing and the
  single crawl goroutine, not the crawl logic.
- There is no `pkg/`, `utils` or `common` package. A small helper is duplicated
  rather than shared across apps.

`internal/service/content` owns the feed-versus-page policy;
`internal/htmltext` turns the HTML fragments from feeds and pages into the plain
text stored in the database.

## Crawl flow

1. The scheduler runs one crawl immediately at startup, then one per
   `NEWS_SCRAPER_SCHEDULER_INTERVAL`. A trigger that arrives while a crawl is
   running is reported and dropped, never queued, so crawls cannot overlap.
2. `CrawlAll` loads the enabled sources and runs one job per source through a
   bounded pool (default 4).
3. Each job waits on the per-host limiter, then fetches the feed with the stored
   validators. A 304 marks the source unchanged and ends that source early.
4. Items are normalized to canonical URLs. Invalid links, repeated URLs inside
   the feed and URLs already stored for the source are dropped; stored pages are
   never downloaded.
5. For every new item, the resolver uses the feed content when it is at least
   `EXTRACT_MIN_FEED_CONTENT_CHARS` runes (default 800), otherwise downloads the
   page with robots.txt enforcement, bounded retries and backoff, and keeps the
   longer of the page and feed text.
6. The source's articles are collected and written in chunks (default 500) with
   one multi-row `INSERT` per chunk. `ON CONFLICT (source_id, canonical_url) DO
   NOTHING` makes a re-crawl idempotent.
7. The per-source summary and one aggregate summary are logged. The feed
   validators are saved only after a clean write, so a failed batch cannot hide
   items behind a future 304.

On shutdown, the signal context cancels the in-flight crawl. The scheduler waits
for it up to `NEWS_SCRAPER_SCHEDULER_SHUTDOWN_TIMEOUT` (default 30s); a crawl
that ignores cancellation is abandoned with a warning so the process still
stops.

## Repository layout

```
apps/news-scraper/
├── cmd/scraper/                 main, flags, signals and exit codes
├── internal/
│   ├── app/                     dependency injection, lifecycle, reporter
│   ├── domain/                  Article, Source, FeedItem, canonical URL, errors
│   ├── scheduler/               interval trigger, skip guard, bounded shutdown
│   ├── service/
│   │   ├── crawler/             CrawlAll, per-source flow, ports, summaries
│   │   └── content/             feed-versus-page content policy
│   ├── htmltext/                HTML fragment to plain text
│   ├── repository/
│   │   ├── article/             GORM reads + one raw multi-row insert
│   │   └── source/              source list, upsert, conditional-GET state
│   └── infra/
│       ├── config/              defaults + NEWS_SCRAPER_* environment
│       ├── database/            one GORM/`database/sql` pool
│       ├── feed/                conditional feed fetch + RSS/Atom parse
│       ├── extract/             page download, robots.txt, readability, retry
│       ├── log/                 slog + eris stack helper
│       └── worker/              bounded pool + per-host rate limiter
├── migrations/                  goose SQL, version table inside `news`
├── .env.example                 every setting with its default and bound
├── Makefile
├── go.mod
└── README.md
```

## How to run

Prerequisites: Go 1.27.4 and Docker (for the compose PostgreSQL).

From the repository root, start the shared database:

```sh
make up
```

Then, in `apps/news-scraper`:

```sh
make migrate-up
make run
```

`make run` starts one crawl immediately and keeps crawling at
`NEWS_SCRAPER_SCHEDULER_INTERVAL` (default `15m`) until you press Ctrl-C or send
SIGTERM. A signal cancels the in-flight crawl and stops the process; shutdown
waits at most `NEWS_SCRAPER_SCHEDULER_SHUTDOWN_TIMEOUT` (default `30s`). Logs go
to stderr, and a later scheduled crawl stores no duplicate article.

The default database URL points at the compose instance. Override it with
`NEWS_SCRAPER_DB_URL` (the Makefile migration targets read the same variable).

The binary reads environment variables only; it does **not** load `.env` by
itself. To use the template, export it into the current shell first:

```sh
set -a; . ./.env; set +a
make run
```

### Add or disable a source

Feeds are rows, not configuration files:

```sql
INSERT INTO news.sources (slug, name, feed_url, site_url, language)
VALUES ('contoh', 'Contoh', 'https://example.com/feed.xml',
        'https://example.com', 'id');

UPDATE news.sources SET enabled = false WHERE slug = 'contoh';
```

Check the publisher's `robots.txt` and terms before enabling a source. This
project is for personal, non-commercial use and must not republish article
content.

### Logs

Structured logs go to stderr; stdout stays free for data. To keep a JSONL file,
redirect the stream instead of letting the app manage files:

```sh
mkdir -p logs
make run 2> logs/news.jsonl
```

## Configuration

Every setting is a `NEWS_SCRAPER_*` environment variable with a built-in
default; the app reads no config file. The full comments and bounds live in
[`.env.example`](.env.example). The important ones:

| Variable | Default | Meaning |
|---|---|---|
| `NEWS_SCRAPER_APP_ENV` | `development` | `development`, `test` or `production` |
| `NEWS_SCRAPER_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `NEWS_SCRAPER_LOG_FORMAT` | `json` | `json` or `text` |
| `NEWS_SCRAPER_DB_URL` | local compose DSN | PostgreSQL connection string |
| `NEWS_SCRAPER_DB_MAX_OPEN_CONNS` | `10` | pool size shared by GORM and raw SQL |
| `NEWS_SCRAPER_DB_MAX_IDLE_CONNS` | `5` | idle connections kept in the pool |
| `NEWS_SCRAPER_FEED_TIMEOUT` | `15s` | whole feed request budget |
| `NEWS_SCRAPER_FEED_MAX_BODY_BYTES` | `2097152` | maximum feed response size |
| `NEWS_SCRAPER_EXTRACT_TIMEOUT` | `15s` | per-attempt page request budget |
| `NEWS_SCRAPER_EXTRACT_MAX_BODY_BYTES` | `5242880` | maximum page size |
| `NEWS_SCRAPER_EXTRACT_MIN_FEED_CONTENT_CHARS` | `800` | feed text long enough to skip the page |
| `NEWS_SCRAPER_EXTRACT_RETRY_ATTEMPTS` | `3` | total attempts, including the first |
| `NEWS_SCRAPER_EXTRACT_RETRY_BASE_DELAY` | `1s` | first backoff; doubles per retry |
| `NEWS_SCRAPER_CRAWLER_SOURCE_CONCURRENCY` | `4` | sources crawled at once |
| `NEWS_SCRAPER_CRAWLER_ARTICLE_CONCURRENCY` | `4` | articles resolved at once per source |
| `NEWS_SCRAPER_CRAWLER_DOMAIN_RPS` | `1` | sustained requests per second per host |
| `NEWS_SCRAPER_CRAWLER_DOMAIN_BURST` | `1` | requests a host may receive back to back |
| `NEWS_SCRAPER_CRAWLER_CHUNK_SIZE` | `500` | articles per bulk insert statement |
| `NEWS_SCRAPER_SCHEDULER_INTERVAL` | `15m` | time between crawl triggers |
| `NEWS_SCRAPER_SCHEDULER_SHUTDOWN_TIMEOUT` | `30s` | maximum wait for a cancelled crawl |

The pool size is intentionally above the at most `source_concurrency` chunk
writers. The chunk size stays far below PostgreSQL's bind-parameter limit
(500 x 12 = 6000 parameters).

## Database

Two tables in schema `news`, created by goose migrations:

| Table | Key columns | Purpose |
|---|---|---|
| `news.sources` | `id`, unique `slug`, unique `feed_url`, `language`, `enabled`, `etag`, `last_modified`, `last_fetched_at` | one row per feed plus its conditional-GET state |
| `news.articles` | `id`, `source_id`, `guid`, `url`, `canonical_url`, `title`, `author`, `language`, `summary`, `content`, `published_at`, `category`, `categorized_at` | one row per stored article |

- Deduplication is the database's invariant: `UNIQUE (source_id,
  canonical_url)`. The crawler filters stored URLs first, and `ON CONFLICT DO
  NOTHING` is the final safety net.
- `content` and `summary` are plain text; no raw HTML column exists.
- Timestamps are `timestamptz` and written in UTC. `published_at` is nullable
  because feeds may omit it; `category` and `categorized_at` stay nil until the
  later AI step.
- Migrations are explicit: `make migrate-up` / `make migrate-down`, with
  `make migrate-create MIGRATION_NAME=<snake_case_name>` to add one. The app
  never migrates on startup. The goose version table lives inside `news`.
- An index on `published_at DESC NULLS LAST` supports the only planned listing
  order. A full-text index is deferred until a search query exists.

## Testing

```sh
make test              # unit tests
make test-race         # the same with the race detector
make test-integration  # real PostgreSQL via testcontainers (Docker)
make lint              # golangci-lint, including integration-tagged files
```

- Unit tests are table-driven; feed and page fixtures live in `testdata/` next
  to their packages.
- No test uses the real internet: HTTP behavior is tested with `httptest`, and
  the scheduler tests drive a manual tick channel instead of sleeping for an
  interval.
- Integration tests run behind the `integration` build tag, start a disposable
  `postgres:18-alpine` container, apply the real migrations and prove the dedup
  constraint, the bulk write and two consecutive scheduler-driven crawls.
- CI runs lint, unit tests, `-race` and the integration tier in separate
  path-filtered jobs under `apps/news-scraper/**`.

## Measured results

The write path has a benchmark, not just a claim: `BenchmarkBulkInsert` and
`BenchmarkRowByRowInsert` in
`internal/repository/article/bench_integration_test.go`. Each iteration writes
1000 synthetic articles (~2 KB body each). The bulk path follows the crawl: the
batch is split at the configured chunk size (500) and each chunk is one
multi-row `INSERT`. The row-by-row path uses one prepared statement per row
inside one transaction, so the comparison is about round trips rather than
commit overhead.

Last run, 2026-12-02: 10 iterations, 3 samples, Apple M3, 16 GB RAM, macOS 27.2,
Go 1.27.4, Docker Desktop 29.9.2 (~8 GB VM), PostgreSQL 18-alpine.

| Write path | Median per 1000 rows | Throughput | Allocated |
|---|---:|---:|---:|
| Chunked multi-row `INSERT` | ~93 ms | ~13,000 rows/s | ~30.5 MB |
| Row-by-row `INSERT` in one transaction | ~417 ms | ~2,600 rows/s | ~7.6 MB |

The chunked write is roughly 4–6x faster end to end. Absolute times can differ
by 2–4x between sessions on the same machine because they depend on Docker VM
and disk I/O; the ratio is the durable result, not the rows/s. Treat this as a
local measurement, not a production capacity claim. Row-by-row allocates less in
total because it never builds a 1000-row statement, but the round trips dominate
its time.

Reproduce (Docker required; the benchmark starts its own disposable PostgreSQL
container and never touches the development database). The output prints
`ns/op`, `rows/s` and allocated bytes per operation, so the table can be checked
directly:

```sh
go test -tags integration -run '^$' \
  -bench 'Benchmark(BulkInsert|RowByRowInsert)$' \
  -benchtime=10x -count=3 ./internal/repository/article
```

`make test` does not run benchmarks or the integration tier.

## Mistakes avoided

A review against the relevant points of *100 Go Mistakes and How to Avoid Them*
by Teiva Harsányi. Each row names the place that makes the mistake hard to
repeat.

| Pitfall | How this code avoids it |
|---|---|
| Default HTTP client with no timeout | `infra/feed` and `infra/extract` build explicit clients with timeouts, redirect limits and response-size caps; no `http.DefaultClient`. |
| Leaking response bodies | Every `resp.Body` is closed with a deferred close on the success and error paths (`feed/client.go`, `extract/fetch.go`, `extract/robots.go`). |
| Goroutine leaks | Pools use `errgroup.SetLimit`; the scheduler owns exactly one crawl goroutine, sends its result on a buffered channel and has a stop path; `-race` is part of CI. |
| Duplicate rows under concurrency | The database owns the dedup key `(source_id, canonical_url)`; the filter is an optimization, `ON CONFLICT DO NOTHING` is the invariant. |
| A failed batch hidden behind a 304 | Feed validators are saved only after the batch is written; a parse failure never saves state. |
| One bad source ending the crawl | Per-source, per-item and per-chunk failures are reported and counted, never returned as a crawl error; only a source-list failure or cancellation ends `CrawlAll`. |
| Retry storms and hammering a publisher | Bounded attempts, exponential backoff with jitter, a 30s `Retry-After` cap and a per-host rate limiter. |
| Unbounded memory on large pages | Feed and page size limits, a bounded per-source batch and chunked writes; the full page is never stored as HTML. |
| Logging an error twice | eris errors are wrapped at boundaries and logged once through the app reporter, with the stack in a structured field. |
| Mixing local time with UTC data | The domain, database and logger all use UTC; `published_at` is normalized on write. |
| `time.After` in a loop | The scheduler uses a stopped `time.Ticker`; the shutdown wait uses one `time.NewTimer`; retries use a context-aware timer. |
| `defer` inside a long loop | Production loops close resources at function scope; the bulk writer has no per-row defers. |
| Loop-variable capture | The module requires Go 1.27, where loop variables are per-iteration; the crawl also writes each result to its own index instead of a shared counter. |
| Tests that need the internet | Feed/page tests use fixtures and `httptest`; integration tests use a disposable container; no real publisher is contacted. |
| Quadratic text normalization | The review replaced repeated whole-text rewrites in `htmltext.Normalize` with one linear pass; a 100,000-newline case guards it. |

## Limitations and next steps

- No HTTP API yet. Other apps will read articles through an API, not by querying
  `news.articles`; the API is the next milestone after the MVP.
- No AI categorization and no notifications. Both are planned as separate apps
  (see the root [roadmap](../../README.md#roadmap)). The `category` and
  `categorized_at` columns exist for the analyzer; whether it writes them
  through an API or keeps categories in its own schema is still open.
- No metrics, queue or deployment; the crawler is a single process. A restart is
  safe because a re-crawl is idempotent.
- The per-host limiter and the robots.txt cache keep one small entry per
  publisher host for the process lifetime. That is bounded by the sources and
  their article hosts in practice; eviction is only needed if the source set
  grows to thousands of distinct domains.
- A stored article is never updated: `ON CONFLICT DO NOTHING` keeps the first
  version. Refreshing changed content is out of the MVP.
- The full-text search index and the per-source CSS selector column are
  deferred until a real query or source needs them.
- The benchmark numbers are one machine, not a production capacity claim.

## Legal and ethical notes

Respect `robots.txt` and each source's terms. Personal, non-commercial use only.
Do not republish article content. Preserve attribution: source, author and
canonical URL are stored with every article. Test fixtures are synthetic or
from CC-licensed sources; real article content is never committed.
