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
		raw, err := json.Marshal(content{before.Title, before.Servings, before.EstTotalSec, before.Steps, before.Ingredients})
		if err != nil {
			return after, fmt.Errorf("encode version: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO recipe_versions (recipe_id, content_json, created_at) VALUES (?, ?, ?)", id, string(raw), now.UTC()); err != nil {
			return after, fmt.Errorf("store version: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM recipe_versions WHERE recipe_id = ? AND id NOT IN
			(SELECT id FROM recipe_versions WHERE recipe_id = ? ORDER BY id DESC LIMIT ?)`, id, id, mostVersions); err != nil {
			return after, fmt.Errorf("forget old versions: %w", err)
		}
		return after, nil
	})
}

// Undo takes the last change back.
func (r *Recipes) Undo(ctx context.Context, id int64, work effects) error {
	return r.edit(ctx, id, work, func(tx *sql.Tx, now domain.Recipe) (domain.Recipe, error) {
		var raw string
		err := tx.QueryRowContext(ctx, `DELETE FROM recipe_versions WHERE id = (SELECT max(id) FROM recipe_versions WHERE recipe_id = ?)
			RETURNING content_json`, id).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return now, fmt.Errorf("%w: nobody has changed %s", domain.ErrConflict, now.Title)
		}
		if err != nil {
			return now, fmt.Errorf("read version: %w", err)
		}
		var c content
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return now, fmt.Errorf("read version: %w", err)
		}
		if now.IsDraft {
			c.Title = now.Title // the app changes that by itself, and nobody wants to take that back
		}
		now.Title, now.Servings, now.EstTotalSec, now.Steps, now.Ingredients = c.Title, c.Servings, c.EstTotalSec, c.Steps, c.Ingredients
		return now, nil
	})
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
