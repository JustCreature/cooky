package repo

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/JustCreature/cooky/internal/domain"
)

// Feedback stores what people say about the app.
type Feedback struct{ db *sql.DB }

// NewFeedback returns a Feedback repo.
func NewFeedback(db *sql.DB) *Feedback { return &Feedback{db: db} }

// Add stores feedback.
func (r *Feedback) Add(ctx context.Context, f domain.Feedback) error {
	if _, err := r.db.ExecContext(ctx, "INSERT INTO feedback (text, source, sender, page, created_at) VALUES (?, ?, ?, ?, ?)",
		f.Text, f.Source, f.Sender, f.Page, f.At.UTC()); err != nil {
		return fmt.Errorf("save feedback: %w", err)
	}
	return nil
}
