.PHONY: help build run dev migrate-up migrate-down sqlc-gen deps test clean

help:
	@echo "Available commands:"
	@echo "  make deps              - Download Go dependencies"
	@echo "  make build             - Build the application"
	@echo "  make run               - Run the application (requires .env)"
	@echo "  make dev               - Run with hot-reload (requires air)"
	@echo "  make migrate-up        - Run migrations (requires .env)"
	@echo "  make migrate-down      - Rollback migrations (requires .env)"
	@echo "  make migrate-status    - Show migration status (requires .env)"
	@echo "  make sqlc-gen          - Generate SQLC code"
	@echo "  make test              - Run tests"
	@echo "  make clean             - Clean build artifacts"

deps:
	go mod download
	go mod tidy

build: deps
	mkdir -p bin
	go build -o bin/api ./cmd/api

run: build
	./bin/api

dev: deps
	air

migrate-up:
	@test -n "$(DB_HOST)" || (echo "Error: DB_HOST not set in .env"; exit 1)
	@test -n "$(DB_PORT)" || (echo "Error: DB_PORT not set in .env"; exit 1)
	@test -n "$(DB_USER)" || (echo "Error: DB_USER not set in .env"; exit 1)
	@test -n "$(DB_PASSWORD)" || (echo "Error: DB_PASSWORD not set in .env"; exit 1)
	@test -n "$(DB_NAME)" || (echo "Error: DB_NAME not set in .env"; exit 1)
	migrate -path db/migrations -database "postgres://$(DB_USER):$(DB_PASSWORD)@$(DB_HOST):$(DB_PORT)/$(DB_NAME)?sslmode=disable" up

migrate-down:
	@test -n "$(DB_HOST)" || (echo "Error: DB_HOST not set in .env"; exit 1)
	@test -n "$(DB_PORT)" || (echo "Error: DB_PORT not set in .env"; exit 1)
	@test -n "$(DB_USER)" || (echo "Error: DB_USER not set in .env"; exit 1)
	@test -n "$(DB_PASSWORD)" || (echo "Error: DB_PASSWORD not set in .env"; exit 1)
	@test -n "$(DB_NAME)" || (echo "Error: DB_NAME not set in .env"; exit 1)
	migrate -path db/migrations -database "postgres://$(DB_USER):$(DB_PASSWORD)@$(DB_HOST):$(DB_PORT)/$(DB_NAME)?sslmode=disable" down

migrate-status:
	@test -n "$(DB_HOST)" || (echo "Error: DB_HOST not set in .env"; exit 1)
	@test -n "$(DB_PORT)" || (echo "Error: DB_PORT not set in .env"; exit 1)
	@test -n "$(DB_USER)" || (echo "Error: DB_USER not set in .env"; exit 1)
	@test -n "$(DB_PASSWORD)" || (echo "Error: DB_PASSWORD not set in .env"; exit 1)
	@test -n "$(DB_NAME)" || (echo "Error: DB_NAME not set in .env"; exit 1)
	migrate -path db/migrations -database "postgres://$(DB_USER):$(DB_PASSWORD)@$(DB_HOST):$(DB_PORT)/$(DB_NAME)?sslmode=disable" version

sqlc-gen:
	sqlc generate

test:
	go test -v ./...

clean:
	rm -rf bin/
	go clean
