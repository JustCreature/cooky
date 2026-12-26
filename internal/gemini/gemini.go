// Package gemini is a small client for the Gemini API. When a model is overloaded or
// over its quota, it tries the next one.
package gemini

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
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
	return decode(text, out)
}

// Converse continues a conversation with an answer that follows the JSON schema, and decodes it into out.
func (c *Client) Converse(ctx context.Context, system string, messages []domain.ChatMessage, schema, out any) error {
	text, err := c.generate(ctx, conversation(messages), &genai.GenerateContentConfig{
		SystemInstruction:  genai.NewContentFromText(system, genai.RoleUser),
		ResponseMIMEType:   "application/json",
		ResponseJsonSchema: schema,
	})
	if err != nil {
		return err
	}
	return decode(text, out)
}

// Chat continues a conversation.
func (c *Client) Chat(ctx context.Context, system string, messages []domain.ChatMessage) (string, error) {
	return c.generate(ctx, conversation(messages), &genai.GenerateContentConfig{
		SystemInstruction: genai.NewContentFromText(system, genai.RoleUser),
	})
}

func conversation(messages []domain.ChatMessage) []*genai.Content {
	contents := make([]*genai.Content, 0, len(messages))
	for _, m := range messages {
		role := genai.Role(genai.RoleUser)
		if m.Role == domain.ChatAssistant {
			role = genai.RoleModel
		}
		contents = append(contents, genai.NewContentFromText(m.Text, role))
	}
	return contents
}

func decode(text string, out any) error {
	if err := json.Unmarshal([]byte(text), out); err != nil {
		return fmt.Errorf("gemini returned invalid JSON: %w", err)
	}
	return nil
}

func (c *Client) generate(ctx context.Context, contents []*genai.Content, cfg *genai.GenerateContentConfig) (string, error) {
	if c.api == nil {
		return "", fmt.Errorf("%w: GEMINI_API_KEY is not set", domain.ErrUnavailable)
	}
	type later struct {
		model string
		ready time.Time
	}
	var busy []later // models that are worth a second try
	for _, model := range c.models {
		text, delay, err := c.ask(ctx, model, contents, cfg)
		if err == nil || !worthRetrying(err) || ctx.Err() != nil {
			return text, cmp.Or(ctx.Err(), err)
		}
		if delay > 0 && delay <= longestWait {
			busy = append(busy, later{model, time.Now().Add(delay)})
		}
	}
	// Each one again when it is ready, and the first one that is ready first.
	slices.SortStableFunc(busy, func(a, b later) int { return a.ready.Compare(b.ready) })
	for _, next := range busy {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Until(next.ready)):
		}
		text, _, err := c.ask(ctx, next.model, contents, cfg)
		if err == nil || !worthRetrying(err) || ctx.Err() != nil {
			return text, cmp.Or(ctx.Err(), err)
		}
	}
	return "", fmt.Errorf("%w: Gemini is overloaded, please try again in a minute", domain.ErrUnavailable)
}

// ask is try with a log entry, and says when the model may answer after all.
func (c *Client) ask(ctx context.Context, model string, contents []*genai.Content, cfg *genai.GenerateContentConfig) (string, time.Duration, error) {
	text, err := c.try(ctx, model, contents, cfg)
	if err == nil || ctx.Err() != nil {
		return text, 0, err
	}
	slog.WarnContext(ctx, "gemini model failed", "model", model, "err", err)
	return "", retryDelay(err), err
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

// longestWait is how long it is better to wait than to give up.
const longestWait = 25 * time.Second

// retryDelay is when a model may answer after all, or 0. A free key allows only a few requests per minute and says
// how long to wait. A sudden high demand is often over after a moment.
func retryDelay(err error) time.Duration {
	var api genai.APIError
	if !errors.As(err, &api) {
		return 0
	}
	if api.Code == 503 {
		return time.Second
	}
	for _, detail := range api.Details {
		text, _ := detail["retryDelay"].(string)
		if delay, err := time.ParseDuration(text); err == nil {
			return delay
		}
	}
	return 0
}

// worthRetrying reports whether another model may succeed: overload, quota, a retired model or a timeout.
func worthRetrying(err error) bool {
	var api genai.APIError
	if errors.As(err, &api) {
		return api.Code == 404 || api.Code == 429 || api.Code >= 500
	}
	return errors.Is(err, errEmpty) || errors.Is(err, context.DeadlineExceeded)
}
