// Package app wires repos, services and handlers together.
package app

import (
	"context"
	"database/sql"
	"log/slog"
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
	"github.com/JustCreature/cooky/internal/journal"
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
	Journal *journal.Journal            // nil when nobody wants one
	Explain func(context.Context) error // what new products are. Run does that by itself, but not at once
	Chat    func(context.Context)       // answers messages in Telegram until it ends. Run does that, too. Nil without a token

	jobs []func(context.Context)
}

// Run does the background work until ctx ends: timer alerts, the Telegram bot and cleaning up.
func (a *App) Run(ctx context.Context) {
	ctx = a.Journal.Into(ctx)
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
	recipes := service.NewRecipes(recipeRepo, productRepo, hub, now)
	uploads := service.NewUploads(cfg.UploadDir(), systemRepo, now)
	book := NewJournal(cfg, now)
	if cfg.JournalDays == 0 {
		book = nil
	}
	g, err := gemini.Connect(ctx, cfg.GeminiKey, cfg.GeminiURL, nil)
	if err != nil {
		return nil, err
	}
	g.Wait = cfg.GeminiWait
	if cfg.GeminiKey != "" {
		slog.Info("gemini models", "plan", cfg.Gemini.Plan, "strong", cfg.Gemini.Strong, "spoken", cfg.Gemini.Spoken, "listening", cfg.Gemini.Listening)
	}
	// The best models are often overloaded. How long to wait for them depends on what somebody is doing meanwhile.
	writing := g.For(gemini.Task{Name: "writing", Models: cfg.Gemini.Strong, Thinking: gemini.Medium, Patience: 20 * time.Second, Timeout: 2 * time.Minute})
	watching := g.For(gemini.Task{Name: "watching", Models: cfg.Gemini.Strong, Thinking: gemini.Medium, Patience: 30 * time.Second, Timeout: 3 * time.Minute})
	looking := g.For(gemini.Task{Name: "looking", Models: cfg.Gemini.Strong, Thinking: gemini.Medium, Patience: 10 * time.Second, Timeout: 75 * time.Second}) // at photos
	talking := g.For(gemini.Task{Name: "talking", Models: cfg.Gemini.Strong, Thinking: gemini.Medium, Patience: 9 * time.Second, Timeout: 45 * time.Second})
	// 3.5 Flash-Lite passes the whole exam, but needs 3.4 s for half of its answers. When the best ones have no requests left, 3.1 is next: asked after 3 s,
	// it was faster in one of three cases, and it is wrong more often. After 6 s, people waited too long for a model that was stuck.
	hurried := g.For(gemini.Task{Name: "hurried", Models: cfg.Gemini.Spoken, Thinking: gemini.Medium, Patience: 5 * time.Second, Timeout: 30 * time.Second}) // out loud
	quick := g.For(gemini.Task{Name: "quick", Models: cfg.Gemini.Fast, Thinking: gemini.Minimal, Patience: 5 * time.Second, Timeout: 15 * time.Second})
	speech := g.For(gemini.Task{Name: "speech", Models: cfg.Gemini.Speech, Patience: 5 * time.Second, Timeout: 15 * time.Second})
	live, listening := g.For(gemini.Task{Name: "live", Models: cfg.Gemini.Live}), g.For(gemini.Task{Name: "listening", Models: cfg.Gemini.Listening})
	judge := gemini.NewJudge(g.For(gemini.Task{Name: "deciding", Models: cfg.Gemini.Decision, Patience: 4 * time.Second, Timeout: 8 * time.Second}), quick)
	matcher := service.NewMatcher(judge)
	fridge := service.NewFridge(productRepo, repo.NewShopping(db), uploads, matcher, hub, now)
	cooking := service.NewCooking(cookingRepo, recipes, fridge, hub, cfg.Zone, now)
	timersRepo := repo.NewTimers(db)
	timers := service.NewTimers(timersRepo, hub, now)
	improviser := service.NewImproviser(repo.NewImprovisations(db), timersRepo, recipes, fridge, settings, quick, writing, hub, cfg.Zone, now, cfg.NotePause)
	timers.Did = improviser.TimerDid
	clock := service.NewTimekeeper(cooking, recipes, improviser, timers)
	media := service.NewMedia(repo.NewMedia(db),
		&youtube.Client{HTTP: client, BaseURL: cfg.YouTubeURL, ThumbnailsURL: cfg.YTImageURL},
		&ytdlp.Client{Command: cfg.YTDLP}, uploads, cfg.MediaDir(), hub)
	music := service.NewMusic(&spotify.Client{
		HTTP: client, AccountsURL: cfg.SpotifyAccountsURL, APIURL: cfg.SpotifyURL, ClientID: cfg.SpotifyClientID,
		RedirectURL: spotify.CallbackURL(cfg.PublicURL), File: cfg.SpotifyFile(), Now: now,
	}, hub)
	memories := service.NewMemories(repo.NewMemories(db), repo.NewMacros(db), talking, quick, uploads, cfg.MemoryDir(), hub, cfg.Zone, now)
	stores := service.NewStores(repo.NewStores(db), fridge, quick, judge, uploads, settings, hub, ctx.Done())
	assistant := service.NewAssistant(writing, talking, recipes, cooking, fridge, settings, ctx.Done())
	mediaRecipes := service.NewMediaRecipes(assistant, media, watching)
	estimator := service.NewEstimator(repo.NewEstimates(db), fridge, quick, settings, hub)
	recipes.Estimates = estimator
	scanner := service.NewScanner(productRepo, &foodfacts.Client{HTTP: client, BaseURL: cfg.FactsURL}, quick, matcher, uploads, settings, fridge)
	macros := service.NewMacros(repo.NewMacros(db), productRepo, recipes, scanner, hub)

	feedback := service.NewFeedback(repo.NewFeedback(db), speech, quick, hub, now)

	actions := service.NewActions(service.ActionServices{
		Macros: macros, Fridge: fridge, Recipes: recipes, Notes: improviser, Cooking: cooking, Timers: timers, Clock: clock, Home: home, Ambient: ambient, Feedback: feedback,
		Scanner: scanner, Estimates: estimator, Matcher: matcher, Assistant: assistant, Settings: settings, Zone: cfg.Zone, Now: now,
	})
	local := &handler.Local{} // the assistant calls the endpoints, and one of the endpoints is the assistant
	operator := service.NewOperator(talking, looking, hurried, local, scanner, macros, repo.NewChats(db), settings, actions, cfg.Zone, now)
	local.Handler = handler.New(handler.Deps{
		System: system, Home: home, Ambient: ambient, Recipes: recipes, Cooking: cooking, Improviser: improviser, Timers: timers,
		Assistant: assistant, Fridge: fridge, Scanner: scanner, Uploads: uploads, Macros: macros, Media: media, MediaRecipes: mediaRecipes, Music: music,
		Memories: memories, Stores: stores, Voice: service.NewVoice(assistant, cooking, improviser, timers, clock, operator, quick, live, listening, judge, ctx.Done(), now), Settings: settings, Feedback: feedback, Actions: actions, Hub: hub, Journal: book, Web: web,
	})

	var talk func(context.Context)
	var notify func(context.Context, string) error
	infos := service.NewProductInfos(productRepo, quick, settings, hub)
	jobs := []func(context.Context){uploads.Run, infos.Run, estimator.Run, improviser.Run}
	if book != nil {
		jobs = append(jobs, book.Run)
	}
	if cfg.TelegramToken != "" {
		chat := bot.New(telegram.New(cfg.TelegramURL, cfg.TelegramToken), cfg.TelegramUserIDs, assistant, home, fridge, recipes, media, memories, stores,
			service.NewGroceries(scanner, fridge, matcher, looking), operator, mediaRecipes, feedback, macros, now)
		talk, actions.Write = chat.Run, chat.Tell
		jobs = append(jobs, talk)
		if len(cfg.TelegramUserIDs) > 0 {
			notify = chat.Notify
		}
	}
	jobs = append(jobs, media.Run, mediaRecipes.Run, music.Run, memories.Run, calendars.Run, service.NewAlerts(cookingRepo, timersRepo, hub, notify, now).Run)

	return &App{jobs: jobs, Hub: hub, Handler: local.Handler, Journal: book, Explain: infos.Explain, Chat: talk}, nil
}

// NewJournal returns the journal of a kitchen, also one that is not written any more.
func NewJournal(cfg config.Config, now func() time.Time) *journal.Journal {
	return &journal.Journal{
		Dir: cfg.JournalDir(), Zone: cfg.Zone, Now: now, Days: cfg.JournalDays, Private: cfg.JournalPrivate,
		Secrets: append([]string{cfg.GeminiKey, cfg.TelegramToken}, cfg.CalendarURLs...),
	}
}
