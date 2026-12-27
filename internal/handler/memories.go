package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
)

type memoriesOutput struct {
	Body []domain.Memory `nullable:"false"`
}

type memoryOutput struct {
	Body domain.Memory
}

type todaysMemoryOutput struct {
	Body struct {
		Memory *domain.DailyMemory `json:"memory,omitempty" doc:"Missing when there are no memories yet"`
	}
}

type addMemoryInput struct {
	Body struct {
		Text      string `json:"text" minLength:"1" maxLength:"20000"`
		EventDate string `json:"event_date,omitempty" format:"date"`
		Person    string `json:"person,omitempty" enum:"person1,person2" doc:"Who wrote it, when that is known"`
	}
}

type addPhotoMemoryInput struct {
	Body struct {
		Photo     []byte `json:"photo" minLength:"1" doc:"JPEG, PNG or WebP picture, base64 encoded"`
		Text      string `json:"text,omitempty" maxLength:"20000"`
		EventDate string `json:"event_date,omitempty" format:"date"`
	}
}

func registerMemories(api huma.API, svc *service.Memories) {
	tags := []string{"Memories"}

	register(api, huma.Operation{
		OperationID: "get-memory-of-the-day", Method: http.MethodGet, Path: "/api/memories/today", Tags: tags,
		Summary: "A short story from one of the memories, the same all day",
	}, func(ctx context.Context, _ *struct{}) (*todaysMemoryOutput, error) {
		out := &todaysMemoryOutput{}
		today, err := svc.Today(ctx)
		if errors.Is(err, domain.ErrNotFound) {
			return out, nil
		}
		out.Body.Memory = &today
		return out, err
	})

	register(api, huma.Operation{
		OperationID: "list-memories", Method: http.MethodGet, Path: "/api/memories", Tags: tags,
		Summary: "All memories, the latest events first",
	}, func(ctx context.Context, _ *struct{}) (*memoriesOutput, error) {
		list, err := svc.List(ctx)
		return &memoriesOutput{Body: list}, err
	})

	register(api, huma.Operation{
		OperationID: "add-memory", Method: http.MethodPost, Path: "/api/memories", Tags: tags,
		Summary: "Add a memory", DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *addMemoryInput) (*memoryOutput, error) {
		m, err := svc.Add(ctx, domain.Memory{Text: in.Body.Text, EventDate: in.Body.EventDate, Person: in.Body.Person})
		return &memoryOutput{Body: m}, err
	})

	register(api, huma.Operation{
		OperationID: "add-photo-memory", Method: http.MethodPost, Path: "/api/memories/photo", Tags: tags,
		Summary: "Add a memory with a photo; without a text, Gemini describes it. When a memory has the same photo, the text is added to that one", DefaultStatus: http.StatusCreated,
		Errors: []int{http.StatusServiceUnavailable}, MaxBodyBytes: maxPhoto,
	}, func(ctx context.Context, in *addPhotoMemoryInput) (*memoryOutput, error) {
		m, err := svc.AddPhoto(ctx, domain.Memory{Text: in.Body.Text, EventDate: in.Body.EventDate}, in.Body.Photo)
		return &memoryOutput{Body: m}, err
	})

	register(api, huma.Operation{
		OperationID: "delete-memory", Method: http.MethodDelete, Path: "/api/memories/{id}", Tags: tags,
		Summary: "Delete a memory", Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *idInput) (*struct{}, error) {
		return nil, svc.Delete(ctx, in.ID)
	})
}
