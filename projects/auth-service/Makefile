# Auth service — developer tasks. Run `make help` for the list.
GO ?= go

# load-env sources a local .env (if present) into the recipe's shell. Go does
# not read .env on its own, so the Makefile does it. The `|| true` keeps make
# happy when .env is absent.
define load-env
set -a; [ -f .env ] && . ./.env || true; set +a;
endef

.PHONY: help run build test test-race test-integration vet fmt tidy clean

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | \
		awk 'BEGIN{FS=":.*?## "};{printf "  \033[36m%-18s\033[0m %s\n",$$1,$$2}'

run: ## Run the service (loads .env; JWT_SECRET is required)
	@$(load-env) $(GO) run ./cmd/authd

build: ## Compile to ./bin/authd
	$(GO) build -o bin/authd ./cmd/authd

test: ## Unit tests
	$(GO) test ./...

test-race: ## Unit tests with the race detector
	$(GO) test -race ./...

test-integration: ## Integration tests (needs Postgres)
	@$(load-env) $(GO) test -tags=integration -race ./...

vet: ## Static analysis
	$(GO) vet ./...

fmt: ## Format code
	gofmt -w .

tidy: ## Sync go.mod/go.sum
	$(GO) mod tidy

clean: ## Remove build artifacts
	rm -rf bin
