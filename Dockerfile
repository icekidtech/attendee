# Stage 1: Build Go binaries
FROM golang:1.21-alpine AS builder

WORKDIR /src

RUN apk add --no-cache git ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/seed ./cmd/seed

# Stage 2: Minimal runtime image
FROM alpine:3.20

WORKDIR /app

RUN apk add --no-cache ca-certificates tzdata \
 && adduser -D -H -u 10001 attendee \
 && mkdir -p /app/storage \
 && chown -R attendee:attendee /app

COPY --from=builder /out/api /app/api
COPY --from=builder /out/seed /app/seed
COPY --from=builder /src/db/migrations /app/db/migrations
COPY --from=builder /src/templates /app/templates

USER attendee

ENV PORT=10000 \
    ENV=production \
    MIGRATIONS_DIR=/app/db/migrations \
    UPLOAD_DIR=/app/storage

EXPOSE 10000

CMD ["/app/api"]
