package repo

import (
	"context"
	"database/sql"
	"fmt"
	"time"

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

// List returns all feedback, the newest first.
func (r *Feedback) List(ctx context.Context) ([]domain.Feedback, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.Feedback, error) {
		var f domain.Feedback
		return f, rows.Scan(&f.ID, &f.Text, &f.Source, &f.Sender, &f.Page, &f.At, &f.AddressedAt, &f.PullRequest)
	}, "SELECT id, text, source, sender, page, created_at, addressed_at, pr_url FROM feedback ORDER BY id DESC")
}

// Address stores when somebody has done something about feedback, and where. Without a time, it is open again.
func (r *Feedback) Address(ctx context.Context, id int64, at *time.Time, pullRequest string) error {
	return mustAffect(r.db.ExecContext(ctx, "UPDATE feedback SET addressed_at = ?, pr_url = ? WHERE id = ?", at, pullRequest, id))
}
