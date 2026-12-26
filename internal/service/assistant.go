package service

import (
	"context"
	"fmt"
	"os"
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
- Use g or ml where possible, pcs for countable items, and tbsp or tsp only for small amounts.
- When an ingredient is one of the products listed below, also one that is running low or out of stock, use exactly that product name.`

	intentRules = `Classify a message that someone sent to their kitchen assistant.
- "recipe": they want to cook or eat something. "text" is the wish, with every detail they mentioned.
- "task": they want to remember or do a chore. "text" is the chore as a short instruction, such as "Take out the compost".
- "shopping": they report what they bought, ask to put things on the shopping list, or say that food is running out. "text" repeats the message.
- "list": they ask what is on the shopping list. "text" is empty.
- "ideas": they ask which dish they could cook, without naming one, for example "what can we cook in under 20 min?".
  "max_minutes" is the time limit or 0, and "from_fridge" is true when they want to use what is at home.
- "other": anything else, for example what somebody ate, corrections, questions, music, or calories. "text" is empty.
Keep the language of the message. When it refers to earlier messages, "text" must make sense without them.`

	photoRules = `
The person has sent %d photos with this message or right before it, and we do not know yet what they show. One more kind is possible:
- "groceries": they say or confirm that the photos show food or other products for the fridge, for example "yes" or "add these". "text" is empty.
When they also report what they bought or did not get, the kind is "shopping".`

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
	video    *gemini.Client
	recipes  *Recipes
	cooking  *Cooking
	fridge   *Fridge
	media    *Media
	stopping <-chan struct{}
}

// NewAssistant returns an Assistant service. The quick client uses small models for
// decisions that someone is waiting for. The video client is more patient.
// Closing the stopping channel ends recipes in progress.
func NewAssistant(g, quick, video *gemini.Client, recipes *Recipes, cooking *Cooking, fridge *Fridge, media *Media, stopping <-chan struct{}) *Assistant {
	return &Assistant{
		gemini: g, quick: quick, video: video,
		recipes: recipes, cooking: cooking, fridge: fridge, media: media, stopping: stopping,
	}
}

// CreateRecipe writes a recipe for a wish such as "I want to cook ramen", stores it and
// puts its ingredients on the shopping list. It continues when the caller disconnects,
// because a suspended iPad should still find the recipe later.
func (s *Assistant) CreateRecipe(ctx context.Context, wish, source string) (domain.Recipe, error) {
	return s.write(ctx, s.gemini, wish, domain.RecipeDraft{SourceType: source})
}

// RecipeFromMedia watches a video and writes down what is cooked in it.
func (s *Assistant) RecipeFromMedia(ctx context.Context, id int64) (domain.Recipe, error) {
	drop, err := s.media.Get(ctx, id)
	if err != nil {
		return domain.Recipe{}, err
	}
	if drop.Download == domain.DownloadQueued { // a chat message instead of the video would lead to an invented recipe
		return domain.Recipe{}, fmt.Errorf("%w: wait until the reel has finished downloading", domain.ErrConflict)
	}
	var video []gemini.Attachment
	switch {
	case drop.Platform == domain.PlatformYouTube:
		video = append(video, gemini.Attachment{URL: drop.URL})
	case drop.HasVideo:
		path, err := s.media.VideoPath(ctx, id)
		if err != nil {
			return domain.Recipe{}, err
		}
		data, err := os.ReadFile(path) //nolint:gosec // our own media directory
		if err != nil {
			return domain.Recipe{}, fmt.Errorf("read video: %w", err)
		}
		if len(data) <= gemini.MaxAttachment {
			video = append(video, gemini.Attachment{MIME: "video/mp4", Data: data})
		}
	}
	if len(video) == 0 && drop.Thumbnail != "" {
		if picture, err := s.media.Picture(drop); err == nil {
			video = append(video, gemini.Attachment{MIME: picture.ContentType, Data: picture.Data})
		}
	}
	if len(video) == 0 && drop.Caption == "" {
		return domain.Recipe{}, fmt.Errorf("%w: there is no video or caption yet to read the recipe from", domain.ErrInvalid)
	}
	request := "Write down the recipe of this cooking video as it is shown. Fill in amounts that are not mentioned with sensible ones." +
		"\nTitle: " + drop.Title + "\nCaption: " + drop.Caption
	return s.write(ctx, s.video, request, domain.RecipeDraft{SourceType: drop.Platform, SourceURL: drop.URL}, video...)
}

// write lets Gemini write a recipe. The source is taken from the template.
func (s *Assistant) write(ctx context.Context, g *gemini.Client, wish string, template domain.RecipeDraft, video ...gemini.Attachment) (domain.Recipe, error) {
	ctx, cancel := detach(ctx, s.stopping)
	defer cancel()
	kitchen, err := s.kitchen(ctx)
	if err != nil {
		return domain.Recipe{}, err
	}
	var draft domain.RecipeDraft
	if err := g.JSON(ctx, recipeRules+"\n\n"+kitchen, wish, recipeSchema(), &draft, video...); err != nil {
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
	return s.recipes.CreateWithShopping(ctx, draft)
}

// Understand finds out what a chat message asks for. The history helps with messages such as "that one, too", and
// photos says how many photos wait for an explanation.
func (s *Assistant) Understand(ctx context.Context, message string, history []domain.SaidMessage, photos int) (domain.Intent, error) {
	var intent domain.Intent
	rules, kinds := intentRules, []string{
		domain.IntentRecipe, domain.IntentTask, domain.IntentShopping, domain.IntentList, domain.IntentIdeas, domain.IntentOther,
	}
	if photos > 0 {
		rules, kinds = rules+fmt.Sprintf(photoRules, photos), append(kinds, domain.IntentGroceries)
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
	}, "kind", "text", "max_minutes", "from_fridge"), &intent)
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
		}, "name", "amount", "unit", "store_category")),
		"steps": list(object(map[string]any{
			"title": text(), "text": text(), "est_timer_sec": integer,
		}, "title", "text", "est_timer_sec")),
	}, "title", "servings", "est_total_sec", "ingredients", "steps")
}
