package config

import (
	"os"
	"path/filepath"
)

const Version = "0.2.1-alpha.1"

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
	cfg.StatusThemesDir = getEnv("STATUS_THEMES_DIR", filepath.Join(filepath.Dir(cfg.DBPath), "themes"))

	return cfg
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
