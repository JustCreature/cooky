package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// Improvisations stores dishes that people cook without a recipe. The draft among the recipes with the same id has their name and ingredients.
type Improvisations struct{ db *sql.DB }

// NewImprovisations returns an Improvisations repo.
func NewImprovisations(db *sql.DB) *Improvisations { return &Improvisations{db: db} }

func (r *Improvisations) change(ctx context.Context, work func(*sql.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := work(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func improvisations(ctx context.Context, q querier, where string, args ...any) ([]domain.ImprovisationSummary, error) {
	return collect(ctx, q, func(rows *sql.Rows) (domain.ImprovisationSummary, error) {
		var i domain.ImprovisationSummary
		return i, rows.Scan(&i.ID, &i.Title, &i.IsNamed, &i.CookingSince, &i.SpentSec, &i.Writing, &i.RecipeID, &i.CreatedAt, &i.DishID)
	}, `SELECT i.recipe_id, r.title, i.is_named, i.cooking_since, i.spent_sec, i.writing, i.written_id, i.created_at, i.dish_id
		FROM improvisations i JOIN recipes r ON r.id = i.recipe_id WHERE `+where+` ORDER BY i.cooking_since IS NULL, i.recipe_id DESC`, args...)
}

func oneImprovisation(ctx context.Context, q querier, id int64) (domain.ImprovisationSummary, error) {
	found, err := improvisations(ctx, q, "i.recipe_id = ?", id)
	if err != nil {
		return domain.ImprovisationSummary{}, err
	}
	if len(found) == 0 {
		return domain.ImprovisationSummary{}, fmt.Errorf("%w: there is no improvisation with the id %d", domain.ErrNotFound, id)
	}
	return found[0], nil
}

// List returns the one that is on the stove first, and then the newest ones.
func (r *Improvisations) List(ctx context.Context) ([]domain.ImprovisationSummary, error) {
	return improvisations(ctx, r.db, "1")
}

// Waiting returns one with notes that nobody has read yet, or whose recipe has to be written, or nil.
func (r *Improvisations) Waiting(ctx context.Context) (*domain.ImprovisationSummary, error) {
	for _, what := range []string{
		"EXISTS (SELECT 1 FROM cooking_notes n WHERE n.improvisation_id = i.recipe_id AND n.state = 'pending')", // first, because the recipe needs them
		"i.writing = 'queued'",
	} {
		if found, err := improvisations(ctx, r.db, what); err != nil || len(found) > 0 {
			if err != nil {
				return nil, err
			}
			return &found[0], nil
		}
	}
	return nil, nil
}

// Get returns an improvisation with its notes, and with who has eaten how much of it. Its ingredients are in the draft.
func (r *Improvisations) Get(ctx context.Context, id int64) (domain.Improvisation, error) {
	summary, err := oneImprovisation(ctx, r.db, id)
	i := domain.Improvisation{ImprovisationSummary: summary}
	if err != nil {
		return i, err
	}
	if i.Notes, err = collect(ctx, r.db, func(rows *sql.Rows) (domain.CookingNote, error) {
		var n domain.CookingNote
		return n, rows.Scan(&n.ID, &n.Kind, &n.Text, &n.State, &n.At)
	}, "SELECT id, kind, text, state, noted_at FROM cooking_notes WHERE improvisation_id = ? ORDER BY noted_at, id", id); err != nil {
		return i, err
	}
	i.Eaten, err = collect(ctx, r.db, func(rows *sql.Rows) (domain.Share, error) {
		var s domain.Share
		return s, rows.Scan(&s.Person, &s.Percent, &s.Date, &s.Meal)
	}, "SELECT person, portion * 100, log_date, meal_type FROM macro_logs WHERE dish_id = ? ORDER BY person, id", i.DishID)
	return i, err
}

// Start begins a new improvisation and returns its id. What was on the stove is paused, unless it is an improvisation that has nothing in it
// yet: then that is the new one. The time is the one of the kitchen, because it says on which day a dish was cooked.
func (r *Improvisations) Start(ctx context.Context, title string, named bool, now time.Time) (id int64, err error) {
	return id, r.change(ctx, func(tx *sql.Tx) error {
		empty, err := improvisations(ctx, tx, `i.cooking_since IS NOT NULL AND NOT EXISTS (SELECT 1 FROM cooking_notes n WHERE n.improvisation_id = i.recipe_id)
			AND NOT EXISTS (SELECT 1 FROM recipe_ingredients g WHERE g.recipe_id = i.recipe_id)`)
		if err != nil {
			return err
		}
		if len(empty) > 0 {
			if id = empty[0].ID; named {
				return rename(ctx, tx, id, title)
			}
			return nil
		}
		if err := clearStove(ctx, tx, now); err != nil {
			return err
		}
		id, err = insertDraft(ctx, tx, title, named, now)
		if err != nil {
			return err
		}
		return putOnStove(ctx, tx, id, now)
	})
}

func insertDraft(ctx context.Context, tx *sql.Tx, title string, named bool, now time.Time) (int64, error) {
	id, err := insertRecipe(ctx, tx, domain.RecipeDraft{Title: title, Servings: 2, Steps: []domain.Step{}, SourceType: "improvised"})
	if err != nil {
		return 0, err
	}
	return id, execAll(ctx, tx,
		statement{"UPDATE recipes SET is_draft = 1 WHERE id = ?", []any{id}},
		statement{"INSERT INTO improvisations (recipe_id, is_named, created_at) VALUES (?, ?, ?)", []any{id, named, now.UTC()}})
}

// Continue puts a paused improvisation on the stove again, and pauses another one.
func (r *Improvisations) Continue(ctx context.Context, id int64, now time.Time) error {
	return r.change(ctx, func(tx *sql.Tx) error {
		i, err := oneImprovisation(ctx, tx, id)
		if err != nil || i.CookingSince != nil {
			return err
		}
		if err := clearStove(ctx, tx, now); err != nil {
			return err
		}
		return putOnStove(ctx, tx, id, now)
	})
}

func putOnStove(ctx context.Context, tx *sql.Tx, id int64, now time.Time) error {
	return mustAffect(tx.ExecContext(ctx, "UPDATE improvisations SET cooking_since = ? WHERE recipe_id = ?", now.UTC(), id))
}

// clearStove pauses the improvisation that is on the stove. A recipe there has steps and timers, so people have to finish that themselves.
func clearStove(ctx context.Context, tx *sql.Tx, now time.Time) error {
	session, err := activeSession(ctx, tx)
	if err != nil {
		return err
	}
	if session != nil {
		return fmt.Errorf("%w: finish cooking %s first", domain.ErrConflict, session.RecipeTitle)
	}
	return pauseImprovisation(ctx, tx, now)
}

func pauseImprovisation(ctx context.Context, tx *sql.Tx, now time.Time) error {
	active, err := improvisations(ctx, tx, "i.cooking_since IS NOT NULL")
	if err != nil || len(active) == 0 {
		return err
	}
	_, err = pause(ctx, tx, active[0], now)
	return err
}

// pause takes an improvisation from the stove and returns its dish. What is in it leaves the fridge, but only what has not left it before.
func pause(ctx context.Context, tx *sql.Tx, i domain.ImprovisationSummary, now time.Time) (dish int64, err error) {
	if i.DishID != nil {
		dish = *i.DishID
	} else if dish, err = insertDish(ctx, tx, i.ID, now.Format(time.DateOnly), false, nil); err != nil {
		return 0, err
	}
	if err := mustAffect(tx.ExecContext(ctx, "UPDATE improvisations SET cooking_since = NULL, spent_sec = ?, dish_id = ? WHERE recipe_id = ?",
		int(i.Spent(now)/time.Second), dish, i.ID)); err != nil {
		return 0, err
	}
	return dish, settle(ctx, tx, i.ID)
}

// settle makes the dish of an improvisation contain what people have said by now, for everybody who has eaten from it. The fridge follows.
// Before somebody has paused or finished it for the first time, it has no dish, and nothing happens.
func settle(ctx context.Context, tx *sql.Tx, id int64) error {
	i, err := oneImprovisation(ctx, tx, id)
	if err != nil || i.DishID == nil {
		return err
	}
	draft, err := getRecipe(ctx, tx, id)
	if err != nil {
		return err
	}
	products, err := allProducts(ctx, tx)
	if err != nil {
		return err
	}
	parts, err := dishParts(ctx, tx, *i.DishID, 0)
	if err != nil {
		return err
	}
	for _, ingredient := range draft.Ingredients {
		part := ingredient.Back(parts)
		if part == nil {
			continue
		}
		part.ProductID = ingredient.ProductID // or it would be in the dish twice. What it has taken was never in the new package
		if err := mustAffect(tx.ExecContext(ctx, "UPDATE dish_parts SET product_id = ?, taken_grams = 0 WHERE id = ?", part.ProductID, part.ID)); err != nil {
			return err
		}
	}
	if err := correctDish(ctx, tx, *i.DishID, domain.Differences(parts, draft.Contents(products))); err != nil {
		return err
	}
	return setUnknown(ctx, tx, *i.DishID, draft.Unknown(products))
}

// Finish pauses an improvisation. With a meal, the diary has who ate how much of it, instead of what it said about this dish before. Without one,
// the diary only follows what was corrected. Serve gives each person their share, or refuses it.
func (r *Improvisations) Finish(ctx context.Context, id int64, now time.Time, meal *domain.MealLog, serve func(title string, parts []domain.DishPart) ([]domain.MacroEntry, error)) error {
	return r.change(ctx, func(tx *sql.Tx) error {
		i, err := oneImprovisation(ctx, tx, id)
		if err != nil {
			return err
		}
		dish, err := pause(ctx, tx, i, now)
		if err != nil || meal == nil {
			return err
		}
		parts, err := dishParts(ctx, tx, dish, 0)
		if err != nil {
			return err
		}
		eaten, err := serve(i.Title, parts)
		if err != nil {
			return err
		}
		if err := execAll(ctx, tx,
			statement{"DELETE FROM macro_logs WHERE dish_id = ?", []any{dish}},
			statement{"UPDATE dishes SET cooked_on = ? WHERE id = ?", []any{meal.Date, dish}}); err != nil {
			return err
		}
		for _, e := range eaten {
			e.DishID = &dish
			if _, err := insertEntry(ctx, tx, e); err != nil {
				return err
			}
		}
		return nil
	})
}

// AddNote stores what somebody has said, or what a timer did.
func (r *Improvisations) AddNote(ctx context.Context, id int64, n domain.CookingNote) error {
	return r.change(ctx, func(tx *sql.Tx) error {
		if _, err := oneImprovisation(ctx, tx, id); err != nil {
			return err
		}
		return execAll(ctx, tx, statement{
			"INSERT INTO cooking_notes (improvisation_id, kind, text, state, noted_at) VALUES (?, ?, ?, ?, ?)",
			[]any{id, n.Kind, n.Text, n.State, n.At.UTC()},
		})
	})
}

// SetNoteState records whether the ingredients of a note are in the dish.
func (r *Improvisations) SetNoteState(ctx context.Context, id int64, state string) error {
	return execAll(ctx, r.db, statement{"UPDATE cooking_notes SET state = ? WHERE id = ?", []any{state, id}})
}

// ReadAgain puts a note that could not be read back into the queue.
func (r *Improvisations) ReadAgain(ctx context.Context, id, note int64) error {
	return mustAffect(r.db.ExecContext(ctx, "UPDATE cooking_notes SET state = 'pending' WHERE id = ? AND improvisation_id = ? AND state = 'failed'", note, id))
}

// RemoveNote deletes a note.
func (r *Improvisations) RemoveNote(ctx context.Context, id, note int64) error {
	return mustAffect(r.db.ExecContext(ctx, "DELETE FROM cooking_notes WHERE id = ? AND improvisation_id = ?", note, id))
}

// Rename gives an improvisation the name that people want.
func (r *Improvisations) Rename(ctx context.Context, id int64, title string) error {
	return r.change(ctx, func(tx *sql.Tx) error { return rename(ctx, tx, id, title) })
}

func rename(ctx context.Context, tx *sql.Tx, id int64, title string) error {
	if err := mustAffect(tx.ExecContext(ctx, "UPDATE improvisations SET is_named = 1 WHERE recipe_id = ?", id)); err != nil {
		return err
	}
	return call(ctx, tx, id, title)
}

// Call gives an improvisation a name that nobody has thought of. The one that people have given it stays.
func (r *Improvisations) Call(ctx context.Context, id int64, title string) error {
	return r.change(ctx, func(tx *sql.Tx) error {
		i, err := oneImprovisation(ctx, tx, id)
		if err != nil || i.IsNamed || i.Title == title {
			return err
		}
		return call(ctx, tx, id, title)
	})
}

// call changes the name, also in the diary.
func call(ctx context.Context, tx *sql.Tx, id int64, title string) error {
	return execAll(ctx, tx,
		statement{"UPDATE macro_logs SET entry_name = ?1 WHERE dish_id = (SELECT dish_id FROM improvisations WHERE recipe_id = ?2) AND entry_name = (SELECT title FROM recipes WHERE id = ?2)", []any{title, id}},
		statement{"UPDATE recipes SET title = ? WHERE id = ?", []any{title, id}})
}

// SetWriting records how far the recipe is.
func (r *Improvisations) SetWriting(ctx context.Context, id int64, state string) error {
	return mustAffect(r.db.ExecContext(ctx, "UPDATE improvisations SET writing = ? WHERE recipe_id = ?", state, id))
}

// Written connects an improvisation with the recipe that was written of it, which they have cooked with that.
func (r *Improvisations) Written(ctx context.Context, id, recipeID int64, took time.Duration) error {
	return r.change(ctx, func(tx *sql.Tx) error {
		return execAll(ctx, tx,
			statement{"UPDATE improvisations SET writing = '', written_id = ? WHERE recipe_id = ?", []any{recipeID, id}},
			statement{"UPDATE recipes SET is_cooked = 1, last_actual_sec = coalesce(nullif(?, 0), last_actual_sec) WHERE id = ?", []any{int(took / time.Second), recipeID}})
	})
}

// Delete forgets an improvisation. The recipe that was written of it and the diary stay.
func (r *Improvisations) Delete(ctx context.Context, id int64) error {
	return mustAffect(r.db.ExecContext(ctx, "DELETE FROM recipes WHERE id = ? AND is_draft = 1", id))
}

// Split makes a dish of its own of some ingredients and notes, and returns its id. When people have eaten from the dish already, they have eaten
// the same from both.
func (r *Improvisations) Split(ctx context.Context, id int64, s domain.Split, now time.Time) (split int64, err error) {
	return split, r.change(ctx, func(tx *sql.Tx) error {
		from, err := oneImprovisation(ctx, tx, id)
		if err != nil {
			return err
		}
		if split, err = insertDraft(ctx, tx, s.Title, true, now); err != nil {
			return err
		}
		for _, move := range []struct {
			ids   []int64
			query string
		}{
			{s.IngredientIDs, "UPDATE recipe_ingredients SET recipe_id = ? WHERE id = ? AND recipe_id = ?"},
			{s.NoteIDs, "UPDATE cooking_notes SET improvisation_id = ? WHERE id = ? AND improvisation_id = ?"},
		} {
			for _, item := range move.ids {
				if err := mustAffect(tx.ExecContext(ctx, move.query, split, item, id)); errors.Is(err, domain.ErrNotFound) {
					return fmt.Errorf("%w: %s has no ingredient or note with the id %d", err, from.Title, item)
				} else if err != nil {
					return err
				}
			}
		}
		if s.RestTitle != "" {
			if err := call(ctx, tx, id, s.RestTitle); err != nil {
				return err
			}
		}
		if err := forgetVersions(ctx, tx, id); err != nil || from.DishID == nil {
			return err
		}
		return splitDish(ctx, tx, from, split, s.Title)
	})
}

// forgetVersions is for changes that nobody can take back with "undo", because they concern two dishes.
func forgetVersions(ctx context.Context, tx *sql.Tx, id int64) error {
	return execAll(ctx, tx, statement{"DELETE FROM recipe_versions WHERE recipe_id = ?", []any{id}})
}

func splitDish(ctx context.Context, tx *sql.Tx, from domain.ImprovisationSummary, split int64, title string) error {
	var on string
	if err := tx.QueryRowContext(ctx, "SELECT cooked_on FROM dishes WHERE id = ?", *from.DishID).Scan(&on); err != nil {
		return fmt.Errorf("read dish: %w", err)
	}
	eaten, err := entries(ctx, tx, eatersOf, *from.DishID)
	if err != nil {
		return err
	}
	dish, err := insertDish(ctx, tx, split, on, false, nil)
	if err != nil {
		return err
	}
	if err := execAll(ctx, tx,
		statement{"UPDATE improvisations SET dish_id = ? WHERE recipe_id = ?", []any{dish, split}},
		statement{`UPDATE dish_parts SET dish_id = ?1 WHERE dish_id = ?2 AND product_id IN (SELECT product_id FROM recipe_ingredients WHERE recipe_id = ?3)
			AND product_id NOT IN (SELECT product_id FROM recipe_ingredients WHERE recipe_id = ?4 AND product_id IS NOT NULL)`, []any{dish, *from.DishID, split, from.ID}}); err != nil {
		return err
	}
	for _, e := range eaten {
		before := e.ID
		e.DishID, e.Name = &dish, title
		id, err := insertEntry(ctx, tx, e)
		if err != nil {
			return err
		}
		if err := execAll(ctx, tx, statement{"UPDATE eaten_parts SET log_id = ? WHERE log_id = ? AND part_id IN (SELECT id FROM dish_parts WHERE dish_id = ?)", []any{id, before, dish}}); err != nil {
			return err
		}
	}
	if err := settle(ctx, tx, from.ID); err != nil {
		return err
	}
	return settle(ctx, tx, split)
}

// Merge puts all of one improvisation into another one, which stays.
func (r *Improvisations) Merge(ctx context.Context, id, other int64) error {
	return r.change(ctx, func(tx *sql.Tx) error {
		into, err := oneImprovisation(ctx, tx, id)
		if err != nil {
			return err
		}
		from, err := oneImprovisation(ctx, tx, other)
		if err != nil {
			return err
		}
		if err := mergeIngredients(ctx, tx, id, other); err != nil {
			return err
		}
		since := into.CookingSince
		if since == nil {
			since = from.CookingSince
		}
		if err := execAll(ctx, tx,
			statement{"UPDATE cooking_notes SET improvisation_id = ? WHERE improvisation_id = ?", []any{id, other}},
			statement{"UPDATE timers SET improvisation_id = ? WHERE improvisation_id = ?", []any{id, other}},
			statement{"UPDATE improvisations SET cooking_since = NULL WHERE recipe_id = ?", []any{other}},
			statement{"UPDATE improvisations SET cooking_since = ?, spent_sec = ? WHERE recipe_id = ?", []any{since, into.SpentSec + from.SpentSec, id}}); err != nil {
			return err
		}
		if err := forgetVersions(ctx, tx, id); err != nil {
			return err
		}
		if err := mergeDishes(ctx, tx, into, from); err != nil {
			return err
		}
		if err := mustAffect(tx.ExecContext(ctx, "DELETE FROM recipes WHERE id = ?", other)); err != nil {
			return err
		}
		return settle(ctx, tx, id)
	})
}

// mergeIngredients adds up what both dishes have of the same thing.
func mergeIngredients(ctx context.Context, tx *sql.Tx, id, other int64) error {
	into, err := getRecipe(ctx, tx, id)
	if err != nil {
		return err
	}
	from, err := getRecipe(ctx, tx, other)
	if err != nil {
		return err
	}
	for _, i := range from.Ingredients {
		at := slices.IndexFunc(into.Ingredients, func(j domain.Ingredient) bool {
			return i.ProductID != nil && j.IsOf(*i.ProductID) && i.Unit == j.Unit && (i.Amount > 0) == (j.Amount > 0)
		})
		move := statement{"UPDATE recipe_ingredients SET recipe_id = ? WHERE id = ?", []any{id, i.ID}}
		if at >= 0 { // the other one goes with its draft
			move = statement{"UPDATE recipe_ingredients SET amount = amount + ? WHERE id = ?", []any{i.Amount, into.Ingredients[at].ID}}
		}
		if err := execAll(ctx, tx, move); err != nil {
			return err
		}
	}
	return nil
}

// mergeDishes makes one dish in the diary of both. Everybody keeps the food that they have eaten.
func mergeDishes(ctx context.Context, tx *sql.Tx, into, from domain.ImprovisationSummary) error {
	if from.DishID == nil {
		return nil
	}
	if into.DishID == nil {
		return execAll(ctx, tx,
			statement{"UPDATE dishes SET recipe_id = ? WHERE id = ?", []any{into.ID, *from.DishID}},
			statement{"UPDATE macro_logs SET entry_name = ? WHERE dish_id = ? AND entry_name = ?", []any{into.Title, *from.DishID, from.Title}},
			statement{"UPDATE improvisations SET dish_id = ? WHERE recipe_id = ?", []any{*from.DishID, into.ID}})
	}
	dish := *into.DishID
	one, err := eatenDish(ctx, tx, dish)
	if err != nil {
		return err
	}
	other, err := eatenDish(ctx, tx, *from.DishID)
	if err != nil {
		return err
	}
	for _, p := range other.Parts {
		at := slices.IndexFunc(one.Parts, p.Same)
		if at < 0 {
			if err := execAll(ctx, tx, statement{"UPDATE dish_parts SET dish_id = ? WHERE id = ?", []any{dish, p.ID}}); err != nil {
				return err
			}
			continue
		}
		same := one.Parts[at]
		same.InDish, same.Taken, same.Whole = same.InDish+p.InDish, same.Taken+p.Taken, same.Whole.Plus(p.Whole)
		if err := savePart(ctx, tx, same); err != nil {
			return err
		}
	}
	parts, err := dishParts(ctx, tx, dish, 0)
	if err != nil {
		return err
	}
	stay := []int64{}
	for _, e := range domain.Join(one, other, parts) {
		stay = append(stay, e.ID)
		e.DishID, e.Name = &dish, into.Title
		if err := updateEntry(ctx, tx, e); err != nil {
			return err
		}
	}
	ids, err := json.Marshal(stay)
	if err != nil {
		return fmt.Errorf("encode ids: %w", err)
	}
	return execAll(ctx, tx,
		statement{"DELETE FROM macro_logs WHERE dish_id IN (?, ?) AND id NOT IN (SELECT value FROM json_each(?))", []any{dish, *from.DishID, string(ids)}},
		statement{"DELETE FROM dishes WHERE id = ?", []any{*from.DishID}})
}

func eatenDish(ctx context.Context, tx *sql.Tx, id int64) (domain.EatenDish, error) {
	parts, err := dishParts(ctx, tx, id, 0)
	if err != nil {
		return domain.EatenDish{}, err
	}
	eaten, err := entries(ctx, tx, eatersOf, id)
	return domain.EatenDish{Parts: parts, Eaten: eaten}, err
}

type statement struct {
	query string
	args  []any
}

// execAll runs changes that may concern no row at all.
func execAll(ctx context.Context, tx execer, all ...statement) error {
	for _, s := range all {
		if _, err := tx.ExecContext(ctx, s.query, s.args...); err != nil {
			return fmt.Errorf("change improvisation: %w", err)
		}
	}
	return nil
}
