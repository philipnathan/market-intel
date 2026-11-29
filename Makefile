COMPOSE_FILE := infra/docker-compose.yml

.PHONY: up down

# Start the shared PostgreSQL instance and wait until it reports healthy.
up:
	docker compose -f $(COMPOSE_FILE) up -d --wait

# Stop the database but keep the data volume.
down:
	docker compose -f $(COMPOSE_FILE) down
