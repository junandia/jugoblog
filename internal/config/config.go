// Package config membaca konfigurasi dari environment variable.
// Nilai asli ada di file .env lokal (tidak di-commit); contohnya .env.example.
package config

import "os"

// Config menampung konfigurasi aplikasi.
type Config struct {
	Port string
}

// Load membaca konfigurasi, dengan nilai default untuk development lokal.
func Load() Config {
	port := os.Getenv("APP_PORT")
	if port == "" {
		port = "8080"
	}
	return Config{Port: port}
}
