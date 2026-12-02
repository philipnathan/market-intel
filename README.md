# market-intel

A monorepo of independent apps for personal news and market intelligence. Each
app is self-contained: its own dependencies, Makefile, tests and PostgreSQL
schema. Apps never import each other; when one needs another's data, it calls an
internal HTTP API rather than reading another schema.

| App | Language | Status | What it does |
|---|---|---|---|
| [`news-scraper`](apps/news-scraper/README.md) | Go | **MVP complete** | Periodically crawls RSS/Atom feeds, extracts the full article text and stores it in PostgreSQL (schema `news`) without duplicates. |
| `market-data` | Python (FastAPI) | Planned, no code yet | Daily stock data from Yahoo. |
| `news-analyzer` | Python | Planned, no code yet | Scores stored articles with an LLM: important or not, which category, and why. |
| `alert-notifier` | Go | Planned, no code yet | Sends the important ones out: Telegram first, later email or WhatsApp. |

Only `news-scraper` runs today:

```
RSS / Atom feeds ──► news-scraper (Go) ──► PostgreSQL, schema `news`
```

There is no HTTP API yet and no traffic between apps.

## Roadmap

The analysis and notification apps are planned, not built. Their names are
provisional.

```
news-scraper ──HTTP──► news-analyzer ──HTTP──► alert-notifier ──► Telegram
  (storage)             (LLM decision)          (delivery)        (later: email, WhatsApp)
```

- **`news-analyzer`** asks an LLM whether an article matters, assigns a
  category and a priority, and passes the important ones on. It reads articles
  through the `news-scraper` API, never through the `news` tables.
- **`alert-notifier`** owns delivery: channel credentials, retries,
  de-duplication and quiet hours. Telegram is the first channel; email and
  WhatsApp come later. Other apps can reuse it for their own alerts.

Why these are separate apps instead of packages inside `news-scraper`:

- an LLM call has its own timeouts, rate limits and cost, and must never slow
  down or fail a crawl;
- analysis can be re-run over old articles when the prompt or model changes,
  without touching crawl state;
- notifications are useful beyond news, for example price alerts;
- this repo's rule is one app per schema, so the analyzer cannot write
  `news.articles` directly anyway.

Work order:

1. `news-scraper` HTTP API — the prerequisite for both.
2. `news-analyzer`, triggered manually at first.
3. `alert-notifier` with Telegram only, then a second channel.

Open decision, not taken yet: where a category lives.

- **A.** The analyzer calls a `news-scraper` endpoint that writes `category` and
  `categorized_at`. The owner app still writes its own table, and the analyzer
  keeps its scores and model history in its own schema.
- **B.** The analyzer keeps categories in its own schema and `news-scraper` stays
  read-only. The crawler is untouched, but listing by category needs a second
  call.

Option A uses the columns the schema already has and keeps one read path. Decide
with an ADR when the analyzer starts.

## Prerequisites

- Go 1.27.4 — the version pinned in `apps/news-scraper/go.mod`
- Docker with Compose — for the shared local PostgreSQL
- `golangci-lint` v2.15.0 — only needed for `make lint`

## Quick start

From the repository root:

```sh
make up                                   # start PostgreSQL on port 5433
make -C apps/news-scraper migrate-up      # create schema news and its tables
make -C apps/news-scraper run             # crawl immediately, then every 15m
```

The crawler keeps running until Ctrl-C or SIGTERM, then shuts down cleanly.
Stop the database with `make down`; the data volume is kept.

Configuration is environment-only: every setting is a `NEWS_SCRAPER_*`
variable with a built-in default, and the app reads no config file. The feed
list is rows in `news.sources`; the app README shows the `INSERT` that adds one.

## Checks

```sh
make -C apps/news-scraper test              # unit tests
make -C apps/news-scraper test-race         # unit tests with the race detector
make -C apps/news-scraper test-integration  # real PostgreSQL via testcontainers (Docker)
make -C apps/news-scraper lint              # golangci-lint
```

CI runs one path-filtered workflow per app, so a change under
`apps/news-scraper/**` only runs the `news-scraper` jobs.

## Repository layout

```
apps/          one folder per app, with its own go.mod/pyproject.toml and Makefile
infra/         the shared local PostgreSQL (docker-compose.yml)
.github/       one path-filtered workflow per app
Makefile       root targets: up, down
```

Each app owns one database schema and one database role. The shared PostgreSQL
is for local development only; integration tests start their own disposable
containers and never touch the development database.
