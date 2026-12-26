package handler

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
)

type mediaListOutput struct {
	Body []domain.MediaDrop `nullable:"false"`
}

type mediaOutput struct {
	Body domain.MediaDrop
}

type addMediaInput struct {
	Body struct {
		URL string `json:"url" minLength:"10" maxLength:"2000" example:"https://youtu.be/dQw4w9WgXcQ"`
	}
}

func registerMedia(api huma.API, svc *service.Media, recipes *service.MediaRecipes) {
	tags := []string{"Media"}

	register(api, huma.Operation{
		OperationID: "list-media", Method: http.MethodGet, Path: "/api/media", Tags: tags,
		Summary: "Videos that were sent to the kitchen, newest first",
	}, func(ctx context.Context, _ *struct{}) (*mediaListOutput, error) {
		list, err := svc.List(ctx)
		return &mediaListOutput{Body: list}, err
	})

	register(api, huma.Operation{
		OperationID: "add-media", Method: http.MethodPost, Path: "/api/media", Tags: tags,
		Summary: "Add a YouTube video or an Instagram reel", DefaultStatus: http.StatusCreated,
		Description: "Reels are downloaded in the background; the media topic of /api/events tells when they are ready.",
	}, func(ctx context.Context, in *addMediaInput) (*mediaOutput, error) {
		drop, err := svc.AddLink(ctx, in.Body.URL, "", "Kitchen")
		return &mediaOutput{Body: drop}, err
	})

	register(api, huma.Operation{
		OperationID: "delete-media", Method: http.MethodDelete, Path: "/api/media/{id}", Tags: tags,
		Summary: "Delete a video", Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *idInput) (*struct{}, error) {
		return nil, svc.Delete(ctx, in.ID)
	})

	register(api, huma.Operation{
		OperationID: "retry-media-download", Method: http.MethodPost, Path: "/api/media/{id}/retry", Tags: tags,
		Summary: "Download a reel again after a failure", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *idInput) (*struct{}, error) {
		return nil, svc.Retry(ctx, in.ID)
	})

	register(api, huma.Operation{
		OperationID: "turn-media-into-recipe", Method: http.MethodPost, Path: "/api/media/{id}/recipe", Tags: tags,
		Summary: "Let Gemini watch a video and write its recipe, in the background", DefaultStatus: http.StatusAccepted,
		Description: "Returns at once. In the list of videos, recipe says whether it is still being written, and recipe_id where it is.",
		Errors:      []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *idInput) (*struct{}, error) {
		return nil, recipes.Start(ctx, in.ID)
	})

	register(api, huma.Operation{
		OperationID: "play-media", Method: http.MethodGet, Path: "/api/media/{id}/video", Tags: tags,
		Summary: "The stored video file; supports range requests", Errors: []int{http.StatusNotFound},
		Responses: pictureResponse("video/mp4"),
	}, func(ctx context.Context, in *idInput) (*huma.StreamResponse, error) {
		path, err := svc.VideoPath(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		return &huma.StreamResponse{Body: func(ctx huma.Context) {
			r, w := humago.Unwrap(ctx)
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Cache-Control", "private, max-age=86400")
			http.ServeFile(w, r, path) // Safari only plays videos from servers that support ranges
		}}, nil
	})
}
