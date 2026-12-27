// Package app wires repos, services and handlers together.
package app

import (
	"context"
	"database/sql"
	"net/http"
	"sync"
	"time"

	"github.com/JustCreature/cooky/internal/bot"
	"github.com/JustCreature/cooky/internal/config"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/foodfacts"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/handler"
	"github.com/JustCreature/cooky/internal/ical"
	"github.com/JustCreature/cooky/internal/photos"
	"github.com/JustCreature/cooky/internal/repo"
	"github.com/JustCreature/cooky/internal/service"
	"github.com/JustCreature/cooky/internal/spotify"
	"github.com/JustCreature/cooky/internal/telegram"
	"github.com/JustCreature/cooky/internal/weather"
	"github.com/JustCreature/cooky/internal/youtube"
	"github.com/JustCreature/cooky/internal/ytdlp"
)

// App is the assembled application.
type App struct {
	Hub     *events.Hub
	Handler http.Handler

	jobs []func(context.Context)
}

// Run does the background work until ctx ends: timer alerts, the Telegram bot and cleaning up.
func (a *App) Run(ctx context.Context) {
	var running sync.WaitGroup
	for _, job := range a.jobs {
		running.Go(func() { job(ctx) })
	}
	running.Wait()
}

// New assembles the application. Work that outlives its request stops when ctx ends.
// Tests pass their own clock and a config that points at fake services.
func New(ctx context.Context, cfg config.Config, db *sql.DB, web http.Handler, now func() time.Time) (*App, error) {
	hub := events.NewHub()
	settings := service.NewSettings(repo.NewSettings(db), hub, cfg.Country)
	client := &http.Client{Timeout: 10 * time.Second}

	systemRepo := repo.NewSystem(db)
	system := service.NewSystem(systemRepo, cfg.BackupDir())
	calendars := service.NewCalendars(&ical.Client{HTTP: client, Zone: cfg.Zone}, cfg.CalendarURLs, hub)
	home := service.NewHome(repo.NewHome(db), calendars, hub, cfg.Zone, now)
	ambient := service.NewAmbient(
		&weather.Client{HTTP: client, BaseURL: cfg.WeatherURL, Latitude: cfg.Latitude, Longitude: cfg.Longitude},
		&photos.Client{HTTP: client, BaseURL: cfg.PhotosURL},
		cfg.BackgroundDir(), hub, cfg.Zone, now,
	)

	recipeRepo, cookingRepo, productRepo := repo.NewRecipes(db), repo.NewCooking(db), repo.NewProducts(db)
	recipes := service.NewRecipes(recipeRepo, productRepo, hub)
	uploads := service.NewUploads(cfg.UploadDir(), systemRepo, now)
	// Recipes can take more than half a minute when Gemini is busy.
	ai, err := gemini.New(ctx, cfg.GeminiKey, cfg.GeminiURL, cfg.GeminiModels, 75*time.Second)
	if err != nil {
		return nil, err
	}
	quick, err := gemini.New(ctx, cfg.GeminiKey, cfg.GeminiURL, cfg.GeminiFastModels, 15*time.Second)
	if err != nil {
		return nil, err
	}
	video, err := gemini.New(ctx, cfg.GeminiKey, cfg.GeminiURL, cfg.GeminiVideoModels, 2*time.Minute)
	if err != nil {
		return nil, err
	}
	patient, err := gemini.New(ctx, cfg.GeminiKey, cfg.GeminiURL, cfg.GeminiFastModels, time.Minute) // for many photos at once
	if err != nil {
		return nil, err
	}
	fridge := service.NewFridge(productRepo, repo.NewShopping(db), uploads, service.NewMatcher(quick), hub, now)
	cooking := service.NewCooking(cookingRepo, recipeRepo, fridge, hub, now)
	media := service.NewMedia(repo.NewMedia(db),
		&youtube.Client{HTTP: client, BaseURL: cfg.YouTubeURL, ThumbnailsURL: cfg.YTImageURL},
		&ytdlp.Client{Command: cfg.YTDLP}, uploads, cfg.MediaDir(), hub)
	music := service.NewMusic(&spotify.Client{
		HTTP: client, AccountsURL: cfg.SpotifyAccountsURL, APIURL: cfg.SpotifyURL, ClientID: cfg.SpotifyClientID,
		RedirectURL: spotify.CallbackURL(cfg.PublicURL), File: cfg.SpotifyFile(), Now: now,
	}, hub)
	memories := service.NewMemories(repo.NewMemories(db), quick, uploads, cfg.MemoryDir(), hub, cfg.Zone, now)
	stores := service.NewStores(repo.NewStores(db), fridge, quick, uploads, settings, hub, ctx.Done())
	assistant := service.NewAssistant(ai, quick, recipes, cooking, fridge, settings, ctx.Done())
	mediaRecipes := service.NewMediaRecipes(assistant, media, video)
	scanner := service.NewScanner(productRepo, &foodfacts.Client{HTTP: client, BaseURL: cfg.FactsURL}, quick, uploads, settings, fridge)
	macros := service.NewMacros(repo.NewMacros(db), productRepo, recipes, scanner, hub)

	feedback := service.NewFeedback(repo.NewFeedback(db), quick, now)

	local := &handler.Local{} // the assistant calls the endpoints, and one of the endpoints is the assistant
	operator := service.NewOperator(quick, ai, local, scanner, macros, repo.NewChats(db), settings, cfg.Zone, now)
	local.Handler = handler.New(handler.Deps{
		System: system, Home: home, Ambient: ambient, Recipes: recipes, Cooking: cooking,
		Assistant: assistant, Fridge: fridge, Scanner: scanner, Uploads: uploads, Macros: macros, Media: media, MediaRecipes: mediaRecipes, Music: music,
		Memories: memories, Stores: stores, Voice: service.NewVoice(assistant, cooking, home, operator), Settings: settings, Feedback: feedback, Hub: hub, Web: web,
	})

	var notify func(context.Context, string) error
	jobs := []func(context.Context){uploads.Run}
	if cfg.TelegramToken != "" {
		chat := bot.New(telegram.New(cfg.TelegramURL, cfg.TelegramToken), cfg.TelegramUserIDs, assistant, home, fridge, recipes, media, memories, stores,
			service.NewGroceries(scanner, fridge, patient), operator, mediaRecipes, feedback, macros, now)
		jobs = append(jobs, chat.Run)
		if len(cfg.TelegramUserIDs) > 0 {
			notify = chat.Notify
		}
	}
	jobs = append(jobs, media.Run, mediaRecipes.Run, music.Run, memories.Run, calendars.Run, service.NewAlerts(cookingRepo, hub, notify, now).Run)

	return &App{jobs: jobs, Hub: hub, Handler: local.Handler}, nil
}
