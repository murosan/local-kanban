.PHONY: all build up down fmt lint check test e2e backend-lint frontend-lint frontend-fmt

all: check

up:
	docker compose up -d --build

down:
	docker compose down

fmt:
	docker compose exec backend golangci-lint run --fix
	docker compose exec frontend pnpm run check:fix

lint:
	docker compose exec backend golangci-lint run
	docker compose exec frontend pnpm run check

check: lint
	docker compose exec backend go test ./...
	docker compose exec frontend pnpm run build

e2e:
	@docker compose -p localkanban-e2e -f docker-compose.yml -f docker-compose.e2e.yml up --build --abort-on-container-exit --exit-code-from e2e; \
	EXIT_CODE=$$?; \
	docker compose -p localkanban-e2e -f docker-compose.yml -f docker-compose.e2e.yml down -v; \
	exit $$EXIT_CODE
