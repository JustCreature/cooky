package handler

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
)

type settings struct {
	Body domain.Settings
}

func registerSettings(api huma.API, svc *service.Settings) {
	tags := []string{"Settings"}

	register(api, huma.Operation{
		OperationID: "get-settings", Method: http.MethodGet, Path: "/api/settings", Tags: tags,
		Summary: "The language of the kitchen, and the name of the assistant",
	}, func(ctx context.Context, _ *struct{}) (*settings, error) {
		current, err := svc.Get(ctx)
		return &settings{Body: current}, err
	})

	register(api, huma.Operation{
		OperationID: "update-settings", Method: http.MethodPut, Path: "/api/settings", Tags: tags,
		Summary: "Change the language of the assistant and of new recipes and goods, or what people call the assistant", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *settings) (*struct{}, error) {
		return nil, svc.Set(ctx, in.Body)
	})
}
