package repo

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/JustCreature/cooky/internal/domain"
)

// messagesToKeep of each chat. Older ones are deleted.
const messagesToKeep = 500

// Chats stores conversations with the assistant.
type Chats struct{ db *sql.DB }

// NewChats returns a Chats repo.
func NewChats(db *sql.DB) *Chats { return &Chats{db: db} }

// Add stores messages, all or none.
func (r *Chats) Add(ctx context.Context, chatID int64, messages ...domain.SaidMessage) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, m := range messages {
		if _, err := tx.ExecContext(ctx, "INSERT INTO chat_messages (chat_id, role, text, created_at) VALUES (?, ?, ?, ?)",
			chatID, m.Role, m.Text, m.At.UTC()); err != nil {
			return fmt.Errorf("save message: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM chat_messages WHERE chat_id = ? AND id <=
		(SELECT id FROM chat_messages WHERE chat_id = ? ORDER BY id DESC LIMIT 1 OFFSET ?)`, chatID, chatID, messagesToKeep); err != nil {
		return fmt.Errorf("delete old messages: %w", err)
	}
	return tx.Commit()
}

// Last returns the newest messages of a chat, the oldest of them first.
func (r *Chats) Last(ctx context.Context, chatID int64, count int) ([]domain.SaidMessage, error) {
	messages, err := collect(ctx, r.db, func(rows *sql.Rows) (domain.SaidMessage, error) {
		var m domain.SaidMessage
		return m, rows.Scan(&m.Role, &m.Text, &m.At)
	}, "SELECT role, text, created_at FROM chat_messages WHERE chat_id = ? ORDER BY id DESC LIMIT ?", chatID, count)
	slices.Reverse(messages)
	return messages, err
}
