package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/JustCreature/cooky/internal/domain"
)

const mediaColumns = `id, platform, url, coalesce(title, ''), coalesce(caption, ''), coalesce(local_video_path, ''),
	coalesce(thumbnail_path, ''), download, sender, created_at, recipe, recipe_error, recipe_id`

// Media stores the videos that were sent to the kitchen.
type Media struct{ db *sql.DB }

// NewMedia returns a Media repo.
func NewMedia(db *sql.DB) *Media { return &Media{db: db} }

func mediaFields(m *domain.MediaDrop) []any {
	return []any{
		&m.ID, &m.Platform, &m.URL, &m.Title, &m.Caption, &m.Video, &m.Thumbnail, &m.Download, &m.Sender, &m.CreatedAt,
		&m.Recipe, &m.RecipeError, &m.RecipeID,
	}
}

// List returns all drops, newest first.
func (r *Media) List(ctx context.Context) ([]domain.MediaDrop, error) {
	return r.list(ctx, "ORDER BY id DESC")
}

// Queued returns the reels that wait for their download, oldest first.
func (r *Media) Queued(ctx context.Context) ([]domain.MediaDrop, error) {
	return r.list(ctx, "WHERE download = 'queued' ORDER BY id")
}

// QueuedRecipes returns the ids of the videos that wait for their recipe, oldest first.
func (r *Media) QueuedRecipes(ctx context.Context) ([]int64, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, rows.Scan(&id)
	}, "SELECT id FROM media_drops WHERE recipe = 'queued' ORDER BY id")
}

// ErrRecipeQueued means that the recipe of a video is already being written.
var ErrRecipeQueued = fmt.Errorf("%w: the recipe is already being written", domain.ErrConflict)

// QueueRecipe puts a video into the queue, unless it is already there.
func (r *Media) QueueRecipe(ctx context.Context, id int64) error {
	err := mustAffect(r.db.ExecContext(ctx, "UPDATE media_drops SET recipe = 'queued', recipe_error = '' WHERE id = ? AND recipe <> 'queued'", id))
	if !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	if _, err := r.Get(ctx, id); err != nil { // deleted a moment ago
		return err
	}
	return ErrRecipeQueued
}

// FinishRecipe saves how writing the recipe went.
func (r *Media) FinishRecipe(ctx context.Context, m domain.MediaDrop) error {
	return mustAffect(r.db.ExecContext(ctx, "UPDATE media_drops SET recipe = ?, recipe_error = ?, recipe_id = ? WHERE id = ?",
		m.Recipe, m.RecipeError, m.RecipeID, m.ID))
}

func (r *Media) list(ctx context.Context, rest string) ([]domain.MediaDrop, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.MediaDrop, error) {
		var m domain.MediaDrop
		return m, rows.Scan(mediaFields(&m)...)
	}, "SELECT "+mediaColumns+" FROM media_drops "+rest)
}

// Get returns one drop.
func (r *Media) Get(ctx context.Context, id int64) (domain.MediaDrop, error) {
	return r.one(ctx, "id = ?", id)
}

// ByURL returns the drop with this address.
func (r *Media) ByURL(ctx context.Context, url string) (domain.MediaDrop, error) {
	return r.one(ctx, "url = ?", url)
}

func (r *Media) one(ctx context.Context, where string, arg any) (domain.MediaDrop, error) {
	var m domain.MediaDrop
	err := r.db.QueryRowContext(ctx, "SELECT "+mediaColumns+" FROM media_drops WHERE "+where, arg).Scan(mediaFields(&m)...)
	if errors.Is(err, sql.ErrNoRows) {
		return m, domain.ErrNotFound
	}
	if err != nil {
		return m, fmt.Errorf("read media: %w", err)
	}
	return m, nil
}

// Create stores a drop and returns its id. A link that is already there is a conflict.
func (r *Media) Create(ctx context.Context, m domain.MediaDrop) (int64, error) {
	var id int64
	err := r.db.QueryRowContext(ctx, `INSERT INTO media_drops
		(platform, url, title, caption, local_video_path, thumbnail_path, download, sender) VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		m.Platform, m.URL, m.Title, m.Caption, m.Video, m.Thumbnail, m.Download, m.Sender).Scan(&id)
	if isUnique(err) {
		return 0, fmt.Errorf("%w: this link was already added", domain.ErrConflict)
	}
	if err != nil {
		return 0, fmt.Errorf("save media: %w", err)
	}
	return id, nil
}

// Update saves everything that a download can change.
func (r *Media) Update(ctx context.Context, m domain.MediaDrop) error {
	return mustAffect(r.db.ExecContext(ctx, `UPDATE media_drops SET title = ?, caption = ?, local_video_path = ?, thumbnail_path = ?, download = ?
		WHERE id = ?`, m.Title, m.Caption, m.Video, m.Thumbnail, m.Download, m.ID))
}

// Delete removes a drop.
func (r *Media) Delete(ctx context.Context, id int64) error {
	return mustAffect(r.db.ExecContext(ctx, "DELETE FROM media_drops WHERE id = ?", id))
}
