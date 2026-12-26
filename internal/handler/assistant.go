package handler

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
)

type generateInput struct {
	Body struct {
		Wish string `json:"wish" minLength:"2" maxLength:"2000" example:"I want to cook ramen"`
	}
}

type askInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Messages []domain.ChatMessage `json:"messages" minItems:"1" maxItems:"40" nullable:"false" doc:"The conversation so far, ending with the new question"`
	}
}

type answerOutput struct {
	Body struct {
		Text string `json:"text"`
	}
}

func registerAssistant(api huma.API, svc *service.Assistant) {
	tags := []string{"Assistant"}
	answer := func(text string, err error) (*answerOutput, error) {
		out := &answerOutput{}
		out.Body.Text = text
		return out, err
	}

	register(api, huma.Operation{
		OperationID: "generate-recipe", Method: http.MethodPost, Path: "/api/recipes/generate", Tags: tags,
		Summary: "Let Gemini write a new recipe and store it; this plans nothing and buys nothing", DefaultStatus: http.StatusCreated,
		Errors: []int{http.StatusServiceUnavailable},
	}, func(ctx context.Context, in *generateInput) (*recipeOutput, error) {
		recipe, err := svc.CreateRecipe(ctx, in.Body.Wish, "manual")
		return &recipeOutput{Body: recipe}, err
	})

	register(api, huma.Operation{
		OperationID: "ask-about-recipe", Method: http.MethodPost, Path: "/api/recipes/{id}/ask", Tags: tags,
		Summary: "Ask Gemini about a recipe; it knows the current step and timers",
		Errors:  []int{http.StatusNotFound, http.StatusServiceUnavailable},
	}, func(ctx context.Context, in *askInput) (*answerOutput, error) {
		return answer(svc.Ask(ctx, in.ID, in.Body.Messages))
	})

	register(api, huma.Operation{
		OperationID: "get-recipe-prompt", Method: http.MethodGet, Path: "/api/recipes/{id}/prompt", Tags: tags,
		Summary: "Prompt to paste into the Gemini app", Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *idInput) (*answerOutput, error) {
		return answer(svc.Prompt(ctx, in.ID))
	})
}
