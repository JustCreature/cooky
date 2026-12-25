// Package app wires repos, services and handlers together.
package app

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/JustCreature/cooky/internal/config"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/handler"
	"github.com/JustCreature/cooky/internal/photos"
	"github.com/JustCreature/cooky/internal/repo"
	"github.com/JustCreature/cooky/internal/service"
	"github.com/JustCreature/cooky/internal/weather"
)

// App is the assembled application.
type App struct {
	Hub     *events.Hub
	System  *service.System
	Handler http.Handler
}

// New assembles the application. Work that outlives its request stops when ctx ends.
// Tests pass their own clock and a config that points at fake services.
func New(ctx context.Context, cfg config.Config, db *sql.DB, web http.Handler, now func() time.Time) (*App, error) {
	hub := events.NewHub()
	client := &http.Client{Timeout: 10 * time.Second}

	system := service.NewSystem(repo.NewSystem(db), cfg.BackupDir())
	home := service.NewHome(repo.NewHome(db), hub, cfg.Zone, now)
	ambient := service.NewAmbient(
		&weather.Client{HTTP: client, BaseURL: cfg.WeatherURL, Latitude: cfg.Latitude, Longitude: cfg.Longitude},
		&photos.Client{HTTP: client, BaseURL: cfg.PhotosURL},
		cfg.BackgroundDir(), cfg.Zone, now,
	)

	recipeRepo, cookingRepo := repo.NewRecipes(db), repo.NewCooking(db)
	recipes := service.NewRecipes(recipeRepo, hub)
	cooking := service.NewCooking(cookingRepo, recipeRepo, hub, now)

	ai, err := gemini.New(ctx, cfg.GeminiKey, cfg.GeminiURL, cfg.GeminiModels)
	if err != nil {
		return nil, err
	}
	assistant := service.NewAssistant(ai, recipes, cooking, ctx.Done())

	return &App{
		Hub:    hub,
		System: system,
		Handler: handler.New(handler.Deps{
			System: system, Home: home, Ambient: ambient, Recipes: recipes, Cooking: cooking,
			Assistant: assistant, Hub: hub, Web: web,
		}),
	}, nil
}
