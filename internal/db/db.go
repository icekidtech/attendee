package db

import (
	"database/sql"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"

	_ "github.com/lib/pq"
)

type DB struct {
	*sql.DB
}

func New(host, port, user, password, name, sslmode string) (*DB, error) {
	connStr := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		host, port, user, password, name, sslmode)
	return openAndPing(connStr)
}

// NewFromURL connects using a PostgreSQL connection URL (e.g. Render's DATABASE_URL).
// If sslmode is not specified and the host is non-local, sslmode=require is added.
func NewFromURL(databaseURL string) (*DB, error) {
	connStr := strings.TrimSpace(databaseURL)
	if u, err := url.Parse(connStr); err == nil {
		q := u.Query()
		if q.Get("sslmode") == "" {
			host := strings.ToLower(u.Hostname())
			if host != "localhost" && host != "127.0.0.1" && host != "" {
				q.Set("sslmode", "require")
				u.RawQuery = q.Encode()
				connStr = u.String()
			}
		}
	}
	return openAndPing(connStr)
}

func openAndPing(connStr string) (*DB, error) {
	sqlDB, err := sql.Open("postgres", connStr)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// Set connection pool settings
	sqlDB.SetMaxOpenConns(25)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(5 * time.Minute)

	// Test connection
	if err := sqlDB.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	log.Println("Database connection established")

	return &DB{sqlDB}, nil
}

func (d *DB) Close() error {
	return d.DB.Close()
}
