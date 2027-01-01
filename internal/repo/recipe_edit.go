package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

const mostVersions = 20 // of a recipe that people can go back

// RecipeEffects is what follows from a change of a recipe that is planned or being cooked.
type RecipeEffects struct {
	Buy    []domain.ShoppingItem // new on the shopping list
	Adjust []domain.ShoppingItem // needed in another quantity
	Drop   []string              // no longer needed
}

// effects works out what follows from a change. It changes the session, which is nil when nobody cooks this recipe.
type effects func(before, after domain.Recipe, session *domain.Session) RecipeEffects

// content is the part of a recipe that people change, and get back.
type content struct {
	Title       string              `json:"title"`
	Servings    int                 `json:"servings"`
	EstTotalSec int                 `json:"est_total_sec"`
	Steps       []domain.Step       `json:"steps"`
	Ingredients []domain.Ingredient `json:"ingredients"`
}

func errLocked(r domain.Recipe) error {
	return fmt.Errorf("%w: %s is locked. Open its lock on the screen first", domain.ErrConflict, r.Title)
}

// Edit changes a recipe and remembers what it was before. Reading and writing happen in one transaction, so two people can change it at the same time.
func (r *Recipes) Edit(ctx context.Context, id int64, now time.Time, change func(domain.Recipe) (domain.Recipe, error), work effects) error {
	return r.edit(ctx, id, work, func(tx *sql.Tx, before domain.Recipe) (domain.Recipe, error) {
		after, err := change(before)
		if err != nil {
			return after, err
		}
		if before.IsDraft && reflect.DeepEqual(before.Ingredients, after.Ingredients) {
			return after, nil // people take back what went into the dish, and not its name
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM recipe_versions WHERE recipe_id = ? AND is_undone = 1", id); err != nil {
			return after, fmt.Errorf("forget what was undone: %w", err)
		}
		return after, keepVersion(ctx, tx, before, now, false)
	})
}

// Undo takes the last change back.
func (r *Recipes) Undo(ctx context.Context, id int64, now time.Time, work effects) error {
	return r.step(ctx, id, now, work, true)
}

// Redo brings back what Undo took away last, unless somebody has changed the recipe since then.
func (r *Recipes) Redo(ctx context.Context, id int64, now time.Time, work effects) error {
	return r.step(ctx, id, now, work, false)
}

// step goes to the newest version in one direction, and keeps the recipe as it is for the way back.
func (r *Recipes) step(ctx context.Context, id int64, now time.Time, work effects, back bool) error {
	return r.edit(ctx, id, work, func(tx *sql.Tx, recipe domain.Recipe) (domain.Recipe, error) {
		var raw string
		err := tx.QueryRowContext(ctx, `DELETE FROM recipe_versions WHERE id = (SELECT max(id) FROM recipe_versions WHERE recipe_id = ? AND is_undone = ?)
			RETURNING content_json`, id, !back).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			if back {
				return recipe, fmt.Errorf("%w: nobody has changed %s", domain.ErrConflict, recipe.Title)
			}
			return recipe, fmt.Errorf("%w: nothing was undone in %s since its last change", domain.ErrConflict, recipe.Title)
		}
		if err != nil {
			return recipe, fmt.Errorf("read version: %w", err)
		}
		var c content
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return recipe, fmt.Errorf("read version: %w", err)
		}
		if err := keepVersion(ctx, tx, recipe, now, back); err != nil {
			return recipe, err
		}
		if recipe.IsDraft {
			c.Title = recipe.Title // the app changes that by itself, and nobody wants to take that back
		}
		recipe.Title, recipe.Servings, recipe.EstTotalSec, recipe.Steps, recipe.Ingredients = c.Title, c.Servings, c.EstTotalSec, c.Steps, c.Ingredients
		return recipe, nil
	})
}

