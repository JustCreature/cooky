package handler

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
)

type actionInput[T any] struct{ Body T }

type outcomeOutput struct{ Body domain.Outcome }

// registerActions adds what the assistant can do with one call. Its descriptions are all that the assistant knows about them.
func registerActions(api huma.API, svc *service.Actions) {
	action(api, "eat", "Somebody has eaten or drunk something: one action for each food, also for both people together. Also for another amount than before", svc.Eat)
	action(api, "copy_eaten", "They had something again that is in the diary, with the same amount: \"I had that chicken patty last week, the same for my dinner\", \"copy yesterday's breakfast\". The app finds it there, so never look it up before", svc.CopyEaten)
	action(api, "correct_meal", "Something in the diary is wrong: how much somebody had, how many calories it has, what was in a dish, or who has eaten it, when, and which food it was. What nobody has eaten after all goes back into the fridge by itself", svc.CorrectMeal)
	action(api, "change_product", "Something about a product of the fridge is different: how much there is, its size, its name or its values. Also a new product, and the values of food that only recipes have", svc.ChangeStock)
	action(api, "shopping", "Change the shopping list", svc.Shop)
	action(api, "save_recipe", "Write down a new recipe. It is only planned with plan", svc.SaveRecipe)
	action(api, "change_recipe", "Change, plan, undo or delete a recipe of the list. A dish that they cook now follows", svc.ChangeRecipe)
	action(api, "cook", "The recipe that they cook now, or want to start with now", svc.Cook)
	action(api, "improvise", "A dish that they cook without a recipe", svc.Improvise)
	action(api, "timer", "Start, change or stop timers, or say how much time is left", svc.ControlTimers)
	action(api, "task", "Add a kitchen task, also a reminder without a time, or say that one is done", svc.ChangeTask)
	action(api, "message", "Write to the other person in Telegram, when somebody wants them to know something now", svc.SendMessage)
	action(api, "feedback", "Something is wrong with this app, or missing in it, and somebody wants its developers to know", svc.GiveFeedback)
	action(api, "look_up", "Get what is not written below. You answer after that", svc.LookUp)
}

func action[T any](api huma.API, name, summary string, do func(context.Context, T) (domain.Outcome, error)) {
	register(api, huma.Operation{
		OperationID: "action-" + name, Method: http.MethodPost, Path: domain.ActionPath + name, Tags: []string{"Actions"}, Summary: summary,
		Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *actionInput[T]) (*outcomeOutput, error) {
		outcome, err := do(ctx, in.Body)
		return &outcomeOutput{Body: outcome}, err
	})
}
