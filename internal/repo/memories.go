package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/JustCreature/cooky/internal/domain"
)

const memoryColumns = `n.id, n.content_text, coalesce(n.event_date, ''), coalesce(n.photo_path, ''), n.person, n.description,
	(SELECT coalesce(group_concat(iif(p.display_name = '', 'Person ' || substr(p.person, 7), p.display_name), ' & '), '')
		FROM household_profiles p WHERE n.person IN (p.person, 'both'))`

// Memories stores notes about the past and the story of each day.
type Memories struct{ db *sql.DB }

// NewMemories returns a Memories repo.
func NewMemories(db *sql.DB) *Memories { return &Memories{db: db} }

func memoryFields(m *domain.Memory) []any {
	return []any{&m.ID, &m.Text, &m.EventDate, &m.Photo, &m.Person, &m.Description, &m.From}
}

// List returns all memories, the latest events first and those without a date last.
func (r *Memories) List(ctx context.Context) ([]domain.Memory, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.Memory, error) {
		var m domain.Memory
		return m, rows.Scan(memoryFields(&m)...)
	}, "SELECT "+memoryColumns+" FROM memory_notes n ORDER BY n.event_date DESC, n.id DESC")
}

// Save stores a new memory, or changes the one with this id. The fingerprint belongs to a new photo, and the source is what it was imported from;
// both can be empty. It returns false when that source was imported before.
func (r *Memories) Save(ctx context.Context, m domain.Memory, fingerprint []byte, source string) (domain.Memory, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return m, false, fmt.Errorf("save memory: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if source != "" {
		result, err := tx.ExecContext(ctx, "INSERT INTO memory_files (name) VALUES (?) ON CONFLICT DO NOTHING", source)
		if err != nil {
			return m, false, fmt.Errorf("save memory: %w", err)
		}
		if n, err := result.RowsAffected(); n == 0 || err != nil {
			return m, false, err
		}
	}
	if m.ID != 0 {
		err = mustAffect(tx.ExecContext(ctx, "UPDATE memory_notes SET content_text = ?, event_date = nullif(?, ''), person = ? WHERE id = ?", m.Text, m.EventDate, m.Person, m.ID))
	} else {
		err = tx.QueryRowContext(ctx, `INSERT INTO memory_notes (source_type, content_text, event_date, photo_path, person, description)
			VALUES (iif(?3 = '', 'text', 'photo'), ?1, nullif(?2, ''), nullif(?3, ''), ?4, ?5) RETURNING id`,
			m.Text, m.EventDate, m.Photo, m.Person, m.Description).Scan(&m.ID)
	}
	if err == nil && len(fingerprint) > 0 {
		_, err = tx.ExecContext(ctx, "INSERT INTO memory_photos (fingerprint, note_id) VALUES (?, ?)", fingerprint, m.ID)
	}
	if err != nil {
		return m, false, fmt.Errorf("save memory: %w", err)
	}
	return m, true, tx.Commit()
}

// Photos returns what the photos of all memories look like, also of deleted ones.
func (r *Memories) Photos(ctx context.Context) ([]domain.MemoryPhoto, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.MemoryPhoto, error) {
		var p domain.MemoryPhoto
		return p, rows.Scan(&p.MemoryID, &p.Fingerprint)
	}, "SELECT coalesce(note_id, 0), fingerprint FROM memory_photos")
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
