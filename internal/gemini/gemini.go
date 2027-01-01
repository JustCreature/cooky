// Package gemini is a small client for the Gemini API. It asks the best model first. When that one is overloaded, slow
// or has no requests left, the next one answers.
package gemini

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"google.golang.org/genai"

	"github.com/JustCreature/cooky/internal/domain"
)

// How much a model thinks before it answers. More is better, and slower.
const (
	Minimal = genai.ThinkingLevelMinimal
	Medium  = genai.ThinkingLevelMedium
)

// Gemini is the connection that all clients share, together with what counts for all of them: the quota belongs to the key.
type Gemini struct {
	Wait time.Duration // added to the time limit of every model

	api  *genai.Client // nil without a key
	live *genai.Client // for conversations by voice

	mu      sync.Mutex
	closed  map[string]time.Time // models without quota, and when they have some again
	slow    map[string]rest      // overloaded models, which are asked last for a while
	refused map[string]bool      // "model level" or "model vocabulary" that the model does not support
	hurry   time.Duration        // the least patience of all kinds of questions: who answers faster than that is fast enough for everybody
}

// Connect prepares the connection. Without a key every question returns domain.ErrUnavailable, so the rest of the app
// works without Gemini. Tests bring their own HTTP client.
func Connect(ctx context.Context, key, baseURL string, client *http.Client) (*Gemini, error) {
	g := &Gemini{closed: map[string]time.Time{}, slow: map[string]rest{}, refused: map[string]bool{}}
	if key == "" {
		return g, nil
	}
	api, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey: key, Backend: genai.BackendGeminiAPI, HTTPClient: client, HTTPOptions: genai.HTTPOptions{BaseURL: baseURL, APIVersion: "v1beta"},
	})
	if err != nil {
		return nil, fmt.Errorf("create gemini client: %w", err)
	}
	g.api = api
	// The SDK takes every address as encrypted that does not say that it belongs to a WebSocket.
	g.live, err = genai.NewClient(ctx, &genai.ClientConfig{
		APIKey: key, Backend: genai.BackendGeminiAPI, HTTPOptions: genai.HTTPOptions{BaseURL: strings.Replace(baseURL, "http", "ws", 1), APIVersion: "v1beta"},
	})
	if err != nil {
		return nil, fmt.Errorf("create gemini client: %w", err)
	}
	return g, nil
}

// Task is a kind of question.
type Task struct {
	Name     string   // for the journal
	Models   []string // the best one first
	Thinking genai.ThinkingLevel
	Patience time.Duration // after this the next model is asked as well, and the first answer counts
	Timeout  time.Duration // of one model
}

// Client asks questions of one kind.
type Client struct {
	shared *Gemini
	task   Task
}

// For returns a client for one kind of question.
func (g *Gemini) For(task Task) *Client {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.hurry == 0 || task.Patience > 0 && task.Patience < g.hurry {
		g.hurry = task.Patience
	}
	return &Client{shared: g, task: task}
}

// MaxAttachment is the size in bytes that fits into a request: 20 MB, minus the growth from base64. Hold takes care of more.
const MaxAttachment = 14 << 20

// Attachment is a picture, a recording or a video that belongs to a question: its data, a file on the disk, or the URL of a YouTube video or of a file that Google
// already has.
type Attachment struct {
	MIME string
	Data []byte
	Path string
	URL  string
}

// JSON asks for an answer that follows the JSON schema and decodes it into out.
func (c *Client) JSON(ctx context.Context, system, prompt string, schema, out any, attachments ...Attachment) error {
	return c.Converse(ctx, system, []domain.ChatMessage{{Role: domain.ChatUser, Text: prompt}}, schema, out, attachments...)
}

// Converse continues a conversation with an answer that follows the JSON schema, and decodes it into out. The attachments
// belong to the first message.
func (c *Client) Converse(ctx context.Context, system string, messages []domain.ChatMessage, schema, out any, attachments ...Attachment) error {
	attachments, forget, err := c.Hold(ctx, attachments)
	if err != nil {
		return err
	}
	defer forget()
	contents := conversation(messages)
	contents[0].Parts = append(attached(attachments), contents[0].Parts...)
	raw, err := first(ctx, c, purpose(system), func(ctx context.Context, model string, used *tokens) (string, error) {
		text, err := c.generate(ctx, model, contents, used, genai.GenerateContentConfig{
			SystemInstruction:  genai.NewContentFromText(system, genai.RoleUser),
			ResponseMIMEType:   "application/json",
			ResponseJsonSchema: schema,
		})
		if err == nil && !json.Valid([]byte(text)) {
			err = errBroken // another model can do better
		}
		return text, err
	})
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(raw), out); err != nil {
		return fmt.Errorf("gemini returned unexpected JSON: %w", err)
	}
	return nil
}

