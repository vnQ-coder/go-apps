# Job Queue — developer tasks. Run `make help` for the list.
GO ?= go

# load-env sources a local .env (if present). Go doesn't read .env itself.
define load-env
set -a; [ -f .env ] && . ./.env || true; set +a;
endef

.PHONY: help run build test test-race test-integration vet fmt tidy clean

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | \
		awk 'BEGIN{FS=":.*?## "};{printf "  \033[36m%-18s\033[0m %s\n",$$1,$$2}'

run: ## Run the service (loads .env; needs Postgres)
	@$(load-env) $(GO) run ./cmd/jobqueued

build: ## Compile to ./bin/jobqueued
	$(GO) build -o bin/jobqueued ./cmd/jobqueued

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
