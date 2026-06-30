# OMS developer tasks. Run `make help` for the list.
# Go is at /opt/homebrew/bin; ensure it's on PATH when running these.

GO ?= go
PKG := ./...

.PHONY: help run build test test-race test-integration vet vuln fmt fmt-check tidy clean check

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  %-16s %s\n", $$1, $$2}'

run: ## Run the service (uses existing shared Postgres/Redis)
	$(GO) run ./cmd/oms

VERSION ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)

build: ## Compile to ./bin/oms with the git SHA baked into /version
	$(GO) build -ldflags "-X main.version=$(VERSION)" -o bin/oms ./cmd/oms

test: ## Unit tests (no infra)
	$(GO) test $(PKG)

test-race: ## Unit tests under the race detector
	$(GO) test -race $(PKG)

test-integration: ## Integration tests (needs Postgres on :5433, db oms)
	$(GO) test -tags=integration -race $(PKG)

vet: ## go vet static analysis
	$(GO) vet $(PKG)

vuln: ## Scan dependencies for known vulnerabilities (govulncheck)
	$(GO) run golang.org/x/vuln/cmd/govulncheck@latest $(PKG)

fmt: ## Format all code
	gofmt -w .

fmt-check: ## Fail if any file is unformatted
	@test -z "$$(gofmt -l .)" || (echo "unformatted files:"; gofmt -l .; exit 1)

tidy: ## Sync go.mod/go.sum
	$(GO) mod tidy

clean: ## Remove build artifacts
	rm -rf bin

check: fmt-check vet vuln test-race ## The pre-commit gate: format, vet, vuln scan, race tests
