# OMS Platform — top-level orchestration across the polyglot monorepo.
# JS/TS tasks fan out through Turborepo; the Go API is driven via its own
# Makefile. Run `make help` for the list.

.PHONY: help install dev build lint test typecheck clean \
        api-dev web-dev api-test api-itest db-shell

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'

install: ## Install JS deps for the whole workspace
	pnpm install

dev: ## Run all apps in dev (Turbo: api + web together)
	pnpm dev

build: ## Build everything (Go binary + Next production build)
	pnpm build

lint: ## Lint everything (go vet + eslint)
	pnpm lint

test: ## Run all unit tests (Go + JS)
	pnpm test

typecheck: ## Typecheck (go build + tsc)
	pnpm typecheck

clean: ## Remove all build artifacts
	pnpm clean

# --- focused targets ---

api-dev: ## Run only the Go API (:8090)
	pnpm --filter @oms/api dev

web-dev: ## Run only the Next.js dashboard (:3000)
	pnpm --filter @oms/web dev

api-test: ## Go unit tests with the race detector
	$(MAKE) -C apps/api test-race

api-itest: ## Go integration tests (needs Postgres on :5433)
	$(MAKE) -C apps/api test-integration

db-shell: ## psql into the shared oms database
	docker exec -it copilot-postgres psql -U copilot -d oms
