package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/journal"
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

	intentRules = `Classify a message that someone sent to their kitchen assistant.
- "recipe": they want to cook or eat something new. "text" is the wish, with every detail they mentioned. Changing a recipe that they have, for example "more cream
  in the ramen", "we fry the chicken instead" or "undo that", is "other".
- "task": they want to remember or do a chore. "text" is the chore as a short instruction, such as "Take out the compost".
- "shopping": they report what they bought, ask to put things on the shopping list, or say that food is running out. "text" repeats the message.
- "list": they ask what is on the whole shopping list. "text" is empty.
- "plan": it is about cooking one of their recipes or not, or about its ingredients: "plan it", "let's cook the ramen on Friday", "add everything for
  the ramen to the list", "take it off the plan", "we will not cook it after all", "what do we need for the ramen?". "text" is empty.
  It goes before "shopping" and "list". A dish that they have no recipe for is "recipe".
- "ideas": they ask which dish they could cook, without naming one, for example "what can we cook in under 20 min?".
  "max_minutes" is the time limit or 0, and "from_fridge" is true when they want to use what is at home.
- "other": anything else, for example what somebody ate, what they cook without a recipe ("we improvise a salad"), corrections, questions, music, calories, or timers, also
  a reminder in some minutes: "10 minutes for the eggs", "remind me of the oven in half an hour". "text" is empty.
Keep the language of the message. When it refers to earlier messages, "text" must make sense without them.`

	photoRules = `
The person has sent %d photos or videos with this message or right before it, and nobody has said yet what they are for. You cannot see them.
"about_photos" is true when the message is about them. One more kind is possible:
- "groceries": the photos show what they bought or have at home, and it belongs into the fridge. They say so, or confirm it, for example "add these",
  "I have this in the fridge", or "yes" when they were asked whether to put it into the fridge. "text" is empty.
When they also report what they bought or did not get, the kind is "shopping". When they want to cook what the photos show, or a recipe from them,
the kind is "recipe". What somebody ate or drank is "other", also when the photos show packages.`

	onlyPhotos = `(This message has no text, only the photos. When the earlier messages do not say what they are for, the kind is "other".)`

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
	quick    *gemini.Client
	recipes  *Recipes
	cooking  *Cooking
	fridge   *Fridge
	settings *Settings
	stopping <-chan struct{}
}

// NewAssistant returns an Assistant service. The writing client writes recipes, the talking one answers people who wait,
// and the quick one uses small models to understand short messages. Closing the stopping channel ends recipes in progress.
func NewAssistant(writing, talking, quick *gemini.Client, recipes *Recipes, cooking *Cooking, fridge *Fridge, settings *Settings, stopping <-chan struct{}) *Assistant {
	return &Assistant{
		writing: writing, talking: talking, quick: quick, recipes: recipes, cooking: cooking, fridge: fridge, settings: settings, stopping: stopping,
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

// Understand finds out what a chat message asks for. The history helps with messages such as "that one, too", and
// photos says how many photos wait for an explanation. A message with photos needs no text.
func (s *Assistant) Understand(ctx context.Context, message string, history []domain.SaidMessage, photos int) (domain.Intent, error) {
	var intent domain.Intent
	rules, kinds := intentRules, []string{
		domain.IntentRecipe, domain.IntentTask, domain.IntentShopping, domain.IntentList, domain.IntentIdeas, domain.IntentPlan, domain.IntentOther,
	}
	if photos > 0 {
		rules, kinds, message = rules+fmt.Sprintf(photoRules, photos), append(kinds, domain.IntentGroceries), cmp.Or(message, onlyPhotos)
	}
	if len(history) > 0 {
		var earlier strings.Builder
		earlier.WriteString("Earlier messages, only to understand the last one:\n")
		for _, m := range history {
			fmt.Fprintf(&earlier, "- %s: %s\n", m.Role, shorten(m.Text, longMessage))
		}
		message = earlier.String() + "\nThe message to classify:\n" + message
	}
	err := s.quick.JSON(ctx, rules, message, object(map[string]any{
		"kind": choice(kinds...),
		"text": text(), "max_minutes": map[string]any{"type": "integer"}, "from_fridge": map[string]any{"type": "boolean"},
		"about_photos": map[string]any{"type": "boolean"},
	}, "kind", "text", "max_minutes", "from_fridge", "about_photos"), &intent)
	if err == nil {
		journal.Write(ctx, journal.Understood, "as", intent)
	}
	return intent, err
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
