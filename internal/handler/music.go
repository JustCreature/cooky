package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
	"github.com/JustCreature/cooky/internal/spotify"
)

type musicOutput struct {
	Body domain.Music
}

type speakersOutput struct {
	Body []domain.Speaker `nullable:"false"`
}

type redirectOutput struct {
	Status   int
	Location string `header:"Location"`
}

type callbackInput struct {
	State string `query:"state"`
	Code  string `query:"code"`
	Error string `query:"error" doc:"Set instead of the code: access_denied when the person refused"`
}

type commandInput struct {
	Command string `path:"command" enum:"play,pause,next,previous"`
}

type volumeInput struct {
	Body struct {
		Percent int `json:"percent" minimum:"0" maximum:"100"`
	}
}

type speakerInput struct {
	Body struct {
		ID string `json:"id" minLength:"1" maxLength:"200"`
	}
}

type accountInput struct {
	Body struct {
		ID string `json:"id" minLength:"1" maxLength:"200"`
	}
}

type forgetAccountInput struct {
	ID string `path:"id" maxLength:"200"`
}

func registerMusic(api huma.API, svc *service.Music) {
	tags := []string{"Music"}
	refusals := []int{http.StatusConflict, http.StatusServiceUnavailable}

	register(api, huma.Operation{
		OperationID: "get-music", Method: http.MethodGet, Path: "/api/music", Tags: tags,
		Summary: "What plays on Spotify, and the accounts that have signed in",
	}, func(context.Context, *struct{}) (*musicOutput, error) {
		return &musicOutput{Body: svc.State()}, nil
	})

	register(api, huma.Operation{
		OperationID: "connect-music", Method: http.MethodGet, Path: "/api/music/login", Tags: tags,
		Summary: "Open the Spotify page where somebody signs in, also another person", DefaultStatus: http.StatusFound, Errors: []int{http.StatusServiceUnavailable},
	}, func(context.Context, *struct{}) (*redirectOutput, error) {
		address, err := svc.LoginURL()
		return &redirectOutput{Status: http.StatusFound, Location: address}, err
	})

	register(api, huma.Operation{
		OperationID: "finish-music-login", Method: http.MethodGet, Path: "/api/music/callback", Tags: tags,
		Summary: "Spotify returns here after the sign-in", DefaultStatus: http.StatusFound,
		Description: "The browser opens this address itself, so it always leads back to the app: to `/`, to `/?music=failed` when the sign-in failed, or to `/?music=unknown` when Spotify does not let this account use the app.",
	}, func(ctx context.Context, in *callbackInput) (*redirectOutput, error) {
		if err := svc.FinishLogin(ctx, in.State, in.Code, in.Error); err != nil {
			slog.WarnContext(ctx, "spotify sign-in failed", "err", err, "reason", in.Error)
			if errors.Is(err, spotify.ErrUnknownAccount) {
				return &redirectOutput{Status: http.StatusFound, Location: "/?music=unknown"}, nil
			}
			return &redirectOutput{Status: http.StatusFound, Location: "/?music=failed"}, nil
		}
		return &redirectOutput{Status: http.StatusFound, Location: "/"}, nil
	})

	register(api, huma.Operation{
		OperationID: "choose-music-account", Method: http.MethodPut, Path: "/api/music/account", Tags: tags,
		Summary: "Play with another Spotify account that has signed in here before. GET /api/music lists them", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(_ context.Context, in *accountInput) (*struct{}, error) {
		return nil, svc.UseAccount(in.Body.ID)
	})

	register(api, huma.Operation{
		OperationID: "forget-music-account", Method: http.MethodDelete, Path: "/api/music/accounts/{id}", Tags: tags,
		Summary: "Forget a Spotify account", Errors: []int{http.StatusNotFound},
	}, func(_ context.Context, in *forgetAccountInput) (*struct{}, error) {
		return nil, svc.ForgetAccount(in.ID)
	})

	register(api, huma.Operation{
		OperationID: "control-music", Method: http.MethodPost, Path: "/api/music/control/{command}", Tags: tags,
		Summary: "Play, pause or skip", DefaultStatus: http.StatusNoContent, Errors: refusals,
	}, func(ctx context.Context, in *commandInput) (*struct{}, error) {
		return nil, svc.Command(ctx, in.Command)
	})

	register(api, huma.Operation{
		OperationID: "set-music-volume", Method: http.MethodPut, Path: "/api/music/volume", Tags: tags,
		Summary: "Change the volume of the active speaker", DefaultStatus: http.StatusNoContent, Errors: refusals,
	}, func(ctx context.Context, in *volumeInput) (*struct{}, error) {
		return nil, svc.SetVolume(ctx, in.Body.Percent)
	})

	register(api, huma.Operation{
		OperationID: "list-speakers", Method: http.MethodGet, Path: "/api/music/speakers", Tags: tags,
		Summary: "Speakers that are online", Errors: refusals,
	}, func(ctx context.Context, _ *struct{}) (*speakersOutput, error) {
		speakers, err := svc.Speakers(ctx)
		return &speakersOutput{Body: speakers}, err
	})

	register(api, huma.Operation{
		OperationID: "choose-speaker", Method: http.MethodPut, Path: "/api/music/speaker", Tags: tags,
		Summary: "Continue the music on another speaker", DefaultStatus: http.StatusNoContent, Errors: refusals,
	}, func(ctx context.Context, in *speakerInput) (*struct{}, error) {
		return nil, svc.MoveTo(ctx, in.Body.ID)
	})
}
