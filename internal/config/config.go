// Package config reads application settings from environment variables.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the Raspberry Pi image may not ship time zones
)

const defaultAddr = "127.0.0.1:8080"

// Config holds every setting the server needs.
type Config struct {
	Addr      string
	DataDir   string
	Zone      *time.Location
	Latitude  string
	Longitude string
	Country   string // where the household shops, in English

	// Third-party addresses, replaced by fakes in tests.
	WeatherURL  string
	PhotosURL   string
	GeminiURL   string
	TelegramURL string
	FactsURL    string // Open Food Facts
	YouTubeURL  string
	YTImageURL  string // YouTube preview pictures

	SpotifyAccountsURL string
	SpotifyURL         string

	PublicURL       string // address of the app in the browser
	SpotifyClientID string

	CalendarURLs []string // secret iCal addresses

	YTDLP string // command that downloads reels

	// Models are tried in order, the best ones first.
	GeminiKey            string
	GeminiModels         []string // write recipes, watch videos and answer people
	GeminiFastModels     []string // understand short messages and read labels
	GeminiDecisionModels []string // choose from a fixed set of answers
	GeminiSpeechModels   []string // write down recordings
	GeminiLiveModels     []string // have conversations by voice
	// GeminiListeningModels hear everything while the microphone is always on. They can stay silent, and have no small daily limit.
	GeminiListeningModels []string

	TelegramToken   string
	TelegramUserIDs []int64 // the only people the bot talks to
}

// Load reads the environment and falls back to local development defaults.
func Load() (Config, error) {
	zone, err := time.LoadLocation(env("TIMEZONE", "Europe/Berlin"))
	if err != nil {
		return Config{}, fmt.Errorf("TIMEZONE: %w", err)
	}
	users, err := parseIDs(env("ALLOWED_TELEGRAM_USER_IDS", ""))
	if err != nil {
		return Config{}, fmt.Errorf("ALLOWED_TELEGRAM_USER_IDS: %w", err)
	}
	return Config{
		Addr:       env("ADDR", defaultAddr),
		DataDir:    env("DATA_DIR", "./data"),
		Zone:       zone,
		Latitude:   env("LATITUDE", "52.52"),
		Longitude:  env("LONGITUDE", "13.405"),
		Country:    env("COUNTRY", "Germany"),
		WeatherURL: env("WEATHER_URL", "https://api.open-meteo.com"),
		PhotosURL:  env("PHOTOS_URL", "https://picsum.photos"),
		GeminiURL:  env("GEMINI_URL", "https://generativelanguage.googleapis.com"),
		GeminiKey:  env("GEMINI_API_KEY", ""),
		GeminiModels: parseList(env("GEMINI_MODELS", "gemini-helium,gemini-4-hydrogen,gemini-3.8-flash,gemini-3.6-flash,"+
			"gemini-3-flash-preview,gemini-3.5-flash-lite,gemini-3.1-flash-lite,gemma-4-31b-it,gemma-4-26b-a4b-it")),
		// The last ones are too good for this. They only help when the small ones have no requests left.
		GeminiFastModels: parseList(env("GEMINI_FAST_MODELS", "gemini-3.5-flash-lite,gemini-3.1-flash-lite,"+
			"gemini-3-flash-preview,gemini-3.6-flash,gemini-3.8-flash,gemini-4-hydrogen,gemini-helium,gemma-4-31b-it,gemma-4-26b-a4b-it")),
		GeminiDecisionModels:  parseList(env("GEMINI_DECISION_MODELS", "gemini-decision-2")),
		GeminiSpeechModels:    parseList(env("GEMINI_SPEECH_MODELS", "gemini-transcribe-1,gemini-3.5-transcribe")),
		GeminiListeningModels: parseList(env("GEMINI_LISTENING_MODELS", "gemini-4-live,gemini-3.8-live,gemini-live-1")),
		GeminiLiveModels:      parseList(env("GEMINI_LIVE_MODELS", "gemini-live-1,gemini-4-live,gemini-3.8-live,gemini-3.1-flash-live-preview")),
		FactsURL:              env("FOOD_FACTS_URL", "https://world.openfoodfacts.org"),
		YouTubeURL:            env("YOUTUBE_URL", "https://www.youtube.com"),
		YTImageURL:            env("YOUTUBE_IMAGE_URL", "https://i.ytimg.com"),
		YTDLP:                 env("YT_DLP", "yt-dlp"),
		SpotifyAccountsURL:    env("SPOTIFY_ACCOUNTS_URL", "https://accounts.spotify.com"),
		SpotifyURL:            env("SPOTIFY_URL", "https://api.spotify.com"),
		PublicURL:             env("PUBLIC_URL", "http://"+env("ADDR", defaultAddr)),
		SpotifyClientID:       env("SPOTIFY_CLIENT_ID", ""),
		CalendarURLs:          parseList(env("CALENDAR_URLS", "")),
		TelegramURL:           env("TELEGRAM_URL", "https://api.telegram.org"),
		TelegramToken:         env("TELEGRAM_BOT_TOKEN", ""),
		TelegramUserIDs:       users,
	}, nil
}

// DBPath is the location of the SQLite file.
func (c Config) DBPath() string { return filepath.Join(c.DataDir, "kitchen.db") }

// BackupDir is where database snapshots are written.
func (c Config) BackupDir() string { return filepath.Join(c.DataDir, "backups") }

// BackgroundDir is where daily background photos are cached.
func (c Config) BackgroundDir() string { return filepath.Join(c.DataDir, "backgrounds") }

// UploadDir is where product and recipe pictures are stored.
func (c Config) UploadDir() string { return filepath.Join(c.DataDir, "uploads") }

// MediaDir is where downloaded reels are stored.
func (c Config) MediaDir() string { return filepath.Join(c.DataDir, "media") }

// MemoryDir is where people put text files with memories.
func (c Config) MemoryDir() string { return filepath.Join(c.DataDir, "memories") }

// SpotifyFile holds the Spotify sign-in. It is secret and not part of the backups.
func (c Config) SpotifyFile() string { return filepath.Join(c.DataDir, "spotify.json") }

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

// parseIDs reads a comma-separated list of numbers.
func parseIDs(list string) ([]int64, error) {
	var ids []int64
	for _, part := range parseList(list) {
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
