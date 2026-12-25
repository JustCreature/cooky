package handler

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
)

type storesOutput struct {
	Body []domain.Store `nullable:"false"`
}

type storeOutput struct {
	Body domain.Store
}

type aisleOutput struct {
	Body domain.Aisle
}

type routeOutput struct {
	Body domain.Route
}

type addStoreInput struct {
	Body struct {
		Name string `json:"name" minLength:"1" maxLength:"60" example:"REWE"`
	}
}

type addAisleInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Name  string `json:"name,omitempty" maxLength:"60"`
		Photo []byte `json:"photo,omitempty" doc:"JPEG, PNG or WebP picture, base64 encoded"`
	}
}

type aisleInput struct {
	ID    int64 `path:"id"`
	Aisle int64 `path:"aisle"`
}

func registerStores(api huma.API, svc *service.Stores) {
	tags := []string{"Stores"}
	missing := []int{http.StatusNotFound}

	register(api, huma.Operation{
		OperationID: "list-stores", Method: http.MethodGet, Path: "/api/stores", Tags: tags,
		Summary: "Supermarkets with their aisles in walking order",
	}, func(ctx context.Context, _ *struct{}) (*storesOutput, error) {
		list, err := svc.List(ctx)
		return &storesOutput{Body: list}, err
	})

	register(api, huma.Operation{
		OperationID: "add-store", Method: http.MethodPost, Path: "/api/stores", Tags: tags,
		Summary: "Add a supermarket", DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *addStoreInput) (*storeOutput, error) {
		store, err := svc.Add(ctx, in.Body.Name)
		return &storeOutput{Body: store}, err
	})

	register(api, huma.Operation{
		OperationID: "delete-store", Method: http.MethodDelete, Path: "/api/stores/{id}", Tags: tags,
		Summary: "Delete a supermarket and its aisles", Errors: missing,
	}, func(ctx context.Context, in *idInput) (*struct{}, error) {
		return nil, svc.Delete(ctx, in.ID)
	})

	register(api, huma.Operation{
		OperationID: "add-aisle", Method: http.MethodPost, Path: "/api/stores/{id}/aisles", Tags: tags,
		Summary: "Add the next aisle on the way, by name or as a photo that Gemini reads", DefaultStatus: http.StatusCreated,
		Errors: []int{http.StatusNotFound, http.StatusServiceUnavailable}, MaxBodyBytes: maxPhoto,
	}, func(ctx context.Context, in *addAisleInput) (*aisleOutput, error) {
		aisle, err := svc.AddAisle(ctx, in.ID, in.Body.Name, in.Body.Photo)
		return &aisleOutput{Body: aisle}, err
	})

	register(api, huma.Operation{
		OperationID: "move-aisle-up", Method: http.MethodPost, Path: "/api/stores/{id}/aisles/{aisle}/up", Tags: tags,
		Summary: "Visit an aisle one stop earlier", DefaultStatus: http.StatusNoContent, Errors: missing,
	}, func(ctx context.Context, in *aisleInput) (*struct{}, error) {
		return nil, svc.MoveUp(ctx, in.ID, in.Aisle)
	})

	register(api, huma.Operation{
		OperationID: "delete-aisle", Method: http.MethodDelete, Path: "/api/stores/{id}/aisles/{aisle}", Tags: tags,
		Summary: "Delete an aisle", Errors: missing,
	}, func(ctx context.Context, in *aisleInput) (*struct{}, error) {
		return nil, svc.DeleteAisle(ctx, in.ID, in.Aisle)
	})

	register(api, huma.Operation{
		OperationID: "get-route", Method: http.MethodGet, Path: "/api/stores/{id}/route", Tags: tags,
		Summary: "The open shopping items in walking order", Errors: missing,
		Description: "Gemini places every new item once; the answer is remembered until the aisles change.",
	}, func(ctx context.Context, in *idInput) (*routeOutput, error) {
		route, err := svc.Route(ctx, in.ID)
		return &routeOutput{Body: route}, err
	})
}
