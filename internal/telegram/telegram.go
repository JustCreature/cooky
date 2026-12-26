// Package telegram is a minimal client for the Telegram Bot API.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

const (
	pollTime   = 50 * time.Second
	maxMessage = 4096 // characters, a Telegram limit

	// MaxFile is the largest file in bytes that Telegram gives to bots.
	MaxFile = 20 << 20
)

var errTooLarge = fmt.Errorf("%w: Telegram bots can only receive files up to 20 MB", domain.ErrInvalid)

// Update is one incoming event.
type Update struct {
	ID      int64    `json:"update_id"`
	Message *Message `json:"message"`
}

// Message is a chat message. Photos and videos have a caption instead of a text.
type Message struct {
	From    User   `json:"from"`
	Chat    Chat   `json:"chat"`
	Text    string `json:"text"`
	Caption string `json:"caption"`
	Album   string `json:"media_group_id"` // the same for all photos that were sent together
	Photo   []File `json:"photo"`          // the same photo in several sizes, the largest one last
	Video   *Video `json:"video"`
	Voice   *Voice `json:"voice"` // recorded in the chat
}

// Voice is a voice message.
type Voice struct {
	File
	MIME string `json:"mime_type"`
}

// File is something that can be downloaded.
type File struct {
	ID   string `json:"file_id"`
	Size int64  `json:"file_size"`
}

// Video is a video message.
type Video struct {
	File
	MIME      string `json:"mime_type"`
	Thumbnail *File  `json:"thumbnail"`
}

// User is the sender of a message.
type User struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
}

// Chat is where a message was written.
type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

// Client calls the Bot API.
type Client struct {
	http  *http.Client
	base  string
	files string
}

// New returns a client for the bot that owns the token.
func New(baseURL, token string) *Client {
	return &Client{
		http: &http.Client{Timeout: pollTime + 15*time.Second},
		base: baseURL + "/bot" + token + "/", files: baseURL + "/file/bot" + token + "/",
	}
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

// Download opens a file. The caller closes it. Reading fails when the file turns out to be larger than MaxFile.
func (c *Client) Download(ctx context.Context, file File) (io.ReadCloser, error) {
	if file.Size > MaxFile {
		return nil, errTooLarge
	}
	var found struct {
		Path string `json:"file_path"`
	}
	if err := c.call(ctx, "getFile", map[string]any{"file_id": file.ID}, &found); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.files+found.Path, nil)
	if err != nil {
		return nil, errors.New("telegram: invalid file address")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("telegram file: %w", withoutURL(err))
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		return nil, fmt.Errorf("telegram file: %s", res.Status)
	}
	return &limitedFile{ReadCloser: res.Body, left: MaxFile}, nil
}

// limitedFile fails where io.LimitReader would end, so that nobody mistakes a part for the whole file.
type limitedFile struct {
	io.ReadCloser
	left int64
}

func (f *limitedFile) Read(p []byte) (int, error) {
	n, err := f.ReadCloser.Read(p)
	if f.left -= int64(n); f.left < 0 {
		return n, errTooLarge
	}
	return n, err
}

// withoutURL removes the address from an error, because it contains the bot token.
func withoutURL(err error) error {
	var withURL *url.Error
	if errors.As(err, &withURL) {
		return withURL.Err
	}
	return err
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
		return fmt.Errorf("telegram %s: %w", method, withoutURL(err))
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
