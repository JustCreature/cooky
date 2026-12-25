// Package telegram is a minimal client for the Telegram Bot API.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

const (
	pollTime   = 50 * time.Second
	maxMessage = 4096 // characters, a Telegram limit
)

// Update is one incoming event.
type Update struct {
	ID      int64    `json:"update_id"`
	Message *Message `json:"message"`
}

// Message is a chat message. Text is empty for photos, stickers and the like.
type Message struct {
	From User   `json:"from"`
	Chat Chat   `json:"chat"`
	Text string `json:"text"`
}

// User is the sender of a message.
type User struct {
	ID int64 `json:"id"`
}

// Chat is where a message was written.
type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

// Client calls the Bot API.
type Client struct {
	http *http.Client
	base string
}

// New returns a client for the bot that owns the token.
func New(baseURL, token string) *Client {
	return &Client{http: &http.Client{Timeout: pollTime + 15*time.Second}, base: baseURL + "/bot" + token + "/"}
}

// Updates waits for new updates, starting at offset. It returns none when nothing happened for a while.
func (c *Client) Updates(ctx context.Context, offset int64) ([]Update, error) {
	var updates []Update
	err := c.call(ctx, "getUpdates", map[string]any{
		"offset": offset, "timeout": int(pollTime / time.Second), "allowed_updates": []string{"message"},
	}, &updates)
	return updates, err
}

// Send writes a plain text message.
func (c *Client) Send(ctx context.Context, chatID int64, text string) error {
	if runes := []rune(text); len(runes) > maxMessage {
		text = string(runes[:maxMessage-1]) + "…"
	}
	return c.call(ctx, "sendMessage", map[string]any{"chat_id": chatID, "text": text}, nil)
}

func (c *Client) call(ctx context.Context, method string, params, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("telegram: invalid API address")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		// url.Error prints the address, which contains the bot token.
		var withURL *url.Error
		if errors.As(err, &withURL) {
			err = withURL.Err
		}
		return fmt.Errorf("telegram %s: %w", method, err)
	}
	defer func() { _ = res.Body.Close() }()
	var answer struct {
		OK          bool            `json:"ok"`
		Description string          `json:"description"`
		Result      json.RawMessage `json:"result"`
	}
	if err := json.NewDecoder(res.Body).Decode(&answer); err != nil {
		return fmt.Errorf("telegram %s: %s: %w", method, res.Status, err)
	}
	if !answer.OK {
		return fmt.Errorf("telegram %s: %s", method, answer.Description)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(answer.Result, out)
}
