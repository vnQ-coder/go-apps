# OMS — Order Management System (Go, learning build)

A modular-monolith Order Management System, built phase by phase to learn
production-grade Go. One deployable service with clean internal module
boundaries (order, inventory, payment, notification), splittable into
microservices later if the boundaries earn it.

## Run

```bash
go run ./cmd/oms          # starts the HTTP server
curl -i localhost:8090/healthz
```

## Configuration (env vars)

| Var                        | Default       | Meaning                          |
|----------------------------|---------------|----------------------------------|
| `PORT`                     | `8090`        | HTTP listen port                 |
| `APP_ENV`                  | `development` | Environment name (for logs)      |
| `SHUTDOWN_TIMEOUT_SECONDS` | `10`          | Grace period to drain on shutdown|

## Endpoints

| Method | Path        | Purpose                          |
|--------|-------------|----------------------------------|
| GET    | `/healthz`  | Liveness — is the process alive? |
| GET    | `/readyz`   | Readiness — can it serve traffic?|
| GET    | `/version`  | Build version string             |

## Layout

```
cmd/oms/          # entrypoint (thin: config, logger, server, shutdown)
internal/
  config/         # env-based configuration
  httpapi/        # HTTP router + handlers
```

## Commands

```bash
go vet ./...      # static analysis
go test ./... -v  # tests
go build ./...    # compile everything
```
