# Makefile — common dev tasks. `make help` lists them.
# Tabs (not spaces) indent recipe lines; that's a Make requirement.

BINARY := todogin
PKG    := ./cmd/todogin

.PHONY: help run build test race vet tidy lint clean

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-10s\033[0m %s\n", $$1, $$2}'

run: ## Run the server (reads .env-style vars from the environment)
	go run $(PKG)

build: ## Compile the binary to ./bin/$(BINARY)
	go build -o bin/$(BINARY) $(PKG)

test: ## Run all unit tests
	go test ./...

race: ## Run all tests under the race detector
	go test -race ./...

vet: ## Run go vet static checks
	go vet ./...

tidy: ## Sync go.mod/go.sum
	go mod tidy

clean: ## Remove build artifacts
	rm -rf bin
