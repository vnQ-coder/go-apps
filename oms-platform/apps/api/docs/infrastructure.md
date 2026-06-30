# Local infrastructure

This project reuses the **already-running shared Docker containers** on this
machine instead of starting its own. No `docker compose` needed.

## Postgres
- Container: `copilot-postgres` (image `pgvector/pgvector:pg16`)
- Host port: `5433` → container `5432`
- Credentials: user `copilot`, password `copilot`
- **Our database:** `oms` (created once with `CREATE DATABASE oms;`)
- DSN: `postgres://copilot:copilot@localhost:5433/oms?sslmode=disable`

## Redis
- Container: `copilot-redis` (image `redis:7-alpine`)
- Host port: `6380` → container `6379`
- URL: `redis://localhost:6380`

## Notes
- Port `8080` is taken by `copilot-keycloak`; our service uses `:8090`.
- We isolate cleanly by using our own `oms` database and our own key prefixes
  in Redis, so other projects sharing these containers are unaffected.

## Recreate the oms database (if ever needed)
```bash
docker exec copilot-postgres psql -U copilot -c "CREATE DATABASE oms;"
```
