# The default database URL matches the compose instance started with
# `make up` from the repo root. The app and the goose targets share this
# variable; override it when the database is not the local compose instance.
NEWS_SCRAPER_DB_URL ?= postgres://news_scraper:news_scraper@localhost:5433/market_intel?sslmode=disable

GOOSE := go tool goose
MIGRATIONS_DIR := migrations
MIGRATION_NAME ?=

.PHONY: run test test-race test-integration lint migrate-create migrate-up migrate-down

run:
	go run ./cmd/scraper

test:
	go test ./...

test-race:
	go test -race ./...

# Integration tests use Docker (testcontainers) and the `integration` build tag.
# They are never cached: a passing run must mean the containers were started.
test-integration:
	go test -tags integration -count=1 ./...

# Lint both tiers, so the integration-tagged files are analysed too.
lint:
	golangci-lint run --build-tags integration ./...

# Create the next migration file. Goose numbers it sequentially with a
# five-digit prefix, and the name must be snake_case, for example:
#   make migrate-create MIGRATION_NAME=add_sources
migrate-create:
	@test -n "$(MIGRATION_NAME)" || { echo 'usage: make migrate-create MIGRATION_NAME=<snake_case_name>'; exit 1; }
	@printf '%s' "$(MIGRATION_NAME)" | grep -Eq '^[a-z][a-z0-9]*(_[a-z0-9]+)*$$' || { echo 'MIGRATION_NAME must be snake_case: lowercase letters, digits and single underscores'; exit 1; }
	$(GOOSE) -dir $(MIGRATIONS_DIR) create -s "$(MIGRATION_NAME)" sql

migrate-up:
	$(GOOSE) -dir $(MIGRATIONS_DIR) postgres "$(NEWS_SCRAPER_DB_URL)" up

migrate-down:
	$(GOOSE) -dir $(MIGRATIONS_DIR) postgres "$(NEWS_SCRAPER_DB_URL)" down
