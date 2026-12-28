package repo

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/JustCreature/cooky/internal/domain"
)

// Settings stores the choices of the household.
type Settings struct{ db *sql.DB }

// NewSettings returns a Settings repo.
func NewSettings(db *sql.DB) *Settings { return &Settings{db: db} }

// Get returns the settings.
func (r *Settings) Get(ctx context.Context) (domain.Settings, error) {
	var s domain.Settings
	if err := r.db.QueryRowContext(ctx, "SELECT language, assistant_name FROM settings").Scan(&s.Language, &s.Assistant); err != nil {
		return s, fmt.Errorf("read settings: %w", err)
	}
	return s, nil
}

// Set replaces the settings. The assistant always has a name.
func (r *Settings) Set(ctx context.Context, s domain.Settings) error {
	return mustAffect(r.db.ExecContext(ctx, "UPDATE settings SET language = ?, assistant_name = coalesce(nullif(?, ''), assistant_name)", s.Language, s.Assistant))
}
