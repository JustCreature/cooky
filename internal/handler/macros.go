package handler

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
)

type profilesOutput struct {
	Body []domain.Profile `nullable:"false"`
}

type nameInput struct {
	Person string `path:"person" enum:"person1,person2"`
	Body   struct {
		Name string `json:"name" maxLength:"40" doc:"An empty one forgets the name"`
	}
}

type goalsInput struct {
	Person string `path:"person" enum:"person1,person2"`
	Body   domain.Goals
}

type dayInput struct {
	Date string `query:"date" format:"date" required:"true"`
}

type dayOutput struct {
	Body []domain.MacroEntry `nullable:"false"`
}

type periodInput struct {
	From string `query:"from" format:"date" required:"true"`
	To   string `query:"to" format:"date" required:"true"`
}

type totalsOutput struct {
	Body []domain.DayTotal `nullable:"false"`
}

type logInput struct {
	Body domain.NewEntry
}

type loggedOutput struct {
	Body domain.LoggedEntry
}

type receiptOutput struct {
	Body domain.Receipt
}

type dishInput struct {
	ID   int64 `path:"id"`
	Body domain.DishChange
}

type correctInput struct {
	ID   int64 `path:"id"`
	Body domain.EntryChange
}

func registerMacros(api huma.API, svc *service.Macros) {
	tags := []string{"Macros"}

	register(api, huma.Operation{
		OperationID: "list-profiles", Method: http.MethodGet, Path: "/api/household", Tags: tags,
		Summary: "Both people with their names and daily goals",
	}, func(ctx context.Context, _ *struct{}) (*profilesOutput, error) {
		list, err := svc.Profiles(ctx)
		return &profilesOutput{Body: list}, err
	})

	register(api, huma.Operation{
		OperationID: "set-name", Method: http.MethodPut, Path: "/api/household/{person}/name", Tags: tags,
		Summary: "Set what the app calls a person", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *nameInput) (*struct{}, error) {
		return nil, svc.SetName(ctx, in.Person, in.Body.Name)
	})

	register(api, huma.Operation{
		OperationID: "set-goals", Method: http.MethodPut, Path: "/api/household/{person}/goals", Tags: tags,
		Summary: "Set the daily goal of a person: either calories, or grams of protein, fat and carbs", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *goalsInput) (*struct{}, error) {
		return nil, svc.SetGoals(ctx, in.Person, in.Body)
	})

	register(api, huma.Operation{
		OperationID: "get-diary", Method: http.MethodGet, Path: "/api/macros/diary", Tags: tags,
		Summary: "Everything the household ate on a day",
	}, func(ctx context.Context, in *dayInput) (*dayOutput, error) {
		entries, err := svc.Day(ctx, in.Date)
		return &dayOutput{Body: entries}, err
	})

	register(api, huma.Operation{
		OperationID: "log-food", Method: http.MethodPost, Path: "/api/macros/diary", Tags: tags,
		Summary: "Log what somebody ate: a product_id of the fridge, which also takes it out of there, a part of a recipe, which takes its ingredients out unless it was cooked in the app on that day or there is enough left of it from the three days before, or anything else with a name and macros, or with a name, amount and per_100g. A package that the fridge does not know, with a barcode or values from a nutrition table, is there afterwards with what is left of it, or as out when nobody knows what a package holds. Returns the entry with its calories, and a receipt: what is missing in them, what has left the fridge, and entries that could be duplicates", DefaultStatus: http.StatusCreated,
		Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *logInput) (*loggedOutput, error) {
		entry, err := svc.Log(ctx, in.Body)
		return &loggedOutput{Body: entry}, err
	})

	register(api, huma.Operation{
		OperationID: "correct-diary-entry", Method: http.MethodPatch, Path: "/api/macros/diary/{id}", Tags: tags,
		Summary: "Correct a diary entry: its portion, what this person ate of the parts of a dish, calories and nutrients, name, meal, person or day. Returns a receipt with the entry as it is now",
		Errors:  []int{http.StatusNotFound},
	}, func(ctx context.Context, in *correctInput) (*receiptOutput, error) {
		receipt, err := svc.Correct(ctx, in.ID, in.Body)
		return &receiptOutput{Body: receipt}, err
	})

	register(api, huma.Operation{
		OperationID: "correct-dish", Method: http.MethodPatch, Path: "/api/macros/dishes/{id}", Tags: tags,
		Summary: "Correct what went into a dish, for everybody who ate from it, and in the fridge, or say how many grams it was of something whose weight nobody knows. The recipe stays as it is. Returns a receipt with the entries of everybody as they are now",
		Errors:  []int{http.StatusNotFound},
	}, func(ctx context.Context, in *dishInput) (*receiptOutput, error) {
		receipt, err := svc.CorrectDish(ctx, in.ID, in.Body)
		return &receiptOutput{Body: receipt}, err
	})

	register(api, huma.Operation{
		OperationID: "delete-diary-entry", Method: http.MethodDelete, Path: "/api/macros/diary/{id}", Tags: tags,
		Summary: "Remove a diary entry, and put back what it took out of the fridge, also the ingredients of a recipe that nobody has cooked in the app, when this was the last entry of the dish. Returns a receipt", Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *idInput) (*receiptOutput, error) {
		receipt, err := svc.Remove(ctx, in.ID)
		return &receiptOutput{Body: receipt}, err
	})

	register(api, huma.Operation{
		OperationID: "get-totals", Method: http.MethodGet, Path: "/api/macros/totals", Tags: tags,
		Summary:     "Sums per day and person",
		Description: "For the calendar and the trend. Both dates are included; days without entries are missing.",
	}, func(ctx context.Context, in *periodInput) (*totalsOutput, error) {
		totals, err := svc.Totals(ctx, in.From, in.To)
		return &totalsOutput{Body: totals}, err
	})
}