// keepVersion remembers what a recipe is now, for "undo", or for "redo" when it is being undone.
func keepVersion(ctx context.Context, tx *sql.Tx, r domain.Recipe, now time.Time, undone bool) error {
	raw, err := json.Marshal(content{r.Title, r.Servings, r.EstTotalSec, r.Steps, r.Ingredients})
	if err != nil {
		return fmt.Errorf("encode version: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO recipe_versions (recipe_id, content_json, created_at, is_undone) VALUES (?, ?, ?, ?)", r.ID, string(raw), now.UTC(), undone); err != nil {
		return fmt.Errorf("store version: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM recipe_versions WHERE recipe_id = ?1 AND is_undone = ?2 AND id NOT IN
		(SELECT id FROM recipe_versions WHERE recipe_id = ?1 AND is_undone = ?2 ORDER BY id DESC LIMIT ?3)`, r.ID, undone, mostVersions); err != nil {
		return fmt.Errorf("forget old versions: %w", err)
	}
	return nil
}

func (r *Recipes) edit(ctx context.Context, id int64, work effects, change func(*sql.Tx, domain.Recipe) (domain.Recipe, error)) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	before, err := getRecipe(ctx, tx, id)
	if err != nil {
		return err
	}
	if before.IsLocked {
		return errLocked(before)
	}
	after, err := change(tx, before)
	if err != nil {
		return err
	}
	if err := suppose(ctx, tx, after.Ingredients); err != nil {
		return err
	}
	if before.IsDraft && before.Title != after.Title {
		if err := rename(ctx, tx, id, after.Title); err != nil {
			return err
		}
	}
	if err := saveContent(ctx, tx, after); err != nil {
		return err
	}
	if before.IsDraft {
		if err := settle(ctx, tx, id); err != nil {
			return err
		}
	}
	session, err := activeSession(ctx, tx)
	if err != nil {
		return err
	}
	if session != nil && session.RecipeID != id {
		session = nil
	}
	then := work(before, after, session)
	if session != nil {
		if err := follow(ctx, tx, session); err != nil {
			return err
		}
	}
	if before.IsPlanned {
		if err := adjustShopping(ctx, tx, id, then); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func saveContent(ctx context.Context, tx *sql.Tx, r domain.Recipe) error {
	steps, err := json.Marshal(r.Steps)
	if err != nil {
		return fmt.Errorf("encode steps: %w", err)
	}
	if err := mustAffect(tx.ExecContext(ctx, "UPDATE recipes SET title = ?, servings = ?, est_total_sec = ?, steps_json = ? WHERE id = ?",
		r.Title, r.Servings, r.EstTotalSec, string(steps), r.ID)); err != nil {
		return err
	}
	stay := []int64{}
	for _, i := range r.Ingredients {
		stay = append(stay, i.ID)
	}
	if err := deleteOthers(ctx, tx, "DELETE FROM recipe_ingredients WHERE recipe_id = ? AND id NOT IN (SELECT value FROM json_each(?))", r.ID, stay); err != nil {
		return err
	}
	for _, i := range r.Ingredients {
		if err := saveIngredient(ctx, tx, r.ID, i); err != nil {
			return err
		}
	}
	return nil
}

// adjustShopping changes only what is still open for this recipe. What people have bought or taken off the list stays that way.
func adjustShopping(ctx context.Context, tx *sql.Tx, id int64, e RecipeEffects) error {
	const open = "id = (SELECT min(id) FROM shopping_items WHERE recipe_id = ? AND name = ? AND is_bought = 0)"
	for _, name := range e.Drop {
		if _, err := tx.ExecContext(ctx, "DELETE FROM shopping_items WHERE "+open, id, name); err != nil {
			return fmt.Errorf("drop shopping item: %w", err)
		}
	}
	for _, i := range e.Adjust {
		if _, err := tx.ExecContext(ctx, "UPDATE shopping_items SET quantity_text = ? WHERE "+open, i.Quantity, id, i.Name); err != nil {
			return fmt.Errorf("adjust shopping item: %w", err)
		}
	}
	for _, i := range e.Buy {
		i.RecipeID = &id
		if _, err := insertShopping(ctx, tx, i); err != nil {
			return err
		}
	}
	return nil
}

// deleteOthers removes the rows of an owner that are not among those that stay. The query gets the owner and a list of ids.
func deleteOthers(ctx context.Context, tx *sql.Tx, query string, owner int64, stay []int64) error {
	ids, err := json.Marshal(stay)
	if err != nil {
		return fmt.Errorf("encode ids: %w", err)
	}
	if _, err := tx.ExecContext(ctx, query, owner, string(ids)); err != nil {
		return fmt.Errorf("remove what is gone: %w", err)
	}
	return nil
}
