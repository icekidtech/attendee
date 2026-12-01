.PHONY: help build run dev migrate-up migrate-down migrate-status sqlc-gen deps test clean seed

help:
	@echo "Available commands:"
	@echo "  make deps              - Download Go dependencies"
	@echo "  make build             - Build the application"
	@echo "  make run               - Run the application (requires .env)"
	@echo "  make dev               - Run with hot-reload (requires air)"
	@echo "  make migrate-up        - Run migrations (requires .env)"
	@echo "  make migrate-down      - Rollback migrations (requires .env)"
	@echo "  make migrate-status    - Show migration status (requires .env)"
	@echo "  make seed              - Create initial Super Admin account"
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
	@bash -c 'set -a; source .env; set +a; for file in $$(ls -1 db/migrations/*.sql | sort); do echo "Running $$file..."; PGPASSWORD=$$DB_PASSWORD psql -h $$DB_HOST -U $$DB_USER -d $$DB_NAME -f $$file || exit 1; done'

migrate-down:
	@echo "Warning: Rollback must be done manually or implement DOWN migration"
	@echo "Current migration: 001_init.sql"

migrate-status:
	@bash -c 'set -a; source .env; set +a; PGPASSWORD=$$DB_PASSWORD psql -h $$DB_HOST -U $$DB_USER -d $$DB_NAME -c "SELECT table_name FROM information_schema.tables WHERE table_schema = '\''public'\''"'

seed:
	go run ./cmd/seed/main.go

sqlc-gen:
	sqlc generate

test:
	go test -v ./...

clean:
	rm -rf bin/
	go clean
