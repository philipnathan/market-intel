# The default database URL matches the compose instance started with
# `make up` from the repo root. Override it with DATABASE_URL when needed.
DATABASE_URL ?= postgres://news_scraper:news_scraper@localhost:5433/market_intel?sslmode=disable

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
test-integration:
	go test -tags integration ./...

lint:
	golangci-lint run ./...

# Create the next migration file. Goose numbers it sequentially with a
# five-digit prefix, and the name must be snake_case, for example:
#   make migrate-create MIGRATION_NAME=add_sources
migrate-create:
	@test -n "$(MIGRATION_NAME)" || { echo 'usage: make migrate-create MIGRATION_NAME=<snake_case_name>'; exit 1; }
	@printf '%s' "$(MIGRATION_NAME)" | grep -Eq '^[a-z][a-z0-9]*(_[a-z0-9]+)*$$' || { echo 'MIGRATION_NAME must be snake_case: lowercase letters, digits and single underscores'; exit 1; }
	$(GOOSE) -dir $(MIGRATIONS_DIR) create -s "$(MIGRATION_NAME)" sql

migrate-up:
	$(GOOSE) -dir $(MIGRATIONS_DIR) postgres "$(DATABASE_URL)" up

migrate-down:
	$(GOOSE) -dir $(MIGRATIONS_DIR) postgres "$(DATABASE_URL)" down
