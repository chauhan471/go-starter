# Go Backend Starter (`go-starter`)

A reusable, production-ready Go backend boilerplate built with:

- **[Gin](https://github.com/gin-gonic/gin)** — HTTP web framework & routing
- **[Viper](https://github.com/spf13/viper) + [godotenv](https://github.com/joho/godotenv)** — Environment-variable configuration (loads `.env` if present; no YAML/JSON config file required)
- **[PostgreSQL](https://www.postgresql.org/) + [pgx/v5](https://github.com/jackc/pgx)** — Connection pooling (`pgxpool`) & transactions
- **[sqlc](https://sqlc.dev/)** — Type-safe Go query & interface generation from SQL
- **`log/slog`** — Structured logging (text in development, JSON in production)
- **`testify` + `httptest`** — Unit & API testing with mockable `database.Store`

---

## Project Structure

```text
.
├── cmd/api/main.go             # Entry point & graceful HTTP server shutdown
├── db/
│   ├── migrations/             # SQL migrations (also used as sqlc schema)
│   └── queries/                # sqlc SQL query definitions
├── internal/
│   ├── apperror/               # Typed HTTP/app errors & PG/validation mapping
│   ├── config/                 # Viper + godotenv env-only config loader
│   ├── database/               # Reusable pgxpool connector & Store (with ExecTx)
│   ├── db/                     # sqlc-generated models, Queries, and Querier
│   ├── handler/                # HTTP handlers (health & readiness)
│   ├── logger/                 # slog logger builder
│   ├── middleware/             # RequestID, RequestLogger, Recovery, CORS, ErrorHandler
│   ├── response/               # Consistent JSON responses & binding helpers
│   └── server/                 # Gin router setup & 404/405 handlers
├── .env.example                # Environment variable template
├── docker-compose.yml          # Optional PostgreSQL container
├── Makefile                    # Common dev commands
└── sqlc.yaml                   # sqlc configuration (pgx/v5 + interface generation)
```

---

## Quick Start

### 1. Prerequisites

- Go 1.24+
- PostgreSQL (local service or Docker)
- [`sqlc`](https://docs.sqlc.dev/en/latest/overview/install.html):
  ```bash
  go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest
  ```

### 2. Configure Environment

```bash
cp .env.example .env
```

Edit `.env` with your PostgreSQL credentials (`DB_HOST`, `DB_PORT`, `DB_NAME`, `DB_USER`, `DB_PASSWORD`) and `APP_PORT`.

### 3. Start PostgreSQL & Apply Migrations

If using Docker:

```bash
make db-up
```

Apply SQL migrations:

```bash
make migrate-up
```

### 4. Run & Verify

```bash
make run
```

Check liveness and database readiness:

```bash
curl http://localhost:8080/health
# {"status":"running"}

curl http://localhost:8080/health/ready
# {"status":"ready"}
```

---

## Common Commands

```bash
make test       # Run all tests with race detector
make vet        # Run go vet
make build      # Build binary to bin/api
make sqlc       # Regenerate internal/db from db/migrations and db/queries
make migrate-up # Apply *.up.sql files via psql
```

---

## Extending the Boilerplate

1. **Add a table**: Create `db/migrations/000002_<name>.up.sql` and `.down.sql`.
2. **Add SQL queries**: Create `db/queries/<name>.sql` with `-- name: ...` annotations.
3. **Generate Go code**: Run `make sqlc`. `database.Store` automatically inherits all new `db.Querier` methods.
4. **Add handlers/services**: Depend on `database.Store` (or `db.Querier`), bind requests with `response.BindJSON` / `BindQuery` / `BindURI`, return errors via `response.Error(c, err)` or `c.Error(err)`, and register routes under `/api/v1` in `internal/server/router.go`.
5. **Reusing as a new project**: Replace `module go-starter` in `go.mod` and update the import prefix `go-starter/` across `.go` files.
