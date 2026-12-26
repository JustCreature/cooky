package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
)

type recipesOutput struct {
	Body []domain.RecipeSummary `nullable:"false"`
}

type recipeOutput struct {
	Body domain.Recipe
}

type createRecipeInput struct {
	Body domain.RecipeDraft
}

type updateRecipeInput struct {
	ID   int64 `path:"id"`
	Body struct {
		IsFavorite *bool `json:"is_favorite,omitempty"`
		IsPlanned  *bool `json:"is_planned,omitempty" doc:"True puts the ingredients that are not at home on the shopping list, false takes them off again"`
	}
}

type activeOutput struct {
	Body struct {
		Session *domain.Session `json:"session,omitempty" doc:"Missing when nothing is being cooked"`
		Now     time.Time       `json:"now" doc:"Server time, for screens whose clock is off"`
	}
}

type startInput struct {
	Body struct {
		RecipeID int64 `json:"recipe_id"`
	}
}

type finishInput struct {
	Body struct {
		Outcome string          `json:"outcome" enum:"completed,abandoned"`
		Meal    *domain.MealLog `json:"meal,omitempty" doc:"Also log the dish in the food diary"`
	}
}

type useInput struct {
	Body struct {
		ProductID int64   `json:"product_id"`
		Amount    float64 `json:"amount" exclusiveMinimum:"0" maximum:"10000"`
		Unit      string  `json:"unit,omitempty" enum:"g,ml,pcs" default:"g"`
	}
}

type correctUsedInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Grams float64 `json:"grams" exclusiveMinimum:"0" maximum:"10000"`
	}
}

type timerInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Action   string `json:"action" enum:"start,pause,done,reset,adjust"`
		DeltaSec int    `json:"delta_sec,omitempty" minimum:"-3600" maximum:"3600" doc:"Only for adjust"`
	}
}

func registerRecipes(api huma.API, svc *service.Recipes) {
	tags := []string{"Recipes"}

	register(api, huma.Operation{
		OperationID: "list-recipes", Method: http.MethodGet, Path: "/api/recipes", Tags: tags,
		Summary: "All recipes, newest first",
	}, func(ctx context.Context, _ *struct{}) (*recipesOutput, error) {
		list, err := svc.List(ctx)
		return &recipesOutput{Body: list}, err
	})

	register(api, huma.Operation{
		OperationID: "get-recipe", Method: http.MethodGet, Path: "/api/recipes/{id}", Tags: tags,
		Summary: "One recipe with steps and ingredients", Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *idInput) (*recipeOutput, error) {
		recipe, err := svc.Get(ctx, in.ID)
		return &recipeOutput{Body: recipe}, err
	})

	register(api, huma.Operation{
		OperationID: "create-recipe", Method: http.MethodPost, Path: "/api/recipes", Tags: tags,
		Summary: "Add a recipe", DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *createRecipeInput) (*recipeOutput, error) {
		recipe, err := svc.Create(ctx, in.Body)
		return &recipeOutput{Body: recipe}, err
	})

	register(api, huma.Operation{
		OperationID: "update-recipe", Method: http.MethodPatch, Path: "/api/recipes/{id}", Tags: tags,
		Summary: "Mark a favorite, or plan to cook a recipe, which also puts its missing ingredients on the shopping list", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *updateRecipeInput) (*struct{}, error) {
		if in.Body.IsFavorite != nil {
			if err := svc.SetFavorite(ctx, in.ID, *in.Body.IsFavorite); err != nil {
				return nil, err
			}
		}
		if in.Body.IsPlanned != nil {
			return nil, svc.SetPlanned(ctx, in.ID, *in.Body.IsPlanned)
		}
		return nil, nil
	})

	register(api, huma.Operation{
		OperationID: "delete-recipe", Method: http.MethodDelete, Path: "/api/recipes/{id}", Tags: tags,
		Summary: "Delete a recipe with its cooking history and its open shopping items", Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *idInput) (*struct{}, error) {
		return nil, svc.Delete(ctx, in.ID)
	})
}

func registerCooking(api huma.API, svc *service.Cooking) {
	tags := []string{"Cooking"}

	register(api, huma.Operation{
		OperationID: "get-active-cooking", Method: http.MethodGet, Path: "/api/cooking/active", Tags: tags,
		Summary: "The cooking session in progress, with its timers",
	}, func(ctx context.Context, _ *struct{}) (*activeOutput, error) {
		session, now, err := svc.Active(ctx)
		out := &activeOutput{}
		out.Body.Session, out.Body.Now = session, now
		return out, err
	})

	register(api, huma.Operation{
		OperationID: "start-cooking", Method: http.MethodPost, Path: "/api/cooking/start", Tags: tags,
		Summary: "Start cooking a recipe", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *startInput) (*struct{}, error) {
		return nil, svc.Start(ctx, in.Body.RecipeID)
	})

	register(api, huma.Operation{
		OperationID: "finish-cooking", Method: http.MethodPost, Path: "/api/cooking/finish", Tags: tags,
		Summary: "Finish or abandon the session in progress", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *finishInput) (*struct{}, error) {
		return nil, svc.Finish(ctx, in.Body.Outcome == domain.SessionCompleted, in.Body.Meal)
	})

	register(api, huma.Operation{
		OperationID: "use-product", Method: http.MethodPost, Path: "/api/cooking/used", Tags: tags,
		Summary: "Record a product that goes into the dish", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *useInput) (*struct{}, error) {
		return nil, svc.Use(ctx, in.Body.ProductID, in.Body.Amount, in.Body.Unit)
	})

	register(api, huma.Operation{
		OperationID: "correct-used-product", Method: http.MethodPatch, Path: "/api/cooking/used/{id}", Tags: tags,
		Summary: "Correct how much of a product was used", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *correctUsedInput) (*struct{}, error) {
		return nil, svc.CorrectUsed(ctx, in.ID, in.Body.Grams)
	})

	register(api, huma.Operation{
		OperationID: "remove-used-product", Method: http.MethodDelete, Path: "/api/cooking/used/{id}", Tags: tags,
		Summary: "Remove a product that was not used", Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *idInput) (*struct{}, error) {
		return nil, svc.RemoveUsed(ctx, in.ID)
	})

	register(api, huma.Operation{
		OperationID: "control-timer", Method: http.MethodPost, Path: "/api/cooking/timers/{id}", Tags: tags,
		Summary: "Start, pause, finish, reset or adjust a step timer", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *timerInput) (*struct{}, error) {
		_, err := svc.ControlTimer(ctx, in.ID, in.Body.Action, in.Body.DeltaSec)
		return nil, err
	})
}