// Chat continues a conversation.
func (c *Client) Chat(ctx context.Context, system string, messages []domain.ChatMessage) (string, error) {
	return first(ctx, c, purpose(system), func(ctx context.Context, model string, used *tokens) (string, error) {
		return c.generate(ctx, model, conversation(messages), used, genai.GenerateContentConfig{
			SystemInstruction: genai.NewContentFromText(system, genai.RoleUser),
		})
	})
}

// Transcribe writes down a recording. It needs models that do nothing else: they take no instructions.
func (c *Client) Transcribe(ctx context.Context, recording Attachment) (string, error) {
	contents := []*genai.Content{genai.NewContentFromParts(attached([]Attachment{recording}), genai.RoleUser)}
	return first(ctx, c, "Write down a recording", func(ctx context.Context, model string, used *tokens) (string, error) {
		return c.generate(ctx, model, contents, used, genai.GenerateContentConfig{})
	})
}

func attached(attachments []Attachment) []*genai.Part {
	parts := make([]*genai.Part, 0, len(attachments)+1)
	for _, a := range attachments {
		part := genai.NewPartFromBytes(a.Data, a.MIME)
		if a.URL != "" {
			part = genai.NewPartFromURI(a.URL, cmp.Or(a.MIME, "video/mp4")) // the video mode needs a type, although YouTube has none
		}
		if a.MIME == "" || strings.HasPrefix(a.MIME, "video/") {
			part.MediaProcessing = genai.MediaProcessingAuto // a long video would not fit into the tokens of a minute
		}
		parts = append(parts, part)
	}
	return parts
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

var (
	errEmpty  = errors.New("empty answer")
	errBroken = errors.New("invalid JSON")
)

func (c *Client) generate(ctx context.Context, model string, contents []*genai.Content, used *tokens, cfg genai.GenerateContentConfig) (string, error) {
	res, err := c.think(ctx, model, contents, cfg)
	if err != nil {
		return "", err
	}
	if u := res.UsageMetadata; u != nil {
		*used = tokens{in: u.PromptTokenCount, thoughts: u.ThoughtsTokenCount, out: u.CandidatesTokenCount}
	}
	text := res.Text()
	if text == "" {
		if res.PromptFeedback != nil && res.PromptFeedback.BlockReason != "" {
			return "", fmt.Errorf("%w: Gemini refuses to answer this", domain.ErrInvalid) // and so do the other models
		}
		return "", errEmpty
	}
	if *used != (tokens{}) {
		slog.InfoContext(ctx, "gemini answered", "model", cmp.Or(res.ModelVersion, model), "in", used.in, "thoughts", used.thoughts, "out", used.out)
	}
	return text, nil
}

// think asks with the level of the task. Every model supports other levels, and says so with an error. A task without a level
// has models that do not think.
func (c *Client) think(ctx context.Context, model string, contents []*genai.Content, cfg genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
	levels := []genai.ThinkingLevel{c.task.Thinking, genai.ThinkingLevelLow}
	if c.task.Thinking == "" {
		levels = nil
	}
	for _, level := range levels {
		if c.shared.refuses(model, string(level)) {
			continue
		}
		cfg.ThinkingConfig = &genai.ThinkingConfig{ThinkingLevel: level}
		res, err := c.shared.api.Models.GenerateContent(ctx, model, contents, &cfg)
		if !aboutThinking(err) {
			return res, err
		}
		c.shared.refuse(model, string(level))
	}
	cfg.ThinkingConfig = nil
	return c.shared.api.Models.GenerateContent(ctx, model, contents, &cfg)
}

func aboutThinking(err error) bool {
	var api genai.APIError
	return errors.As(err, &api) && api.Code == 400 && strings.Contains(strings.ToLower(api.Message), "thinking")
}

func (g *Gemini) refuses(model, what string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.refused[model+" "+what]
}

func (g *Gemini) refuse(model, what string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refused[model+" "+what] = true
}
