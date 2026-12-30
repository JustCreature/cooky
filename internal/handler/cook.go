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
		domain.RecipeChange
		IsFavorite *bool `json:"is_favorite,omitempty"`
		IsPlanned  *bool `json:"is_planned,omitempty" doc:"True puts the ingredients that are not at home on the shopping list, false takes them off again"`
	}
}

type lockInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Locked bool `json:"locked"`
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
		SaveAs  string          `json:"save_as,omitempty" maxLength:"200" doc:"Keeps the dish as a new recipe with this title and the amounts that were used, for a locked recipe that was cooked in another way"`
	}
}

type useInput struct {
	Body struct {
		ProductID int64   `json:"product_id"`
		Amount    float64 `json:"amount" exclusiveMinimum:"0" maximum:"10000"`
		Unit      string  `json:"unit,omitempty" enum:"g,ml,pcs,pack" default:"g"`
		OnlyNow   bool    `json:"only_this_time,omitempty" doc:"The recipe stays as it is"`
	}
}

type correctUsedInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Grams   float64 `json:"grams" exclusiveMinimum:"0" maximum:"10000"`
		OnlyNow bool    `json:"only_this_time,omitempty" doc:"The recipe stays as it is"`
	}
}

type removeUsedInput struct {
	ID      int64 `path:"id"`
	OnlyNow bool  `query:"only_this_time" doc:"The recipe stays as it is"`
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
		Summary: "Change a recipe: its title, servings, ingredients and steps, only with what changes. When it is being cooked, the dish and its timers follow. The same for the name and the ingredients of an improvisation, with its id. " +
			"Also marks a favorite, or plans to cook it, which puts its missing ingredients on the shopping list",
		Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *updateRecipeInput) (*recipeOutput, error) {
		recipe, err := svc.Update(ctx, in.ID, in.Body.RecipeChange, in.Body.IsFavorite, in.Body.IsPlanned)
		return &recipeOutput{Body: recipe}, err
	})

	travel := func(id, path, summary string, step func(context.Context, int64) error) {
		register(api, huma.Operation{
			OperationID: id, Method: http.MethodPost, Path: path, Tags: tags, Summary: summary, Errors: []int{http.StatusNotFound, http.StatusConflict},
		}, func(ctx context.Context, in *idInput) (*recipeOutput, error) {
			if err := step(ctx, in.ID); err != nil {
				return nil, err
			}
			recipe, err := svc.Get(ctx, in.ID)
			return &recipeOutput{Body: recipe}, err
		})
	}
	travel("undo-recipe-change", "/api/recipes/{id}/undo", "Take the last change of a recipe, or of the ingredients of an improvisation, back", svc.Undo)
	travel("redo-recipe-change", "/api/recipes/{id}/redo", "Bring back what undo took away last from a recipe, or from the ingredients of an improvisation. Not possible after another change", svc.Redo)

	register(api, huma.Operation{
		OperationID: "lock-recipe", Method: http.MethodPut, Path: "/api/recipes/{id}/lock", Tags: tags,
		Summary: "Lock a recipe, so that nobody can change or delete it, or open the lock. The assistant has no access to this", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *lockInput) (*struct{}, error) {
		return nil, svc.SetLocked(ctx, in.ID, in.Body.Locked)
	})

	register(api, huma.Operation{
		OperationID: "delete-recipe", Method: http.MethodDelete, Path: "/api/recipes/{id}", Tags: tags,
		Summary: "Delete a recipe with its cooking history and its open shopping items. Never delete one to change it", Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *idInput) (*struct{}, error) {
		return nil, svc.Delete(ctx, in.ID)
	})
}

func registerCooking(api huma.API, svc *service.Cooking) {
	tags := []string{"Cooking"}

	register(api, huma.Operation{
		OperationID: "get-active-cooking", Method: http.MethodGet, Path: "/api/cooking/active", Tags: tags,
		Summary: "The recipe that is being cooked, with its timers",
	}, func(ctx context.Context, _ *struct{}) (*activeOutput, error) {
		session, now, err := svc.Active(ctx)
		out := &activeOutput{}
		out.Body.Session, out.Body.Now = session, now
		return out, err
	})

	register(api, huma.Operation{
		OperationID: "start-cooking", Method: http.MethodPost, Path: "/api/cooking/start", Tags: tags,
		Summary: "Start cooking a recipe. An improvisation that is on the stove is paused", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *startInput) (*struct{}, error) {
		return nil, svc.Start(ctx, in.Body.RecipeID)
	})

	register(api, huma.Operation{
		OperationID: "finish-cooking", Method: http.MethodPost, Path: "/api/cooking/finish", Tags: tags,
		Summary: "Finish cooking the recipe, which takes the used products out of the fridge, or abandon it. Not for improvisations", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *finishInput) (*struct{}, error) {
		return nil, svc.Finish(ctx, in.Body.Outcome == domain.SessionCompleted, in.Body.Meal, in.Body.SaveAs)
	})

	register(api, huma.Operation{
		OperationID: "use-product", Method: http.MethodPost, Path: "/api/cooking/used", Tags: tags,
		Summary: "Record a product that goes into the dish. The recipe changes as well, unless it is locked", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *useInput) (*struct{}, error) {
		return nil, svc.Use(ctx, in.Body.ProductID, in.Body.Amount, in.Body.Unit, in.Body.OnlyNow)
	})

	register(api, huma.Operation{
		OperationID: "correct-used-product", Method: http.MethodPatch, Path: "/api/cooking/used/{id}", Tags: tags,
		Summary: "Correct how much of a product goes into the dish. The recipe changes as well, unless it is locked", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *correctUsedInput) (*struct{}, error) {
		return nil, svc.CorrectUsed(ctx, in.ID, in.Body.Grams, in.Body.OnlyNow)
	})

	register(api, huma.Operation{
		OperationID: "remove-used-product", Method: http.MethodDelete, Path: "/api/cooking/used/{id}", Tags: tags,
		Summary: "Remove a product that does not go into the dish. The recipe changes as well, unless it is locked", Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *removeUsedInput) (*struct{}, error) {
		return nil, svc.RemoveUsed(ctx, in.ID, in.OnlyNow)
	})

	register(api, huma.Operation{
		OperationID: "control-timer", Method: http.MethodPost, Path: "/api/cooking/timers/{id}", Tags: tags,
		Summary: "Start, pause, finish, reset or adjust the timer of a step of the recipe", DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *timerInput) (*struct{}, error) {
		_, err := svc.ControlTimer(ctx, in.ID, in.Body.Action, in.Body.DeltaSec)
		return nil, err
	})
}
