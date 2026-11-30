# news-scraper

Go service that crawls news RSS feeds, extracts the full article text and stores
it in PostgreSQL (schema `news`) without duplicates. It is one app of the
`market-intel` monorepo and owns its own schema, migrations and configuration.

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

Every setting is a `NEWS_SCRAPER_*` environment variable documented in
`.env.example`; the app reads no config file. The feeds to crawl are rows in
`news.sources`, so adding a source is an `INSERT`, not a code change.

## Measured results

Write path, 1000 synthetic articles (~2 KB body each) per iteration, 10
iterations, measured on 2026-11-30. The bulk path follows the crawl: the batch is
split into the configured chunk size (500) and each chunk is one multi-row
`INSERT`. The row-by-row path uses one prepared statement per row inside one
transaction, so the comparison is about round trips rather than commit overhead.

| Write path | Median time per 1000 rows | Throughput | Allocated |
|---|---:|---:|---:|
| Chunked multi-row `INSERT` | ~32.5 ms | ~33,000 rows/s | ~30.5 MB |
| Row-by-row `INSERT` in one transaction | ~134.8 ms | ~7,600 rows/s | ~7.6 MB |

The chunked bulk write is about 4× faster end to end. Row-by-row allocates less
in total because it never builds a 1000-row statement, but the round trips
dominate its time.

Environment: Apple M3, 16 GB RAM, macOS 27.2, Go 1.27.4, PostgreSQL 18-alpine in
Docker Desktop.

Reproduce (Docker required; the benchmark starts its own disposable PostgreSQL
container and never touches the development database):

```sh
go test -tags integration -run '^$' \
  -bench 'Benchmark(BulkInsert|RowByRowInsert)$' \
  -benchtime=10x -count=3 ./internal/repository/article
```

`make test` does not run benchmarks or the integration tier. A fuller README
(architecture, setup and how to run a crawl) follows in the finishing milestone.
