package gemini

import (
	"context"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/journal"
)

const mostPurpose = 80 // characters

// tokens is what an answer has cost.
type tokens struct{ in, thoughts, out int32 }

// question is what the journal knows about a question to one model.
type question struct {
	task, purpose, model string
	asWell               bool // another model was too slow, and is still thinking
}

// note writes a question into the journal, with its answer. It does not have the prompt: that is long, and can have private talk in it.
func (q question) note(ctx context.Context, ask func(*tokens) (any, error)) {
	var used tokens
	began := time.Now()
	answer, err := ask(&used)
	fields := []any{
		"task", q.task, "purpose", q.purpose, "model", q.model, "as_well", q.asWell,
		"ms", time.Since(began).Milliseconds(),
		"nobody_waited", ctx.Err() != nil, // another model was faster, or somebody has hung up
	}
	if used != (tokens{}) {
		fields = append(fields, "in", used.in, "thoughts", used.thoughts, "out", used.out)
	}
	if text, ok := answer.(string); ok {
		answer = journal.JSON(text)
	}
	if err != nil {
		fields, answer = append(fields, "error", brief(err)), nil
	}
	journal.Write(ctx, journal.Asked, append(fields, "answer", answer)...)
}

// purpose is the first sentence of the instructions, which says what a question is about.
func purpose(instructions string) string {
	text := strings.TrimSpace(instructions)
	if end := strings.IndexAny(text, ".:\n"); end > 0 {
		text = text[:end]
	}
	if letters := []rune(text); len(letters) > mostPurpose {
		return string(letters[:mostPurpose]) + "…"
	}
	return text
}
