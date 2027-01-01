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
	recipeRules = ` Write one complete recipe for the request, for 2 servings unless it says otherwise.
Rules:
- The whole recipe is in %s, also when the request or the video is in another language.
- The "title" of the recipe is the name of the dish as a good cookbook would print it: 2 to 7 words, for example "Creamy Mushroom Pasta with Thyme".
  Never use the title of a video for it, and no names of people or channels, emojis, hashtags, slogans, or praise such as "the best" or "easy".
- 3 to 10 steps in cooking order. The "title" of a step is short, such as "Simmer broth"; "text" has the full instructions with amounts.
- "est_timer_sec" is the waiting or cooking time that deserves a kitchen timer, and 0 for steps such as chopping.
- "est_total_sec" is the realistic total time including preparation.
- Use g or ml where possible, pcs for countable items, and tbsp or tsp only for small amounts.
- "product_id" is the product of the household that the ingredient is, also one that is low or out, and 0 when there is none. "Whole milk" is
  "Frische Vollmilch 3,5 %% (Weihenstephan)", but not oat milk. The name of the ingredient still follows the rules for goods.
%s

The products of the household:
%s`

	chatRules = " You are the sous-chef during cooking. Hands are messy and time is short: " +
		"answer in at most four short sentences of plain text without Markdown. "
)

var (
	units      = []string{"g", "ml", "pcs", "tbsp", "tsp"}
	categories = []string{"produce", "pantry", "dairy", "protein", "bakery", "frozen", "other"}
)

// Assistant uses Gemini to write recipes and to answer questions while cooking.
type Assistant struct {
	writing  *gemini.Client
	talking  *gemini.Client
	recipes  *Recipes
	cooking  *Cooking
	fridge   *Fridge
	settings *Settings
	stopping <-chan struct{}
}

// NewAssistant returns an Assistant service. The writing client writes recipes, and the talking one answers people who wait.
// Closing the stopping channel ends recipes in progress.
func NewAssistant(writing, talking *gemini.Client, recipes *Recipes, cooking *Cooking, fridge *Fridge, settings *Settings, stopping <-chan struct{}) *Assistant {
	return &Assistant{
		writing: writing, talking: talking, recipes: recipes, cooking: cooking, fridge: fridge, settings: settings, stopping: stopping,
	}
}

// CreateRecipe writes a recipe for a wish such as "I want to cook ramen" and stores it. It continues
// when the caller disconnects, because a suspended iPad should still find the recipe later.
func (s *Assistant) CreateRecipe(ctx context.Context, wish, source string) (domain.Recipe, error) {
	return s.write(ctx, s.writing, wish, domain.RecipeDraft{SourceType: source})
}

// write lets Gemini write a recipe. The source is taken from the template.
func (s *Assistant) write(ctx context.Context, g *gemini.Client, wish string, template domain.RecipeDraft, video ...gemini.Attachment) (domain.Recipe, error) {
	ctx, cancel := detach(ctx, s.stopping)
	defer cancel()
	rules, err := s.recipeRules(ctx)
	if err != nil {
		return domain.Recipe{}, err
	}
	var draft domain.RecipeDraft
	if err := g.JSON(ctx, rules, wish, recipeSchema(), &draft, video...); err != nil {
		return domain.Recipe{}, err
	}
	draft.SourceType, draft.SourceURL = template.SourceType, template.SourceURL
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
	recipe, err := s.recipes.Create(ctx, draft)
	if err != nil {
		return recipe, err
	}
	return s.recipes.Estimated(ctx, recipe.ID)
}

// recipeRules has the language, the goods and the products of the household.
func (s *Assistant) recipeRules(ctx context.Context) (string, error) {
	language, err := s.settings.language(ctx)
	if err != nil {
		return "", err
	}
	naming, err := s.settings.goodsRules(ctx)
	if err != nil {
		return "", err
	}
	products, err := s.fridge.Products(ctx)
	if err != nil {
		return "", err
	}
	var known strings.Builder
	for _, p := range products {
		fmt.Fprintf(&known, "%d: %s (%s)\n", p.ID, p.Name, p.Level())
	}
	return s.settings.household() + fmt.Sprintf(recipeRules, language, naming, known.String()), nil
}

// Ask answers the last message of a conversation about a recipe.
func (s *Assistant) Ask(ctx context.Context, recipeID int64, messages []domain.ChatMessage) (string, error) {
	if len(messages) == 0 || messages[len(messages)-1].Role != domain.ChatUser {
		return "", fmt.Errorf("%w: the last message must be a question", domain.ErrInvalid)
	}
	rules, err := s.chatRules(ctx, recipeID)
	if err != nil {
		return "", err
	}
	return s.talking.Chat(ctx, rules, messages)
}

// Prompt returns text to paste into the Gemini app.
func (s *Assistant) Prompt(ctx context.Context, recipeID int64) (string, error) {
	rules, err := s.chatRules(ctx, recipeID)
	return rules + "\n\nMy question: ", err
}

// chatRules has the language of the kitchen, the recipe and how far the cooking has got.
func (s *Assistant) chatRules(ctx context.Context, recipeID int64) (string, error) {
	answers, err := s.settings.answerRule(ctx)
	if err != nil {
		return "", err
	}
	situation, err := s.situation(ctx, recipeID)
	return s.settings.household() + chatRules + answers + "\n\n" + situation, err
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
	kitchen, err := s.kitchen(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(kitchen)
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
	integer := map[string]any{"type": "integer"}
	return object(map[string]any{
		"title": text(), "servings": integer, "est_total_sec": integer,
		"ingredients": list(object(map[string]any{
			"name": text(), "amount": map[string]any{"type": "number"}, "unit": choice(units...), "store_category": choice(categories...),
			"product_id": integer,
		}, "name", "amount", "unit", "store_category", "product_id")),
		"steps": list(object(map[string]any{
			"title": text(), "text": text(), "est_timer_sec": integer,
		}, "title", "text", "est_timer_sec")),
	}, "title", "servings", "est_total_sec", "ingredients", "steps")
}
