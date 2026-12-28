package handler

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
)

type improvisationsOutput struct {
	Body []domain.ImprovisationSummary `nullable:"false"`
}

type improvisationOutput struct {
	Body domain.Improvisation
}

type improviseInput struct {
	Body struct {
		Title string `json:"title,omitempty" maxLength:"200" doc:"Only a name that they have said. Without it, the name comes from what they cook"`
	}
}

type eatInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Meal *domain.MealLog `json:"meal,omitempty" doc:"Only when they have said who has eaten how much of it, also when they correct that later. Never assume halves. Without it, the diary keeps what it says about this dish"`
	}
}

type noteInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Text string `json:"text" minLength:"1" maxLength:"1000" doc:"What they do, add or correct, in their words"`
	}
}

type noteIDInput struct {
	ID   int64 `path:"id"`
	Note int64 `path:"note"`
}

type writeInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Title string `json:"title,omitempty" maxLength:"200" doc:"The name that they want. Without it, the improvisation keeps its name, or gets a better one when nobody has given it one"`
	}
}

type splitInput struct {
	ID   int64 `path:"id"`
	Body domain.Split
}

type mergeInput struct {
	ID   int64 `path:"id"`
	Body struct {
		OtherID int64 `json:"other_id" doc:"All of this one goes into the first one, and then it is gone"`
	}
}

func registerImprovising(api huma.API, svc *service.Improviser) {
	tags := []string{"Improvisations"}
	missing, conflict := []int{http.StatusNotFound}, []int{http.StatusNotFound, http.StatusConflict}

	register(api, huma.Operation{
		OperationID: "list-improvisations", Method: http.MethodGet, Path: "/api/improvisations", Tags: tags,
		Summary: "Dishes that they cook without a recipe: the one on the stove first, and then the paused ones, the newest first",
	}, func(ctx context.Context, _ *struct{}) (*improvisationsOutput, error) {
		list, err := svc.List(ctx)
		return &improvisationsOutput{Body: list}, err
	})

	register(api, huma.Operation{
		OperationID: "improvise", Method: http.MethodPost, Path: "/api/improvisations", Tags: tags,
		Summary: "Start to cook without a recipe. What people say or type meanwhile are its notes. Another improvisation that is on the stove is paused", DefaultStatus: http.StatusCreated,
		Errors: []int{http.StatusConflict},
	}, func(ctx context.Context, in *improviseInput) (*improvisationOutput, error) {
		i, err := svc.Start(ctx, in.Body.Title)
		return &improvisationOutput{Body: i}, err
	})

	register(api, huma.Operation{
		OperationID: "get-improvisation", Method: http.MethodGet, Path: "/api/improvisations/{id}", Tags: tags,
		Summary: "One improvisation with its ingredients, its notes, and who has eaten how much of it", Errors: missing,
	}, func(ctx context.Context, in *idInput) (*improvisationOutput, error) {
		i, err := svc.Get(ctx, in.ID)
		return &improvisationOutput{Body: i}, err
	})

	register(api, huma.Operation{
		OperationID: "delete-improvisation", Method: http.MethodDelete, Path: "/api/improvisations/{id}", Tags: tags,
		Summary: "Delete an improvisation with its notes. Its recipe and the diary stay. The assistant has no access to this", Errors: missing,
	}, func(ctx context.Context, in *idInput) (*struct{}, error) {
		return nil, svc.Delete(ctx, in.ID)
	})

	register(api, huma.Operation{
		OperationID: "continue-improvisation", Method: http.MethodPost, Path: "/api/improvisations/{id}/continue", Tags: tags,
		Summary: "Go on cooking a paused improvisation. Another one that is on the stove is paused", DefaultStatus: http.StatusNoContent, Errors: conflict,
	}, func(ctx context.Context, in *idInput) (*struct{}, error) {
		return nil, svc.Continue(ctx, in.ID)
	})

	register(api, huma.Operation{
		OperationID: "finish-improvisation", Method: http.MethodPost, Path: "/api/improvisations/{id}/finish", Tags: tags,
		Summary: "Finish or pause an improvisation, which is the same: nothing gets lost, and they can go on with it at any time. Takes what is in it out of the fridge, but nothing twice. " +
			"Only with a meal, it is in the diary. Also for a paused one, when they have eaten it later or in other shares",
		Errors: missing,
	}, func(ctx context.Context, in *eatInput) (*improvisationOutput, error) {
		i, err := svc.Finish(ctx, in.ID, in.Body.Meal)
		return &improvisationOutput{Body: i}, err
	})

	register(api, huma.Operation{
		OperationID: "note-improvisation", Method: http.MethodPost, Path: "/api/improvisations/{id}/notes", Tags: tags,
		Summary:       "Write down what somebody does, adds or corrects, also about a paused improvisation. The app finds the ingredients in it by itself, a moment later. When they have eaten from it, the diary and the fridge follow",
		DefaultStatus: http.StatusNoContent, Errors: missing,
	}, func(ctx context.Context, in *noteInput) (*struct{}, error) {
		return nil, svc.Note(ctx, in.ID, in.Body.Text)
	})

	register(api, huma.Operation{
		OperationID: "remove-improvisation-note", Method: http.MethodDelete, Path: "/api/improvisations/{id}/notes/{note}", Tags: tags,
		Summary: "Forget a note. Its ingredients stay in the dish", Errors: missing,
	}, func(ctx context.Context, in *noteIDInput) (*struct{}, error) {
		return nil, svc.RemoveNote(ctx, in.ID, in.Note)
	})

	register(api, huma.Operation{
		OperationID: "read-improvisation-note", Method: http.MethodPost, Path: "/api/improvisations/{id}/notes/{note}/read", Tags: tags,
		Summary: "Look for the ingredients of a note again, after that has failed", DefaultStatus: http.StatusNoContent, Errors: missing,
	}, func(ctx context.Context, in *noteIDInput) (*struct{}, error) {
		return nil, svc.ReadAgain(ctx, in.ID, in.Note)
	})

	register(api, huma.Operation{
		OperationID: "write-improvisation", Method: http.MethodPost, Path: "/api/improvisations/{id}/write", Tags: tags,
		Summary: "Write a recipe from the notes of an improvisation, or write it again after corrections. That takes up to two minutes. The improvisation stays", DefaultStatus: http.StatusAccepted,
		Errors: conflict,
	}, func(ctx context.Context, in *writeInput) (*struct{}, error) {
		return nil, svc.Write(ctx, in.ID, in.Body.Title)
	})

	register(api, huma.Operation{
		OperationID: "split-improvisation", Method: http.MethodPost, Path: "/api/improvisations/{id}/split", Tags: tags,
		Summary: "Make a dish of its own of some ingredients and notes, such as the salad that they had with it. Returns the new improvisation, which is paused. A meal in the diary is split, too", DefaultStatus: http.StatusCreated,
		Errors: missing,
	}, func(ctx context.Context, in *splitInput) (*improvisationOutput, error) {
		i, err := svc.Split(ctx, in.ID, in.Body)
		return &improvisationOutput{Body: i}, err
	})

	register(api, huma.Operation{
		OperationID: "merge-improvisations", Method: http.MethodPost, Path: "/api/improvisations/{id}/merge", Tags: tags,
		Summary: "Put another improvisation into this one, because both are the same dish. The diary has only one dish then, and everybody has eaten as much as before", Errors: missing,
	}, func(ctx context.Context, in *mergeInput) (*improvisationOutput, error) {
		i, err := svc.Merge(ctx, in.ID, in.Body.OtherID)
		return &improvisationOutput{Body: i}, err
	})
}
