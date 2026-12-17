// Package config membaca konfigurasi dari environment variable.
// Nilai asli ada di file .env lokal/server (tidak di-commit);
// contohnya .env.example. Kredensial tidak pernah hardcode di kode.
package config

import (
	"os"
	"strconv"
	"strings"
)

// Config menampung konfigurasi aplikasi.
type Config struct {
	Port      string
	Env       string // development, staging, production
	SiteURL   string // tanpa trailing slash, untuk canonical/sitemap/RSS
	NoIndex   bool   // true di staging: robots.txt disallow + X-Robots-Tag
	UploadDir string
	DBHost    string
	DBPort    string
	DBName    string
	DBUser    string
	DBPass    string
}

// Load membaca konfigurasi dari environment.
func Load() Config {
	cfg := Config{
		Port:      envOr("APP_PORT", "8080"),
		Env:       envOr("APP_ENV", "development"),
		SiteURL:   strings.TrimRight(envOr("SITE_URL", "https://junandia.my.id"), "/"),
		UploadDir: envOr("UPLOAD_DIR", "uploads"),
		DBHost:    os.Getenv("DB_HOST"),
		DBPort:    envOr("DB_PORT", "3306"),
		DBName:    os.Getenv("DB_NAME"),
		DBUser:    os.Getenv("DB_USER"),
		DBPass:    os.Getenv("DB_PASSWORD"),
	}
	if v := os.Getenv("NOINDEX"); v != "" {
		cfg.NoIndex, _ = strconv.ParseBool(v)
	} else {
		cfg.NoIndex = cfg.Env == "staging"
	}
	return cfg
}

// DBConfigured melaporkan apakah konfigurasi database lengkap.
// Bila tidak, aplikasi jalan mode dummy read-only (homepage contoh),
// supaya `go run ./cmd/jugoblog` tetap bisa dicoba tanpa database.
// Admin dan API butuh database dan akan menolak dengan pesan jelas.
func (c Config) DBConfigured() bool {
	return c.DBHost != "" && c.DBName != "" && c.DBUser != ""
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
