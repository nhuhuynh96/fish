.PHONY: up down logs restart build ps up-prod pull-prod

DOCKER_BIN := $(shell which docker 2>/dev/null || echo "/Applications/Docker.app/Contents/Resources/bin/docker")
COMPOSE_PROD := $(DOCKER_BIN) compose -f docker-compose.yml -f docker-compose.prod.yml

up:
	$(DOCKER_BIN) compose up -d --build

# Pi / server: kéo image GHCR, không build local.
pull-prod:
	$(COMPOSE_PROD) pull backend frontend

up-prod:
	$(COMPOSE_PROD) pull backend frontend
	$(COMPOSE_PROD) up -d --no-build

down:
	$(DOCKER_BIN) compose down

logs:
	$(DOCKER_BIN) compose logs -f

ps:
	$(DOCKER_BIN) compose ps

restart:
	$(DOCKER_BIN) compose restart
