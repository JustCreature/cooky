package handler

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/service"
)

type healthOutput struct {
	Body struct {
		Status string `json:"status" enum:"ok"`
	}
}

type backupOutput struct {
	Body struct {
		Path string `json:"path" doc:"Location of the new snapshot on the server"`
	}
}

func registerSystem(api huma.API, svc *service.System) {
	register(api, huma.Operation{
		OperationID: "get-health", Method: http.MethodGet, Path: "/api/health", Tags: []string{"System"},
		Summary: "Check that the server and database work",
	}, func(ctx context.Context, _ *struct{}) (*healthOutput, error) {
		if err := svc.Health(ctx); err != nil {
			return nil, err
		}
		out := &healthOutput{}
		out.Body.Status = "ok"
		return out, nil
	})

	register(api, huma.Operation{
		OperationID: "create-backup", Method: http.MethodPost, Path: "/api/admin/backup", Tags: []string{"System"},
		Summary: "Snapshot the database", DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, _ *struct{}) (*backupOutput, error) {
		path, err := svc.Backup(ctx)
		if err != nil {
			return nil, err
		}
		out := &backupOutput{}
		out.Body.Path = path
		return out, nil
	})
}
