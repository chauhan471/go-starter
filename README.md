# Go Backend Starter & Bulk Email Service (`go-starter`)

A Go backend service built on a reusable Gin + Viper + PostgreSQL + `sqlc` starter template, featuring bulk email job processing with Redis progress tracking and real-time WebSocket updates.

- **[Gin](https://github.com/gin-gonic/gin)** — HTTP web framework & routing
- **[Viper](https://github.com/spf13/viper) + [godotenv](https://github.com/joho/godotenv)** — Environment-variable configuration (loads `.env` if present; no YAML/JSON config file required)
- **[PostgreSQL](https://www.postgresql.org/) + [pgx/v5](https://github.com/jackc/pgx)** — Connection pooling (`pgxpool`), bulk `COPY`, & transactions
- **[sqlc](https://sqlc.dev/)** — Type-safe Go query & interface generation from SQL
- **[Redis](https://redis.io/) + [go-redis/v9](https://github.com/redis/go-redis)** — Atomic job progress counters & per-email delivery statuses
- **[Gorilla WebSocket](https://github.com/gorilla/websocket)** — Live job progress & dashboard streaming
- **`log/slog`** — Structured logging (text in development, JSON in production)
- **`testify` + `httptest` + `miniredis`** — Unit, API, and WebSocket testing

---

## Project Structure

```text
.
├── cmd/api/main.go             # Entry point & graceful HTTP/worker shutdown
├── db/
│   ├── migrations/             # SQL migrations (also used as sqlc schema)
│   └── queries/                # sqlc SQL query definitions
├── internal/
│   ├── apperror/               # Typed HTTP/app errors & PG/validation mapping
│   ├── config/                 # Viper + godotenv env-only config loader
│   ├── database/               # Reusable pgxpool connector & Store (with ExecTx)
│   ├── db/                     # sqlc-generated models, Queries, and Querier
│   ├── handler/                # HTTP & WebSocket handlers (health, bulk email, jobs)
│   ├── logger/                 # slog logger builder
│   ├── mailer/                 # CSV email parser & simulated email sender
│   ├── middleware/             # RequestID, RequestLogger, Recovery, CORS, ErrorHandler
│   ├── progress/               # Redis progress store (job/{job_id} & job/{job_id}/{email})
│   ├── response/               # Consistent JSON responses & binding helpers
│   ├── server/                 # Gin router setup & 404/405 handlers
│   ├── service/                # BulkEmailService (async worker pool & DB/Redis/WS sync)
│   └── ws/                     # WebSocket subscription hub
├── .env.example                # Environment variable template
├── docker-compose.yml          # PostgreSQL & Redis containers
├── Makefile                    # Common dev commands
└── sqlc.yaml                   # sqlc configuration (pgx/v5 + interface generation)
```

---

## Quick Start

### 1. Prerequisites

- Go 1.24+
- PostgreSQL & Redis (local services or Docker)
- [`sqlc`](https://docs.sqlc.dev/en/latest/overview/install.html):
  ```bash
  go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest
  ```

### 2. Configure Environment

```bash
cp .env.example .env
```

Edit `.env` with your PostgreSQL (`DB_*`), Redis (`REDIS_*`), and worker (`EMAIL_*`) settings.

### 3. Start Dependencies & Apply Migrations

Start PostgreSQL and Redis via Docker Compose (or start Redis only if PostgreSQL is already running locally):

```bash
docker compose up -d
# or only Redis:
docker compose up -d redis
```

Apply SQL migrations:

```bash
make migrate-up
```

### 4. Run & Verify

```bash
make run
```

Check liveness and dependency readiness:

```bash
curl http://localhost:8080/health
# {"status":"running"}

curl http://localhost:8080/health/ready
# {"status":"ready"}
```

---

## API & WebSocket Endpoints

### `POST /send-bulk-emails`
Accepts `multipart/form-data` with:
- `file`: CSV file containing email addresses (single-column or multi-column with an `email` / `emails` / `email_address` header)
- `message`: Text message body to send

Creates a job in PostgreSQL (`jobs` + `emails` tables), initializes progress in Redis, starts asynchronous delivery, and returns `202 Accepted`:

```bash
printf "email\nabc@abc.com\nxyz@abc.com\nbounce@fail.test\n" > emails.csv

curl -X POST http://localhost:8080/send-bulk-emails \
  -F "message=Hello from bulk mailer" \
  -F "file=@emails.csv"
```

> **Note:** Addresses ending in `@fail.test` deterministically simulate a delivery failure (`status: "failed"`), while other valid addresses succeed (`status: "success"`). Delay per email is controlled by `EMAIL_SEND_DELAY`.

### `GET /jobs/:job_id`
Fetches current job progress from Redis (`job/{job_id}` hash), falling back to PostgreSQL if the Redis key is absent:

```bash
curl http://localhost:8080/jobs/<job_id>
```

Example response:
```json
{
  "data": {
    "job_id": "40d8272d-e395-44cb-bde1-f3694907214e",
    "total_emails": 3,
    "sent_emails": 3,
    "success_emails": 2,
    "failed_emails": 1,
    "status": "completed",
    "progress_percent": 100
  }
}
```

### WebSockets for Live Progress & Dashboard
- `GET /ws/jobs/:job_id` — Sends the initial job progress snapshot on connect and streams JSON updates as each email completes.
- `GET /ws/dashboard` — Streams JSON progress updates across all active jobs for a live dashboard.

### Data Storage Layout
- **PostgreSQL**
  - `jobs`: `job_id` (PK), `message`, `inserted_at`, `updated_at`
  - `emails`: `job_id` (FK → `jobs.job_id`), `email`, `status` (`pending` | `success` | `failed`), `inserted_at`, `updated_at`
- **Redis**
  - `job/{job_id}`: Hash storing `job_id`, `total_emails`, `sent_emails`, `success_emails`, `failed_emails`, `status`
  - `job/{job_id}/{email}`: String storing `success` or `failed`

---

## Common Commands

```bash
make test       # Run all tests with race detector
make vet        # Run go vet
make build      # Build binary to bin/api
make sqlc       # Regenerate internal/db from db/migrations and db/queries
make migrate-up # Apply *.up.sql files via psql
make db-up      # Start PostgreSQL container via Docker Compose
make db-down    # Stop Docker Compose services
```

---

## Extending the Boilerplate

1. **Add a table**: Create `db/migrations/000003_<name>.up.sql` and `.down.sql`.
2. **Add SQL queries**: Create `db/queries/<name>.sql` with `-- name: ...` annotations.
3. **Generate Go code**: Run `make sqlc`. `database.Store` automatically inherits all new `db.Querier` methods.
4. **Add handlers/services**: Depend on `database.Store` (or `db.Querier`), bind requests with `response.BindJSON` / `BindQuery` / `BindURI`, return errors via `response.Error(c, err)` or `c.Error(err)`, and register routes in `internal/server/router.go`.
