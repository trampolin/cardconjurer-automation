COMPOSE_FILE := deploy/compose.yaml
export PROJECTS_DIR := $(CURDIR)/projects
# UID is not a make variable; exporting it is safe: make execs simple recipes directly,
# and bash in sh mode forces UID to the real UID anyway, so the value is the same.
export UID := $(shell id -u)
export GID := $(shell id -g)
COMPOSE := docker compose -f $(COMPOSE_FILE)
URL := http://127.0.0.1:8080

.DEFAULT_GOAL := help
.PHONY: help check-docker build start stop logs

help: ## Show this help
	@echo "Targets:"
	@echo "  make build  Build the Docker image"
	@echo "  make start  Build if needed and start the web UI in the background ($(URL))"
	@echo "  make stop   Stop and remove the container (the Scryfall cache volume is kept)"
	@echo "  make logs   Follow the container logs (Ctrl+C to leave)"
	@echo "  make help   Show this help"

check-docker:
	@command -v docker >/dev/null 2>&1 || { echo "error: docker is not installed or not in PATH" >&2; exit 1; }
	@docker compose version >/dev/null 2>&1 || { echo "error: 'docker compose' (Compose v2 plugin) is not available" >&2; exit 1; }

build: check-docker
	$(COMPOSE) build

start: check-docker
	mkdir -p "$(PROJECTS_DIR)"
	$(COMPOSE) up -d --build
	@echo "Web UI: $(URL)"

stop: check-docker
	$(COMPOSE) down

logs: check-docker
	$(COMPOSE) logs -f
