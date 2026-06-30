# Todo API — developer tasks. `make help` for the list.
GO ?= go

.PHONY: help run build test test-integration vet fmt tidy check
help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'

run: ## Run the service (loads .env; needs MongoDB on :27017)
	@set -a; [ -f .env ] && . ./.env || true; set +a; $(GO) run ./cmd/todoapi

build: ## Compile to ./bin/todoapi
	$(GO) build -o bin/todoapi ./cmd/todoapi

test: ## Unit tests with the race detector (no DB)
	$(GO) test -race ./...

test-integration: ## Integration tests against real MongoDB
	$(GO) test -tags=integration -race ./...

vet: ## Static analysis
	$(GO) vet ./...

fmt: ## Format
	gofmt -w .

tidy: ## Sync go.mod
	$(GO) mod tidy

check: fmt vet test ## Pre-commit gate
