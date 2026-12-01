package config

import (
	"os"
	"strconv"
)

type Config struct {
	Port     string
	Env      string
	Database DatabaseConfig
	JWT      JWTConfig
	Email    EmailConfig
}

type DatabaseConfig struct {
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
	Host     string
	Port     string
	Email    string
	Password string
	From     string
	Enabled  string
}

func Load() *Config {
	return &Config{
		Port: os.Getenv("PORT"),
		Env:  os.Getenv("ENV"),
		Database: DatabaseConfig{
			Host:     os.Getenv("DB_HOST"),
			Port:     os.Getenv("DB_PORT"),
			User:     os.Getenv("DB_USER"),
			Password: os.Getenv("DB_PASSWORD"),
			Name:     os.Getenv("DB_NAME"),
			SSLMode:  os.Getenv("DB_SSLMODE"),
		},
		JWT: JWTConfig{
			Secret:          os.Getenv("JWT_SECRET"),
			AccessTokenTTL:  os.Getenv("JWT_ACCESS_TOKEN_TTL"),
			RefreshTokenTTL: os.Getenv("JWT_REFRESH_TOKEN_TTL"),
		},
		Email: EmailConfig{
			Host:     os.Getenv("MAIL_HOST"),
			Port:     os.Getenv("MAIL_PORT"),
			Email:    os.Getenv("MAIL_EMAIL"),
			Password: os.Getenv("MAIL_PASSWORD"),
			From:     os.Getenv("MAIL_FROM"),
			Enabled:  os.Getenv("MAIL_ENABLED"),
		},
	}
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
