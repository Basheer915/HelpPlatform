package config

import (
	"fmt"
	"os"
	"strings"
)

type Config struct {
	Role          string
	HTTPAddress   string
	DatabaseURL   string
	RedisAddress  string
	RedisPassword string
}

func Load() (Config, error) {
	cfg := Config{
		Role:          env("APP_ROLE", "api"),
		HTTPAddress:   env("HTTP_ADDR", ":8080"),
		DatabaseURL:   os.Getenv("DATABASE_URL"),
		RedisAddress:  env("REDIS_ADDR", "redis:6379"),
		RedisPassword: os.Getenv("REDIS_PASSWORD"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL must be set")
	}
	if cfg.Role != "api" && cfg.Role != "worker" {
		return Config{}, fmt.Errorf("APP_ROLE must be api or worker")
	}
	return cfg, nil
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
