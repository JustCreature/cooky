// Package gemini is a small client for the Gemini API. When a model is overloaded or
// over its quota, it tries the next one.
package gemini

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"google.golang.org/genai"

	"github.com/JustCreature/cooky/internal/domain"
)

// Client talks to Gemini.
type Client struct {
	api     *genai.Client
	models  []string
	timeout time.Duration
}

// New returns a client that tries the models in order and gives each one the timeout.
// Without a key every call returns domain.ErrUnavailable, so the rest of the app works without Gemini.
func New(ctx context.Context, key, baseURL string, models []string, timeout time.Duration) (*Client, error) {
	if key == "" {
		return &Client{}, nil
	}
	api, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey: key, Backend: genai.BackendGeminiAPI, HTTPOptions: genai.HTTPOptions{BaseURL: baseURL},
	})
	if err != nil {
		return nil, fmt.Errorf("create gemini client: %w", err)
	}
	return &Client{api: api, models: models, timeout: timeout}, nil
}

// MaxAttachment is the size in bytes that fits into a request: 20 MB, minus the growth from base64.
const MaxAttachment = 14 << 20

// Attachment is a picture or video that belongs to a question: either its data or the URL of a YouTube video.
type Attachment struct {
	MIME string
	Data []byte
	URL  string
}

// JSON asks for an answer that follows the JSON schema and decodes it into out.
func (c *Client) JSON(ctx context.Context, system, prompt string, schema, out any, attachments ...Attachment) error {
	parts := make([]*genai.Part, 0, len(attachments)+1)
	for _, a := range attachments {
		if a.URL != "" {
			parts = append(parts, &genai.Part{FileData: &genai.FileData{FileURI: a.URL}})
			continue
		}
		parts = append(parts, genai.NewPartFromBytes(a.Data, a.MIME))
	}
	parts = append(parts, genai.NewPartFromText(prompt))
	text, err := c.generate(ctx, []*genai.Content{genai.NewContentFromParts(parts, genai.RoleUser)}, &genai.GenerateContentConfig{
		SystemInstruction:  genai.NewContentFromText(system, genai.RoleUser),
		ResponseMIMEType:   "application/json",
		ResponseJsonSchema: schema,
	})
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(text), out); err != nil {
		return fmt.Errorf("gemini returned invalid JSON: %w", err)
	}
	return nil
}

// Chat continues a conversation.
func (c *Client) Chat(ctx context.Context, system string, messages []domain.ChatMessage) (string, error) {
	contents := make([]*genai.Content, 0, len(messages))
	for _, m := range messages {
		role := genai.Role(genai.RoleUser)
		if m.Role == domain.ChatAssistant {
			role = genai.RoleModel
		}
		contents = append(contents, genai.NewContentFromText(m.Text, role))
	}
	return c.generate(ctx, contents, &genai.GenerateContentConfig{
		SystemInstruction: genai.NewContentFromText(system, genai.RoleUser),
	})
}

func (c *Client) generate(ctx context.Context, contents []*genai.Content, cfg *genai.GenerateContentConfig) (string, error) {
	if c.api == nil {
		return "", fmt.Errorf("%w: GEMINI_API_KEY is not set", domain.ErrUnavailable)
	}
	for _, model := range c.models {
		text, err := c.try(ctx, model, contents, cfg)
		if err == nil {
			return text, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		slog.WarnContext(ctx, "gemini model failed", "model", model, "err", err)
		if !worthRetrying(err) {
			return "", err
		}
	}
	return "", fmt.Errorf("%w: Gemini is overloaded, please try again in a minute", domain.ErrUnavailable)
}

func (c *Client) try(ctx context.Context, model string, contents []*genai.Content, cfg *genai.GenerateContentConfig) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	res, err := c.api.Models.GenerateContent(ctx, model, contents, cfg)
	if err != nil {
		return "", err
	}
	text := res.Text()
	if text == "" {
		if res.PromptFeedback != nil && res.PromptFeedback.BlockReason != "" {
			return "", fmt.Errorf("%w: Gemini refuses to answer this", domain.ErrInvalid) // and so do the other models
		}
		return "", errEmpty
	}
	return text, nil
}

var errEmpty = errors.New("empty answer")

// worthRetrying reports whether another model may succeed: overload, quota, a retired model or a timeout.
func worthRetrying(err error) bool {
	var api genai.APIError
	if errors.As(err, &api) {
		return api.Code == 404 || api.Code == 429 || api.Code >= 500
	}
	return errors.Is(err, errEmpty) || errors.Is(err, context.DeadlineExceeded)
}
