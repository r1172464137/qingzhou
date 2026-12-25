package config

import (
	"os"
	"path/filepath"
	"strconv"
)

const Version = "0.3.1"

type Config struct {
	Addr        string
	DBType      string
	DBPath      string
	DatabaseURL string
	JWTSecret   string
	LogDir      string
	// StatusThemesDir holds the status page themes the admin installs;
	// next to the database by default, so it is kept with the data volume.
	StatusThemesDir string
	// PlainAPI also answers the panel's own API outside the encrypted
	// gateway (internal/http/gateway), for scripts and debugging.
	PlainAPI bool
}

func FromEnv() Config {
	cfg := Config{
		Addr:        getEnv("SERVER_ADDR", ":6365"),
		DBType:      getEnv("DB_TYPE", "sqlite"),
		DBPath:      getEnv("DB_PATH", "data/qingzhou.db"),
		DatabaseURL: getEnv("DATABASE_URL", ""),
		JWTSecret:   getEnv("JWT_SECRET", ""),
		LogDir:      getEnv("LOG_DIR", "logs"),
	}
	cfg.PlainAPI, _ = strconv.ParseBool(getEnv("QINGZHOU_PLAIN_API", "0"))
	cfg.StatusThemesDir = getEnv("STATUS_THEMES_DIR", filepath.Join(filepath.Dir(cfg.DBPath), "themes"))

	return cfg
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
