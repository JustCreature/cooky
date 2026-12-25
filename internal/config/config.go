// Package config reads application settings from environment variables.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	_ "time/tzdata" // the Raspberry Pi image may not ship time zones
)

// Config holds every setting the server needs.
type Config struct {
	Addr      string
	DataDir   string
	Zone      *time.Location
	Latitude  string
	Longitude string

	// Third-party addresses, replaced by fakes in tests.
	WeatherURL string
	PhotosURL  string
	GeminiURL  string

	GeminiKey    string
	GeminiModels []string // tried in order
}

// Load reads the environment and falls back to local development defaults.
func Load() (Config, error) {
	zone, err := time.LoadLocation(env("TIMEZONE", "Europe/Berlin"))
	if err != nil {
		return Config{}, fmt.Errorf("TIMEZONE: %w", err)
	}
	return Config{
		Addr:         env("ADDR", "127.0.0.1:8080"),
		DataDir:      env("DATA_DIR", "./data"),
		Zone:         zone,
		Latitude:     env("LATITUDE", "52.52"),
		Longitude:    env("LONGITUDE", "13.405"),
		WeatherURL:   env("WEATHER_URL", "https://api.open-meteo.com"),
		PhotosURL:    env("PHOTOS_URL", "https://picsum.photos"),
		GeminiURL:    env("GEMINI_URL", "https://generativelanguage.googleapis.com"),
		GeminiKey:    env("GEMINI_API_KEY", ""),
		GeminiModels: parseList(env("GEMINI_MODELS", "gemini-4-hydrogen,gemini-3.5-flash")),
	}, nil
}

// DBPath is the location of the SQLite file.
func (c Config) DBPath() string { return filepath.Join(c.DataDir, "kitchen.db") }

// BackupDir is where database snapshots are written.
func (c Config) BackupDir() string { return filepath.Join(c.DataDir, "backups") }

// BackgroundDir is where daily background photos are cached.
func (c Config) BackgroundDir() string { return filepath.Join(c.DataDir, "backgrounds") }

// parseList reads a comma-separated list. Spaces around entries and empty entries are ignored.
func parseList(list string) []string {
	var parts []string
	for part := range strings.SplitSeq(list, ",") {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	return parts
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
