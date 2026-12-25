package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/gemini"
)

const (
	household = "You help a household of two people who cook at home in Berlin, Germany. " +
		"Use metric units and degrees Celsius, and ingredients that REWE, Edeka, Lidl or Aldi sell. " +
		"Answer in the language of the request."

	recipeRules = household + ` Write one complete recipe for the request, for 2 servings unless it says otherwise.
Rules:
- 3 to 10 steps in cooking order. "title" is a short name such as "Simmer broth"; "text" has the full instructions with amounts.
- "est_timer_sec" is the waiting or cooking time that deserves a kitchen timer, and 0 for steps such as chopping.
- "est_total_sec" is the realistic total time including preparation.
- Use g or ml where possible, pcs for countable items, and tbsp or tsp only for small amounts.`

	intentRules = `Classify a message that someone sent to their kitchen assistant.
- "recipe": they want to cook or eat something. "text" is the wish, with every detail they mentioned.
- "task": they want to remember or do a chore. "text" is the chore as a short instruction, such as "Take out the compost".
- "other": anything else, including reports about finished shopping. "text" is empty.
Keep the language of the message.`

	chatRules = household + " You are the sous-chef during cooking. Hands are messy and time is short: " +
		"answer in at most four short sentences of plain text without Markdown."
)

var (
	units      = []string{"g", "ml", "pcs", "tbsp", "tsp"}
	categories = []string{"produce", "pantry", "dairy", "protein", "bakery", "frozen", "other"}
)

// Assistant uses Gemini to write recipes and to answer questions while cooking.
type Assistant struct {
	gemini   *gemini.Client
	quick    *gemini.Client
	recipes  *Recipes
	cooking  *Cooking
	stopping <-chan struct{}
}

// NewAssistant returns an Assistant service. The quick client uses small models for
// decisions that someone is waiting for. Closing the stopping channel ends recipes in progress.
func NewAssistant(g, quick *gemini.Client, recipes *Recipes, cooking *Cooking, stopping <-chan struct{}) *Assistant {
	return &Assistant{gemini: g, quick: quick, recipes: recipes, cooking: cooking, stopping: stopping}
}

// CreateRecipe writes a recipe for a wish such as "I want to cook ramen", stores it and
// puts its ingredients on the shopping list. It continues when the caller disconnects,
// because a suspended iPad should still find the recipe later.
func (s *Assistant) CreateRecipe(ctx context.Context, wish, source string) (domain.Recipe, error) {
	ctx, cancel := detach(ctx, s.stopping)
	defer cancel()
	var draft domain.RecipeDraft
	if err := s.gemini.JSON(ctx, recipeRules, wish, recipeSchema(), &draft); err != nil {
		return domain.Recipe{}, err
	}
	draft.SourceType, draft.SourceURL = source, ""
	draft.Servings = max(1, draft.Servings)
	draft.EstTotalSec = max(0, draft.EstTotalSec)
	for i := range draft.Steps {
		step := &draft.Steps[i]
		if step.Title = strings.TrimSpace(step.Title); step.Title == "" {
			return domain.Recipe{}, fmt.Errorf("gemini returned no title for step %d", i+1)
		}
		step.EstTimerSec = min(max(0, step.EstTimerSec), 86400)
	}
	draft.Ingredients = slices.DeleteFunc(draft.Ingredients, func(item domain.Ingredient) bool {
		return strings.TrimSpace(item.Name) == "" // nothing to show or to buy
	})
	for i := range draft.Ingredients {
		item := &draft.Ingredients[i]
		item.Name = strings.TrimSpace(item.Name)
		if !slices.Contains(units, item.Unit) || item.Amount < 0 {
			return domain.Recipe{}, fmt.Errorf("gemini returned a bad amount for %q: %v %q", item.Name, item.Amount, item.Unit)
		}
		if !slices.Contains(categories, item.StoreCategory) {
			item.StoreCategory = "other"
		}
	}
	return s.recipes.CreateWithShopping(ctx, draft)
}

