package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	Port               string
	Env                string
	Database           DatabaseConfig
	JWT                JWTConfig
	Email              EmailConfig
	SigningSecret      string
	UploadDir          string
	MigrationsDir      string
	AutoMigrate        bool
	FrontendAdminURL   string
	FrontendStudentURL string
	AutoCloseInterval  time.Duration
	RateLimitEnabled   bool
	ReconnectGraceMins int
}

type DatabaseConfig struct {
	URL      string
	Host     string
	Port     string
	User     string
	Password string
	Name     string
	SSLMode  string
}

type JWTConfig struct {
	Secret          string
	AccessTokenTTL  string
	RefreshTokenTTL string
}

type EmailConfig struct {
	ApiKey  string
	From    string
	Enabled string
}

func Load() *Config {
	jwtSecret := getEnvDefault("JWT_SECRET", "dev-secret-change-in-production")
	signingSecret := getEnvDefault("SIGNING_SECRET", jwtSecret)

	autoCloseInterval := 30 * time.Second
	if raw := os.Getenv("SESSION_AUTO_CLOSE_INTERVAL"); raw != "" {
		if parsed, err := ParseDuration(raw); err == nil && parsed > 0 {
			autoCloseInterval = parsed
		}
	}

	rateLimitEnabled := true
	if raw := os.Getenv("RATE_LIMIT_ENABLED"); raw != "" {
		rateLimitEnabled = raw == "true" || raw == "1" || raw == "yes"
	}

	graceMins := 5
	if raw := os.Getenv("CHECKIN_RECONNECT_GRACE_MINS"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
			graceMins = parsed
		}
	}

	return &Config{
		Port: getEnvDefault("PORT", "8088"),
		Env:  getEnvDefault("ENV", "development"),
		Database: DatabaseConfig{
			URL:      os.Getenv("DATABASE_URL"),
			Host:     getEnvDefault("DB_HOST", "localhost"),
			Port:     getEnvDefault("DB_PORT", "5432"),
			User:     getEnvDefault("DB_USER", "postgres"),
			Password: getEnvDefault("DB_PASSWORD", "postgres"),
			Name:     getEnvDefault("DB_NAME", "attendee"),
			SSLMode:  getEnvDefault("DB_SSLMODE", "disable"),
		},
		JWT: JWTConfig{
			Secret:          jwtSecret,
			AccessTokenTTL:  getEnvDefault("JWT_ACCESS_TOKEN_TTL", "15m"),
			RefreshTokenTTL: getEnvDefault("JWT_REFRESH_TOKEN_TTL", "7d"),
		},
		Email: EmailConfig{
			ApiKey:  os.Getenv("RESEND_API_KEY"),
			From:    getEnvDefault("MAIL_FROM", "noreply@attendee.local"),
			Enabled: os.Getenv("MAIL_ENABLED"),
		},
		SigningSecret:      signingSecret,
		UploadDir:          getEnvDefault("UPLOAD_DIR", "./storage"),
		MigrationsDir:      getEnvDefault("MIGRATIONS_DIR", "./db/migrations"),
		AutoMigrate:        GetEnvBool("AUTO_MIGRATE"),
		FrontendAdminURL:   getEnvDefault("FRONTEND_URL_ADMIN", "http://localhost:3000/admin"),
		FrontendStudentURL: getEnvDefault("FRONTEND_URL_STUDENT", "http://localhost:3000/student"),
		AutoCloseInterval:  autoCloseInterval,
		RateLimitEnabled:   rateLimitEnabled,
		ReconnectGraceMins: graceMins,
	}
}

func getEnvDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func GetEnvInt(key string) int {
	valStr := os.Getenv(key)
	if val, err := strconv.Atoi(valStr); err == nil {
		return val
	}
	return 0
}

func GetEnvBool(key string) bool {
	val := os.Getenv(key)
	return val == "true" || val == "1" || val == "yes"
}
