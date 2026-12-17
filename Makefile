APP_BIN := bin/api
SQLC := $(shell which sqlc 2>/dev/null || echo $(shell go env GOPATH)/bin/sqlc)

ifneq (,$(wildcard .env))
	include .env
	export
endif

DB_HOST ?= localhost
DB_PORT ?= 5432
DB_USER ?= postgres
DB_PASSWORD ?= postgres
APP_DB_PASSWORD ?= local-app-password
DB_NAME ?= go_starter
DB_SSLMODE ?= disable
DATABASE_URL ?= postgres://$(DB_USER):$(DB_PASSWORD)@$(DB_HOST):$(DB_PORT)/$(DB_NAME)?sslmode=$(DB_SSLMODE)

.PHONY: help run build test test-v test-integration vet sqlc db-up db-down migrate-up migrate-down seed tidy

help: ## Show available targets
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-16s\033[0m %s\n", $$1, $$2}'

run: ## Run the API server locally
	DB_USER=go_starter_app DB_PASSWORD="$(APP_DB_PASSWORD)" go run ./cmd/api

build: ## Build the API binary
	go build -o $(APP_BIN) ./cmd/api

test: ## Run all unit and API tests
	go test -race ./...

test-v: ## Run all tests with verbose output
	go test -v -race ./...

test-integration: ## Run PostgreSQL integration tests (requires TEST_DATABASE_URL)
	go test -v -race -tags=integration ./internal/integration/...

vet: ## Run go vet
	go vet ./...

sqlc: ## Regenerate sqlc Go code from SQL queries and migrations
	$(SQLC) generate

db-up: ## Start local PostgreSQL container via Docker Compose
	docker compose up -d postgres

db-down: ## Stop local PostgreSQL container
	docker compose down

migrate-up: ## Apply *.up.sql migrations in order using psql
	@for f in $$(ls db/migrations/*.up.sql 2>/dev/null | sort); do \
		echo "Applying $$f..."; \
		PGPASSWORD="$(DB_PASSWORD)" psql -h "$(DB_HOST)" -p "$(DB_PORT)" -U "$(DB_USER)" -d "$(DB_NAME)" -v ON_ERROR_STOP=1 -f "$$f"; \
	done

migrate-down: ## Apply *.down.sql migrations in reverse order using psql
	@for f in $$(ls db/migrations/*.down.sql 2>/dev/null | sort -r); do \
		echo "Reverting $$f..."; \
		PGPASSWORD="$(DB_PASSWORD)" psql -h "$(DB_HOST)" -p "$(DB_PORT)" -U "$(DB_USER)" -d "$(DB_NAME)" -v ON_ERROR_STOP=1 -f "$$f"; \
	done

seed: ## Apply seed data using psql
	PGPASSWORD="$(DB_PASSWORD)" psql -h "$(DB_HOST)" -p "$(DB_PORT)" -U "$(DB_USER)" -d "$(DB_NAME)" -v ON_ERROR_STOP=1 -f db/seed/seed.sql

tidy: ## Tidy go.mod and go.sum
	go mod tidy