// Understand finds out what a chat message asks for.
func (s *Assistant) Understand(ctx context.Context, message string) (domain.Intent, error) {
	var intent domain.Intent
	err := s.quick.JSON(ctx, intentRules, message, map[string]any{
		"type": "object", "required": []string{"kind", "text"},
		"properties": map[string]any{
			"kind": map[string]any{"type": "string", "enum": []string{domain.IntentRecipe, domain.IntentTask, domain.IntentOther}},
			"text": map[string]any{"type": "string"},
		},
	}, &intent)
	return intent, err
}

// Ask answers the last message of a conversation about a recipe.
func (s *Assistant) Ask(ctx context.Context, recipeID int64, messages []domain.ChatMessage) (string, error) {
	if len(messages) == 0 || messages[len(messages)-1].Role != domain.ChatUser {
		return "", fmt.Errorf("%w: the last message must be a question", domain.ErrInvalid)
	}
	situation, err := s.situation(ctx, recipeID)
	if err != nil {
		return "", err
	}
	return s.gemini.Chat(ctx, chatRules+"\n\n"+situation, messages)
}

// Prompt returns text to paste into the Gemini app.
func (s *Assistant) Prompt(ctx context.Context, recipeID int64) (string, error) {
	situation, err := s.situation(ctx, recipeID)
	if err != nil {
		return "", err
	}
	return chatRules + "\n\n" + situation + "\n\nMy question: ", nil
}

// situation describes the recipe and how far the cooking has got.
func (s *Assistant) situation(ctx context.Context, recipeID int64) (string, error) {
	recipe, err := s.recipes.Get(ctx, recipeID)
	if err != nil {
		return "", err
	}
	session, now, err := s.cooking.Active(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Recipe: %s (%d servings)\nIngredients:\n", recipe.Title, recipe.Servings)
	for _, i := range recipe.Ingredients {
		fmt.Fprintf(&b, "- %s %s\n", i.Name, i.Quantity())
	}
	b.WriteString("Steps:\n")
	for _, step := range recipe.Steps {
		fmt.Fprintf(&b, "%d. %s: %s\n", step.StepNum, step.Title, step.Text)
	}
	if session == nil || session.RecipeID != recipeID {
		b.WriteString("Cooking has not started yet.")
		return b.String(), nil
	}
	fmt.Fprintf(&b, "Cooking started %d minutes ago.", int(now.Sub(session.StartedAt)/time.Minute))
	for _, t := range session.Timers {
		switch t.Status {
		case domain.TimerDone:
			fmt.Fprintf(&b, "\nStep %d is done.", t.StepNum)
		case domain.TimerRunning, domain.TimerPaused:
			fmt.Fprintf(&b, "\nStep %d is in progress (timer %s, %d seconds left).", t.StepNum, t.Status, t.Remaining(now))
		}
	}
	return b.String(), nil
}

func recipeSchema() map[string]any {
	text := map[string]any{"type": "string"}
	integer := map[string]any{"type": "integer"}
	object := func(properties map[string]any, required ...string) map[string]any {
		return map[string]any{"type": "object", "properties": properties, "required": required}
	}
	list := func(items map[string]any) map[string]any { return map[string]any{"type": "array", "items": items} }
	return object(map[string]any{
		"title": text, "servings": integer, "est_total_sec": integer,
		"ingredients": list(object(map[string]any{
			"name": text, "amount": map[string]any{"type": "number"},
			"unit":           map[string]any{"type": "string", "enum": units},
			"store_category": map[string]any{"type": "string", "enum": categories},
		}, "name", "amount", "unit", "store_category")),
		"steps": list(object(map[string]any{
			"title": text, "text": text, "est_timer_sec": integer,
		}, "title", "text", "est_timer_sec")),
	}, "title", "servings", "est_total_sec", "ingredients", "steps")
}
