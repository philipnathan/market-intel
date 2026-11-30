# market-intel

A monorepo of independent apps for personal news and market intelligence. Each
app is self-contained: its own dependencies, Makefile, tests and PostgreSQL
schema. Apps never import each other; when one needs another's data, it calls an
internal HTTP API rather than reading another schema.

| App | Language | Status | What it does |
|---|---|---|---|
| [`news-scraper`](apps/news-scraper/README.md) | Go | **MVP complete** | Periodically crawls RSS/Atom feeds, extracts the full article text and stores it in PostgreSQL (schema `news`) without duplicates. |
| `market-data` | Python (FastAPI) | Planned | Daily stock data from Yahoo. |

## Start here

[`apps/news-scraper/README.md`](apps/news-scraper/README.md) covers the
architecture, crawl flow, configuration, testing and measured results.

## Local setup

From the repository root, start the shared PostgreSQL (port `5433`):

```sh
make up
```

Then run the app with its own Makefile:

```sh
make -C apps/news-scraper migrate-up
make -C apps/news-scraper run
```

`make run` starts crawling immediately and keeps running at the configured
interval until interrupted. The app README explains the settings, how to add a
source and how to stop it cleanly.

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
