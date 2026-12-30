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

	GeminiKey  string
	Gemini     Models
	GeminiWait time.Duration // more time for every answer. Only the exam needs it, because it holds questions back to keep to the limits of the key

	NotePause time.Duration // of people who improvise a dish, after which they have finished a sentence

	TelegramToken   string
	TelegramUserIDs []int64 // the only people the bot talks to

	JournalDays    int  // how long the journal is kept. 0 means that there is none
	JournalPrivate bool // whether it has the words of talk that was not meant for the assistant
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
	pause, err := time.ParseDuration(env("NOTE_PAUSE", "4s"))
	if err != nil {
		return Config{}, fmt.Errorf("NOTE_PAUSE: %w", err)
	}
	days, err := strconv.Atoi(env("JOURNAL_DAYS", "90"))
	if err != nil || days < 0 {
		return Config{}, fmt.Errorf("JOURNAL_DAYS must be a number of days, or 0 for no journal, not %q", env("JOURNAL_DAYS", ""))
	}
	private, err := strconv.ParseBool(env("JOURNAL_PRIVATE", "true"))
	if err != nil {
		return Config{}, fmt.Errorf("JOURNAL_PRIVATE must be true or false, not %q", env("JOURNAL_PRIVATE", ""))
	}
	models, err := loadModels()
	if err != nil {
		return Config{}, err
	}
	return Config{
		Addr:               env("ADDR", defaultAddr),
		DataDir:            env("DATA_DIR", "./data"),
		Zone:               zone,
		Latitude:           env("LATITUDE", "52.52"),
		Longitude:          env("LONGITUDE", "13.405"),
		Country:            env("COUNTRY", "Germany"),
		WeatherURL:         env("WEATHER_URL", "https://api.open-meteo.com"),
		PhotosURL:          env("PHOTOS_URL", "https://picsum.photos"),
		GeminiURL:          env("GEMINI_URL", "https://generativelanguage.googleapis.com"),
		GeminiKey:          env("GEMINI_API_KEY", ""),
		Gemini:             models,
		NotePause:          pause,
		FactsURL:           env("FOOD_FACTS_URL", "https://world.openfoodfacts.org"),
		YouTubeURL:         env("YOUTUBE_URL", "https://www.youtube.com"),
		YTImageURL:         env("YOUTUBE_IMAGE_URL", "https://i.ytimg.com"),
		YTDLP:              env("YT_DLP", "yt-dlp"),
		SpotifyAccountsURL: env("SPOTIFY_ACCOUNTS_URL", "https://accounts.spotify.com"),
		SpotifyURL:         env("SPOTIFY_URL", "https://api.spotify.com"),
		PublicURL:          env("PUBLIC_URL", "http://"+env("ADDR", defaultAddr)),
		SpotifyClientID:    env("SPOTIFY_CLIENT_ID", ""),
		CalendarURLs:       parseList(env("CALENDAR_URLS", "")),
		TelegramURL:        env("TELEGRAM_URL", "https://api.telegram.org"),
		TelegramToken:      env("TELEGRAM_BOT_TOKEN", ""),
		TelegramUserIDs:    users,
		JournalDays:        days,
		JournalPrivate:     private,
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

// JournalDir is where the journal is written. It has private things, so it is not part of the backups.
func (c Config) JournalDir() string { return filepath.Join(c.DataDir, "journal") }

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
