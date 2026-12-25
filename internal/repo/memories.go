package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/JustCreature/cooky/internal/domain"
)

const memoryColumns = "n.id, n.content_text, coalesce(n.event_date, ''), coalesce(n.photo_path, '')"

// Memories stores notes about the past and the story of each day.
type Memories struct{ db *sql.DB }

// NewMemories returns a Memories repo.
func NewMemories(db *sql.DB) *Memories { return &Memories{db: db} }

func memoryFields(m *domain.Memory) []any { return []any{&m.ID, &m.Text, &m.EventDate, &m.Photo} }

// List returns all memories, the latest events first and those without a date last.
func (r *Memories) List(ctx context.Context) ([]domain.Memory, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.Memory, error) {
		var m domain.Memory
		return m, rows.Scan(memoryFields(&m)...)
	}, "SELECT "+memoryColumns+" FROM memory_notes n ORDER BY n.event_date DESC, n.id DESC")
}

// Create stores a memory and returns it with its id.
func (r *Memories) Create(ctx context.Context, m domain.Memory) (domain.Memory, error) {
	return m, createMemory(ctx, r.db, &m)
}

func createMemory(ctx context.Context, db rowQuerier, m *domain.Memory) error {
	err := db.QueryRowContext(ctx, `INSERT INTO memory_notes (source_type, content_text, event_date, photo_path)
		VALUES (iif(?3 = '', 'text', 'photo'), ?1, nullif(?2, ''), nullif(?3, '')) RETURNING id`, m.Text, m.EventDate, m.Photo).Scan(&m.ID)
	if err != nil {
		return fmt.Errorf("save memory: %w", err)
	}
	return nil
}

// Get returns one memory.
func (r *Memories) Get(ctx context.Context, id int64) (domain.Memory, error) {
	var m domain.Memory
	return m, found(r.db.QueryRowContext(ctx, "SELECT "+memoryColumns+" FROM memory_notes n WHERE n.id = ?", id).Scan(memoryFields(&m)...))
}

// Delete removes a memory together with the days it was shown.
func (r *Memories) Delete(ctx context.Context, id int64) error {
	return mustAffect(r.db.ExecContext(ctx, "DELETE FROM memory_notes WHERE id = ?", id))
}

// Import stores the memory of a file. It returns false when the file was imported before.
func (r *Memories) Import(ctx context.Context, file string, m domain.Memory) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("import memory: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, "INSERT INTO memory_files (name) VALUES (?) ON CONFLICT DO NOTHING", file)
	if err != nil {
		return false, fmt.Errorf("import memory: %w", err)
	}
	if n, err := result.RowsAffected(); n == 0 || err != nil {
		return false, err
	}
	if err := createMemory(ctx, tx, &m); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// Skip remembers a file that cannot become a memory, so that it is not read again.
func (r *Memories) Skip(ctx context.Context, file string) error {
	if _, err := r.db.ExecContext(ctx, "INSERT INTO memory_files (name) VALUES (?) ON CONFLICT DO NOTHING", file); err != nil {
		return fmt.Errorf("skip memory file: %w", err)
	}
	return nil
}

// Imported returns the names of the files that were imported or skipped.
func (r *Memories) Imported(ctx context.Context) ([]string, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (string, error) {
		var name string
		return name, rows.Scan(&name)
	}, "SELECT name FROM memory_files")
}

// OfDay returns the memory that was chosen for a day. Its story is empty until SaveStory.
func (r *Memories) OfDay(ctx context.Context, day string) (domain.DailyMemory, error) {
	var m domain.DailyMemory
	return m, found(r.db.QueryRowContext(ctx, "SELECT "+memoryColumns+`, d.story
		FROM memory_days d JOIN memory_notes n ON n.id = d.note_id WHERE d.day = ?`, day).
		Scan(append(memoryFields(&m.Memory), &m.Story)...))
}

// Pick chooses the memory of a day: an anniversary if there is one, then what was not shown for the longest time.
// It returns ErrNotFound when there are no memories.
func (r *Memories) Pick(ctx context.Context, day string) error {
	return mustAffect(r.db.ExecContext(ctx, `INSERT INTO memory_days (day, note_id) SELECT ?1, n.id FROM memory_notes n
		ORDER BY coalesce(substr(n.event_date, 6) = substr(?1, 6), 0) DESC,
			coalesce((SELECT max(d.day) FROM memory_days d WHERE d.note_id = n.id), ''), random() LIMIT 1`, day))
}

// SaveStory stores the story of a day. It returns ErrNotFound when the memory was deleted meanwhile.
func (r *Memories) SaveStory(ctx context.Context, day string, m domain.DailyMemory) error {
	return mustAffect(r.db.ExecContext(ctx, "UPDATE memory_days SET story = ? WHERE day = ? AND note_id = ?", m.Story, day, m.ID))
}

func found(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read memory: %w", err)
	}
	return nil
}
