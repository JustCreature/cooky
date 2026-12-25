// Package config reads application settings from environment variables.
package config

import (
	"os"
	"path/filepath"
)

// Config holds every setting the server needs.
type Config struct {
	Addr    string
	DataDir string
}

// Load reads the environment and falls back to local development defaults.
func Load() Config {
	return Config{
		Addr:    env("ADDR", "127.0.0.1:8080"),
		DataDir: env("DATA_DIR", "./data"),
	}
}

// DBPath is the location of the SQLite file.
func (c Config) DBPath() string { return filepath.Join(c.DataDir, "kitchen.db") }

// BackupDir is where database snapshots are written.
func (c Config) BackupDir() string { return filepath.Join(c.DataDir, "backups") }

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
