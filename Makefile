.PHONY: build up down migrate test lint clean

# Build the Gateway binary.
build:
	go build -o bin/gateway ./cmd/gateway/

# Start all services via docker compose.
up:
	docker compose up -d

# Stop all services.
down:
	docker compose down

# Run PG migrations.
migrate:
	docker compose exec -T postgres psql -U gateway -d gateway < migrations/001_create_sessions.up.sql

# Run tests.
test:
	go test ./... -v -count=1

# Lint with go vet.
lint:
	go vet ./...

# Format code.
fmt:
	go fmt ./...

# Tidy dependencies.
tidy:
	go mod tidy

# Full CI check: tidy → vet → build → test.
ci: tidy lint build test

# Clean build artifacts.
clean:
	rm -rf bin/
