.PHONY: help build run dev migrate-up migrate-down sqlc-gen deps test clean

help:
	@echo "Available commands:"
	@echo "  make deps          - Download Go dependencies"
	@echo "  make build         - Build the application"
	@echo "  make run           - Run the application"
	@echo "  make dev           - Run with hot-reload (requires air)"
	@echo "  make migrate-up    - Run migrations"
	@echo "  make migrate-down  - Rollback migrations"
	@echo "  make sqlc-gen      - Generate SQLC code"
	@echo "  make test          - Run tests"
	@echo "  make clean         - Clean build artifacts"

deps:
	go mod download
	go mod tidy

build:
	mkdir -p bin
	go build -o bin/api ./cmd/api

run: build
	./bin/api

dev:
	air

migrate-up:
	migrate -path db/migrations -database "postgres://$(DB_USER):$(DB_PASSWORD)@$(DB_HOST):$(DB_PORT)/$(DB_NAME)?sslmode=disable" up

migrate-down:
	migrate -path db/migrations -database "postgres://$(DB_USER):$(DB_PASSWORD)@$(DB_HOST):$(DB_PORT)/$(DB_NAME)?sslmode=disable" down

sqlc-gen:
	sqlc generate

test:
	go test -v ./...

clean:
	rm -rf bin/
	go clean
