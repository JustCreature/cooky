package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
)

type homeOutput struct {
	Body struct {
		Events []domain.HomeItem `json:"events" nullable:"false" doc:"Today's calendar events"`
		Tasks  []domain.HomeItem `json:"tasks" nullable:"false" doc:"All tasks, open ones first"`
	}
}

type versionOutput struct {
	Body struct {
		Version string `json:"version"`
	}
}

type createItemInput struct {
	Body struct {
		Type  string     `json:"type" enum:"task,calendar"`
		Title string     `json:"title" minLength:"1" maxLength:"200"`
		DueAt *time.Time `json:"due_at,omitempty" doc:"Required for calendar events"`
	}
}

type itemOutput struct {
	Body domain.HomeItem
}

type updateItemInput struct {
	ID   int64 `path:"id"`
	Body struct {
		IsCompleted bool `json:"is_completed"`
	}
}

type idInput struct {
	ID int64 `path:"id"`
}

type weatherOutput struct {
	Body domain.Weather
}

type imageOutput struct {
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	Body         []byte
}

func registerHome(api huma.API, home *service.Home, ambient *service.Ambient) {
	tags := []string{"Home"}

	register(api, huma.Operation{
		OperationID: "get-home", Method: http.MethodGet, Path: "/api/home", Tags: tags,
		Summary: "Today's calendar and the kitchen tasks",
	}, func(ctx context.Context, _ *struct{}) (*homeOutput, error) {
		events, tasks, err := home.Today(ctx)
		if err != nil {
			return nil, err
		}
		out := &homeOutput{}
		out.Body.Events, out.Body.Tasks = events, tasks
		return out, nil
	})

	register(api, huma.Operation{
		OperationID: "create-home-item", Method: http.MethodPost, Path: "/api/home/items", Tags: tags,
		Summary: "Add a task or a calendar event", DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *createItemInput) (*itemOutput, error) {
		item, err := home.Add(ctx, domain.HomeItem{Type: in.Body.Type, Title: in.Body.Title, DueAt: in.Body.DueAt})
		if err != nil {
			return nil, err
		}
		return &itemOutput{Body: item}, nil
	})

	register(api, huma.Operation{
		OperationID: "update-home-item", Method: http.MethodPatch, Path: "/api/home/items/{id}", Tags: tags,
		Summary: "Check or uncheck a task", DefaultStatus: http.StatusNoContent, Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *updateItemInput) (*struct{}, error) {
		return nil, home.SetCompleted(ctx, in.ID, in.Body.IsCompleted)
	})

	register(api, huma.Operation{
		OperationID: "delete-home-item", Method: http.MethodDelete, Path: "/api/home/items/{id}", Tags: tags,
		Summary: "Delete a task or a calendar event", Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *idInput) (*struct{}, error) {
		return nil, home.Delete(ctx, in.ID)
	})

	register(api, huma.Operation{
		OperationID: "get-weather", Method: http.MethodGet, Path: "/api/home/weather", Tags: tags,
		Summary: "Current local weather", Errors: []int{http.StatusServiceUnavailable},
	}, func(ctx context.Context, _ *struct{}) (*weatherOutput, error) {
		current, err := ambient.Weather(ctx)
		if err != nil {
			return nil, err
		}
		return &weatherOutput{Body: current}, nil
	})

	register(api, huma.Operation{
		OperationID: "get-background", Method: http.MethodGet, Path: "/api/home/background", Tags: tags,
		Summary: "Background photo of the day", Errors: []int{http.StatusServiceUnavailable},
		Responses: pictureResponse("image/webp"),
	}, func(ctx context.Context, _ *struct{}) (*imageOutput, error) {
		img, err := ambient.Background(ctx)
		if err != nil {
			return nil, err
		}
		cache := "private, max-age=3600"
		if img.Stale {
			cache = "no-store" // the current photo may arrive at any time
		}
		return &imageOutput{ContentType: img.ContentType, CacheControl: cache, Body: img.Data}, nil
	})

	register(api, huma.Operation{
		OperationID: "get-background-version", Method: http.MethodGet, Path: "/api/home/background/version", Tags: tags,
		Summary: "Which background photo is shown now. It changes with the photo", Errors: []int{http.StatusServiceUnavailable},
	}, func(ctx context.Context, _ *struct{}) (*versionOutput, error) {
		out := &versionOutput{}
		var err error
		out.Body.Version, err = ambient.BackgroundVersion(ctx)
		return out, err
	})

	register(api, huma.Operation{
		OperationID: "next-background", Method: http.MethodPost, Path: "/api/home/background/next", Tags: tags,
		Summary: "Show another picture in the background, on all screens. It stays until midnight", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusServiceUnavailable},
	}, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		return nil, ambient.NextBackground(ctx)
	})
}
