package service

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
)

// SaveRecipe writes down a new recipe. Its ingredients are linked to the fridge.
func (s *Actions) SaveRecipe(ctx context.Context, in domain.SaveRecipe) (domain.Outcome, error) {
	k, err := s.look(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	if slices.ContainsFunc(k.recipes, func(r domain.RecipeSummary) bool { return sameName(r.Title, in.Title) }) {
		return domain.Outcome{}, fmt.Errorf("%w: there is a recipe called %s already. Change that one with change_recipe, or ask for another title", domain.ErrConflict, in.Title)
	}
	var recipe domain.Recipe
	switch {
	case in.Invent != "":
		recipe, err = s.Assistant.CreateRecipe(ctx, in.Title+": "+in.Invent, "manual")
	case len(in.Ingredients) == 0:
		return k.not("What goes into %s?", in.Title)
	case len(in.Steps) == 0:
		return domain.Outcome{}, fmt.Errorf("%w: a recipe needs steps. Write how it is usually cooked", domain.ErrInvalid)
	default:
		draft := domain.RecipeDraft{Title: capital(strings.TrimSpace(in.Title)), Servings: cmp.Or(in.Servings, len(domain.People)), EstTotalSec: 60 * in.Minutes, SourceType: "manual"}
		for _, item := range in.Ingredients {
			i, question, err := k.ingredient(domain.Ingredient{}, item)
			if question != nil || err != nil {
				return *cmp.Or(question, &domain.Outcome{}), err
			}
			draft.Ingredients = append(draft.Ingredients, i)
		}
		timers := 0
		for n, step := range in.Steps {
			seconds := int(60 * step.Minutes)
			timers += seconds
			draft.Steps = append(draft.Steps, domain.Step{Title: cmp.Or(strings.TrimSpace(step.Title), fmt.Sprintf("%d", n+1)), Text: strings.TrimSpace(step.Text), EstTimerSec: seconds})
		}
		draft.EstTotalSec = max(draft.EstTotalSec, timers)
		if recipe, err = s.Recipes.Create(ctx, draft); err == nil {
			recipe, err = s.Recipes.Estimated(ctx, recipe.ID)
		}
	}
	if err != nil {
		return domain.Outcome{}, err
	}
	var contents []string
	for _, i := range recipe.Ingredients {
		contents = append(contents, strings.TrimSpace(i.Quantity()+" "+i.Name))
	}
	text := k.l.say("The recipe %s is saved, with %s.", recipe.Title, strings.Join(contents, ", ")) + k.allOf(recipe)
	if in.Plan {
		planned, err := s.plan(ctx, k, recipe, true)
		return did(text + " " + planned), err
	}
	return did(text), nil
}

// allOf says how many calories a recipe has, and what is not in that number.
func (k kitchen) allOf(r domain.Recipe) string {
	if r.Nutrition.Kcal == 0 {
		return ""
	}
	return " " + strings.Join(append([]string{k.l.say("All of it has %.0f kcal.", r.Nutrition.Kcal)}, k.missing([]domain.Receipt{{Missing: r.Nutrition.Missing}})...), " ")
}

// ingredient reads what somebody says about an ingredient. The one before is empty when it is new.
func (k kitchen) ingredient(was domain.Ingredient, said domain.RecipeItem) (domain.Ingredient, *domain.Outcome, error) {
	i, product := was, k.productOf(was.ProductID)
	if i.Name == "" {
		found := k.findProducts(said.Name)
		switch len(found) {
		case 0:
		case 1:
			product = &found[0]
			i.ProductID = &product.ID
		default:
			names := make([]string, len(found))
			for at, p := range found {
				names[at] = p.Name
			}
			question, _ := k.which(names)
			return i, &question, nil
		}
		i.Name, i.Unit, i.StoreCategory = spelled(said.Name, product), "g", cmp.Or(said.Category, "other")
		if product != nil {
			i.StoreCategory = cmp.Or(said.Category, product.Category)
			if product.DefaultUnit == "pcs" {
				i.Unit = "pcs"
			}
		}
	}
	text := strings.TrimSpace(said.Amount)
	if text == "" || strings.HasPrefix(text, "?") {
		return i, nil, nil
	}
	sign := 0.0
	if rest, more := strings.CutPrefix(text, "+"); more {
		sign, text = 1, rest
	} else if rest, less := strings.CutPrefix(text, "-"); less {
		sign, text = -1, rest
	}
	had, ok := domain.ParseHad(text)
	switch {
	case !ok:
		return i, nil, fmt.Errorf("%w: the amount of %s must be like 300 g, 2 pcs or 1 tbsp, and not %q", domain.ErrInvalid, said.Name, said.Amount)
	case had.Percent > 0: // "half of the butter"
		had = domain.Had{Amount: was.Amount * had.Percent / 100, Unit: was.Unit}
	case had.Unit == "":
		had.Unit = i.Unit
		if was.Name == "" && product == nil && had.Amount <= 10 {
			had.Unit = "pcs"
		}
	case !slices.Contains(units, had.Unit) && had.Unit != "pack":
		return i, nil, fmt.Errorf("%w: the unit of %s must be g, ml, pcs, tbsp, tsp or pack, and not %q", domain.ErrInvalid, said.Name, had.Unit)
	}
	if sign != 0 && had.Unit != was.Unit && was.Amount > 0 { // "50 g more" of something that is counted
		draft := domain.ProductDraft{Name: i.Name, DefaultUnit: "g"}
		if product != nil {
			draft = product.ProductDraft
		}
		more, question := k.grams(draft, had.Amount, had.Unit)
		per, second := k.grams(draft, 1, was.Unit)
		if question = cmp.Or(question, second); question != nil {
			return i, question, nil
		}
		had = domain.Had{Amount: more / per, Unit: was.Unit}
	}
	i.Amount, i.Unit = had.Amount, had.Unit
	if sign != 0 {
		i.Amount = max(0, was.Amount+sign*had.Amount)
	}
	i.Amount = domain.Tenths(i.Amount)
	return i, nil, nil
}

// theRecipe returns the recipe that somebody means, or what to say when that is not clear.
func (k kitchen) theRecipe(said string) (*domain.RecipeSummary, *domain.Outcome, error) {
	all := make([]called, len(k.recipes))
	for i, r := range k.recipes {
		all[i] = called{name: r.Title}
	}
	found := closest(said, all)
	switch len(found) {
	case 0:
		return nil, nil, fmt.Errorf("%w: there is no recipe %q. Take a title from the list, or tell them that there is none", domain.ErrNotFound, said)
	case 1:
		return &k.recipes[found[0]], nil, nil
	}
	var names []string
	for _, at := range found {
		names = append(names, k.recipes[at].Title)
	}
	question, _ := k.which(names)
	return nil, &question, nil
}

// ChangeRecipe changes a recipe of the list.
func (s *Actions) ChangeRecipe(ctx context.Context, in domain.ChangeRecipe) (domain.Outcome, error) {
	k, err := s.look(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	summary, question, err := k.theRecipe(in.Recipe)
	if question != nil || err != nil {
		return *cmp.Or(question, &domain.Outcome{}), err
	}
	before, err := s.Recipes.Get(ctx, summary.ID)
	if err != nil {
		return domain.Outcome{}, err
	}
	change, facts, question, err := k.recipeChange(before, in)
	if question != nil || err != nil {
		return *cmp.Or(question, &domain.Outcome{}), err
	}
	if before.IsLocked && (!change.Empty() || in.Undo || in.Redo || in.Delete) {
		return k.not("%s is locked, so nothing has changed. Only you can open its lock, on the screen.", before.Title)
	}
	var sentences []string
	switch {
	case in.Delete:
		if key := fmt.Sprintf("delete recipe %d", before.ID); in.Confirmed != key {
			question, err := k.not("The recipe %s would be gone. Shall I really delete it?", before.Title)
			question.Confirm = key
			return question, err
		}
		return did(k.l.say("Deleted: %s.", before.Title)), s.Recipes.Delete(ctx, before.ID)
	case in.Undo:
		if err := s.Recipes.Undo(ctx, before.ID); err != nil {
			return domain.Outcome{}, err
		}
		sentences = append(sentences, k.l.say("The last change of %s is taken back.", before.Title))
	case in.Redo:
		if err := s.Recipes.Redo(ctx, before.ID); err != nil {
			return domain.Outcome{}, err
		}
		sentences = append(sentences, k.l.say("The change of %s is there again.", before.Title))
	}
	if !change.Empty() {
		if err := s.Recipes.Edit(ctx, before.ID, change); err != nil {
			return domain.Outcome{}, err
		}
		sentences = append(sentences, k.l.say("Changed in %s: %s.", before.Title, strings.Join(facts, ", ")))
	}
	after, err := s.Recipes.Estimated(ctx, before.ID)
	if err != nil {
		return domain.Outcome{}, err
	}
	if len(sentences) > 0 && !same(before.Nutrition.Kcal, after.Nutrition.Kcal) {
		sentences = append(sentences, strings.TrimSpace(k.allOf(after)))
	}
	if in.Plan != nil {
		planned, err := s.plan(ctx, k, after, *in.Plan)
		if err != nil {
			return domain.Outcome{}, err
		}
		sentences = append(sentences, planned)
	}
	if in.Favorite != nil {
		if err := s.Recipes.SetFavorite(ctx, before.ID, *in.Favorite); err != nil {
			return domain.Outcome{}, err
		}
		sentences = append(sentences, k.l.say(map[bool]string{true: "%s is a favourite now.", false: "%s is no favourite any more."}[*in.Favorite], after.Title))
	}
	if len(sentences) == 0 {
		return domain.Outcome{}, fmt.Errorf("%w: nothing has changed, because %s is like that already. When something else takes the place of an ingredient, send that one, with instead_of", domain.ErrInvalid, before.Title)
	}
	return did(strings.Join(sentences, " ")), nil
}

// recipeChange finds the ingredients and steps that somebody means, and describes what is different then.
func (k kitchen) recipeChange(r domain.Recipe, in domain.ChangeRecipe) (c domain.RecipeChange, facts []string, question *domain.Outcome, err error) {
	c = domain.RecipeChange{Title: strings.TrimSpace(in.Title), Servings: in.Servings}
	if c.Title != "" {
		facts = append(facts, k.l.say("the title is %s now", c.Title))
	}
	if c.Servings > 0 {
		facts = append(facts, k.l.say("%d servings", c.Servings))
	}
	if in.Minutes > 0 {
		c.EstTotalSec = new(60 * in.Minutes)
		facts = append(facts, k.l.say("%d minutes", in.Minutes))
	}
	all := make([]called, len(r.Ingredients))
	for i, item := range r.Ingredients {
		all[i] = k.called(item.Name, item.ProductID)
	}
	which := func(found []int) *domain.Outcome {
		names := make([]string, len(found))
		for i, at := range found {
			names[i] = strings.TrimSpace(r.Ingredients[at].Quantity() + " " + r.Ingredients[at].Name)
		}
		question, _ := k.which(names)
		return &question
	}
	if len(in.Ingredients) == 1 && len(in.Remove) == 1 && in.Ingredients[0].InsteadOf == "" && strings.TrimSpace(in.Ingredients[0].Amount) == "" && len(closest(in.Ingredients[0].Name, all)) == 0 { // one comes and one goes
		in.Ingredients = []domain.RecipeItem{in.Ingredients[0]}
		in.Ingredients[0].InsteadOf = in.Remove[0]
	}
	for _, said := range in.Ingredients {
		found := closest(said.Name, all)
		if len(found) > 1 {
			return c, nil, which(found), nil
		}
		was := domain.Ingredient{}
		if len(found) == 1 {
			was = r.Ingredients[found[0]]
		}
		if said.InsteadOf != "" {
			replaced := closest(said.InsteadOf, all)
			switch {
			case len(replaced) > 1:
				return c, nil, which(replaced), nil
			case was.ID != 0 && (len(replaced) == 0 || sameName(was.Name, said.Name)): // the other way round
				said.Name = said.InsteadOf
			case len(replaced) == 1:
				was = r.Ingredients[replaced[0]]
			default:
				return c, nil, nil, fmt.Errorf("%w: there is no %s in %s", domain.ErrNotFound, said.InsteadOf, r.Title)
			}
			other, fact, question, err := k.instead(was, said)
			if question != nil || err != nil {
				return c, nil, question, err
			}
			c.Ingredients, facts = append(c.Ingredients, other), append(facts, fact)
			continue
		}
		less, more := strings.HasPrefix(said.Amount, "-"), strings.HasPrefix(said.Amount, "+")
		if was.ID == 0 && (less || more && len(k.findProducts(said.Name)) != 1) { // "add 40 g of cheddar" is right, also when there was none
			return c, nil, nil, fmt.Errorf("%w: there is no %s in %s, so there cannot be more or less of it", domain.ErrNotFound, said.Name, r.Title)
		}
		if was.ID != 0 && strings.TrimSpace(said.Amount) == "" {
			return c, nil, nil, fmt.Errorf("%w: say in amount how much %s there is in %s then. When something else takes its place, send that one, with instead_of", domain.ErrInvalid, was.Name, r.Title)
		}
		item, question, err := k.ingredient(was, said)
		if question != nil || err != nil {
			return c, nil, question, err
		}
		if was.ID != 0 && item.Quantity() == was.Quantity() && item.Name == was.Name && item.StoreCategory == was.StoreCategory && reflect.DeepEqual(item.ProductID, was.ProductID) {
			continue // "200 g, instead of 200 g" is no change
		}
		c.Ingredients = append(c.Ingredients, domain.IngredientChange{ID: was.ID, ProductID: item.ProductID, Name: item.Name, Amount: &item.Amount, Unit: item.Unit, StoreCategory: item.StoreCategory})
		fact := strings.TrimSpace(item.Quantity() + " " + item.Name)
		if was.ID == 0 {
			fact = k.l.say("%s is new", fact)
		} else if was.Amount > 0 {
			fact += k.l.say(", instead of %s", was.Quantity())
		}
		facts = append(facts, fact)
	}
	for _, said := range in.Remove {
		found := closest(said, all)
		switch len(found) {
		case 0:
			return c, nil, nil, fmt.Errorf("%w: there is no %s in %s", domain.ErrNotFound, said, r.Title)
		case 1:
		default:
			return c, nil, which(found), nil
		}
		id := r.Ingredients[found[0]].ID
		if slices.ContainsFunc(c.Ingredients, func(other domain.IngredientChange) bool { return other.ID == id }) {
			continue // "carrots instead of spinach, without spinach": there is none any more
		}
		c.Ingredients = append(c.Ingredients, domain.IngredientChange{ID: id, Remove: true})
		facts = append(facts, k.l.say("without %s", r.Ingredients[found[0]].Name))
	}
	for _, said := range in.Steps {
		if said.Remove && said.Step <= 0 {
			return c, nil, nil, fmt.Errorf("%w: say in step which of the %d steps of %s goes", domain.ErrInvalid, len(r.Steps), r.Title)
		}
		step := domain.StepChange{Remove: said.Remove, Title: strings.TrimSpace(said.Title)}
		if said.Step > 0 {
			if said.Step > len(r.Steps) {
				return c, nil, nil, fmt.Errorf("%w: %s has only %d steps", domain.ErrNotFound, r.Title, len(r.Steps))
			}
			step.ID = r.Steps[said.Step-1].ID
		} else {
			step.Title = cmp.Or(step.Title, fmt.Sprintf("%d", len(r.Steps)+1))
		}
		if said.Text != "" {
			step.Text = &said.Text
		}
		if said.Minutes > 0 {
			step.EstTimerSec = new(int(60 * said.Minutes))
		}
		c.Steps = append(c.Steps, step)
		switch {
		case said.Remove:
			facts = append(facts, k.l.say("without step %d", said.Step))
		case said.Step > 0:
			facts = append(facts, k.l.say("step %d is different", said.Step))
		default:
			facts = append(facts, k.l.say("the step %s is new", step.Title))
		}
	}
	return c, facts, nil, nil
}

// instead puts another product in the place of an ingredient. Linking it to the fridge was once only possible with a new one, and then there were two.
func (k kitchen) instead(was domain.Ingredient, said domain.RecipeItem) (domain.IngredientChange, string, *domain.Outcome, error) {
	said.Amount = cmp.Or(strings.TrimSpace(said.Amount), was.Quantity())
	item, question, err := k.ingredient(domain.Ingredient{}, said)
	if question != nil || err != nil {
		return domain.IngredientChange{}, "", question, err
	}
	change := domain.IngredientChange{ID: was.ID, ProductID: item.ProductID, Name: item.Name, Amount: &item.Amount, Unit: item.Unit, StoreCategory: item.StoreCategory}
	return change, k.l.say("%s instead of %s", strings.TrimSpace(item.Quantity()+" "+item.Name), was.Name), nil, nil
}

// plan puts a recipe on the plan or takes it off, and says what that means for the shopping list.
func (s *Actions) plan(ctx context.Context, k kitchen, r domain.Recipe, planned bool) (string, error) {
	need, err := s.Recipes.Missing(ctx, r)
	if err != nil {
		return "", err
	}
	if err := s.Recipes.SetPlanned(ctx, r.ID, planned); err != nil {
		return "", err
	}
	if !planned {
		return k.l.say("%s is not planned any more.", r.Title), nil
	}
	if len(need) == 0 {
		return k.l.say("%s is planned. Everything for it is at home.", r.Title), nil
	}
	names := make([]string, len(need))
	for i, item := range need {
		names[i] = strings.TrimSpace(item.Quantity + " " + item.Name)
	}
	return k.l.say("%s is planned. On the shopping list: %s.", r.Title, strings.Join(names, ", ")), nil
}
