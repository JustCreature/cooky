// Package handler exposes the HTTP API. Endpoints translate between HTTP and services.
package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/journal"
	"github.com/JustCreature/cooky/internal/service"
)

// Deps are the services the endpoints call.
type Deps struct {
	System       *service.System
	Home         *service.Home
	Ambient      *service.Ambient
	Recipes      *service.Recipes
	Cooking      *service.Cooking
	Improviser   *service.Improviser
	Timers       *service.Timers
	Assistant    *service.Assistant
	Fridge       *service.Fridge
	Scanner      *service.Scanner
	Uploads      *service.Uploads
	Macros       *service.Macros
	Media        *service.Media
	MediaRecipes *service.MediaRecipes
	Music        *service.Music
	Memories     *service.Memories
	Stores       *service.Stores
	Voice        *service.Voice
	Settings     *service.Settings
	Feedback     *service.Feedback
	Actions      *service.Actions
	Hub          *events.Hub
	Journal      *journal.Journal
	Web          http.Handler // serves everything outside /api/
}

// New returns the complete HTTP handler.
func New(d Deps) http.Handler {
	mux := http.NewServeMux()
	newAPI(mux, d)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	})
	mux.Handle("/", d.Web)
	// The app has no login (the network is the boundary), so stop other
	// websites opened in the same browser from changing data.
	return http.NewCrossOriginProtection().Handler(inJournal(d.Journal, mux))
}

// Spec returns the OpenAPI document as YAML.
func Spec() ([]byte, error) {
	return newAPI(http.NewServeMux(), Deps{}).OpenAPI().YAML()
}

func newAPI(mux *http.ServeMux, d Deps) huma.API {
	cfg := huma.DefaultConfig("Kitchen Hub API", "1.0.0")
	cfg.OpenAPIPath = "/api/openapi"
	cfg.DocsPath = "/api/docs"
	cfg.DocsRenderer = huma.DocsRendererSwaggerUI
	cfg.SchemasPath = "" // together with CreateHooks: no "$schema" field in every response
	cfg.CreateHooks = nil
	api := humago.New(mux, cfg)
	api.UseMiddleware(noteChanges(api))

	registerSystem(api, d.System)
	registerHome(api, d.Home, d.Ambient)
	registerRecipes(api, d.Recipes)
	registerCooking(api, d.Cooking)
	registerImprovising(api, d.Improviser)
	registerTimers(api, d.Timers)
	registerAssistant(api, d.Assistant)
	registerFridge(api, d.Fridge)
	registerScanner(api, d.Scanner, d.Uploads)
	registerShopping(api, d.Fridge)
	registerMacros(api, d.Macros)
	registerMedia(api, d.Media, d.MediaRecipes)
	registerMusic(api, d.Music)
	registerMemories(api, d.Memories)
	registerStores(api, d.Stores)
	registerVoice(api, d.Voice)
	registerSettings(api, d.Settings)
	registerFeedback(api, d.Feedback)
	registerActions(api, d.Actions)
	registerStream(api, d.Hub)
	return api
}

// register adds an endpoint and gives all endpoints the same error handling:
// domain errors get their status code, anything unexpected is logged and hidden.
func register[I, O any](api huma.API, op huma.Operation, h func(context.Context, *I) (*O, error)) {
	huma.Register(api, op, func(ctx context.Context, in *I) (*O, error) {
		out, err := h(ctx, in)
		if err == nil {
			return out, nil
		}
		var status huma.StatusError
		switch {
		case errors.As(err, &status):
			return nil, err
		case errors.Is(err, domain.ErrNotFound):
			return nil, huma.Error404NotFound(err.Error())
		case errors.Is(err, domain.ErrConflict):
			return nil, huma.Error409Conflict(err.Error())
		case errors.Is(err, domain.ErrInvalid):
			return nil, huma.Error422UnprocessableEntity(err.Error())
		case errors.Is(err, domain.ErrUnavailable):
			return nil, huma.Error503ServiceUnavailable(err.Error())
		}
		slog.ErrorContext(ctx, "request failed", "operation", op.OperationID, "err", err)
		return nil, huma.Error500InternalServerError("internal error")
	})
}
