// Package bot lets the household control the kitchen from Telegram. Like the HTTP
// handlers it is only an entry point: the work happens in services.
package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
	"github.com/JustCreature/cooky/internal/telegram"
)

const (
	retryDelay = 5 * time.Second

	help = `Hi! Tell me what you want to cook and I will put the recipe on the kitchen screen:
"I want to cook ramen"

I can also add kitchen tasks:
"Remind me to take out the compost"

Shortcuts: /cook ramen, /task take out the compost`
)

// Bot answers the people on the allowlist and ignores everyone else.
type Bot struct {
	telegram  *telegram.Client
	allowed   []int64
	assistant *service.Assistant
	home      *service.Home
}

// New returns a bot for the given Telegram user ids.
func New(t *telegram.Client, allowed []int64, assistant *service.Assistant, home *service.Home) *Bot {
	return &Bot{telegram: t, allowed: allowed, assistant: assistant, home: home}
}

// Run handles messages until ctx ends, then waits for the replies in progress.
func (b *Bot) Run(ctx context.Context) {
	var replies sync.WaitGroup
	defer replies.Wait()
	var offset int64
	for ctx.Err() == nil {
		updates, err := b.telegram.Updates(ctx, offset)
		if err != nil {
			if ctx.Err() == nil {
				slog.WarnContext(ctx, "telegram polling failed", "err", err)
				pause(ctx, retryDelay)
			}
			continue
		}
		for _, update := range updates {
			offset = update.ID + 1
			if update.Message == nil || !b.accepts(ctx, *update.Message) {
				continue
			}
			// A recipe can take a minute; the other person should not have to wait for it.
			replies.Go(func() { b.answer(ctx, *update.Message) })
		}
	}
}

// Notify sends a message to everyone on the allowlist. It fails only when nobody could be
// reached, so one person blocking the bot does not cause endless retries.
func (b *Bot) Notify(ctx context.Context, text string) error {
	var failures []error
	for _, id := range b.allowed {
		if err := b.telegram.Send(ctx, id, text); err != nil {
			failures = append(failures, err)
		}
	}
	if len(failures) == 0 {
		return nil
	}
	err := errors.Join(failures...)
	if len(failures) == len(b.allowed) {
		return err
	}
	slog.WarnContext(ctx, "some people were not notified", "err", err)
	return nil
}

func (b *Bot) accepts(ctx context.Context, m telegram.Message) bool {
	if m.Chat.Type == "private" && slices.Contains(b.allowed, m.From.ID) {
		return true
	}
	// The id helps to fill in ALLOWED_TELEGRAM_USER_IDS. The text is nobody's business.
	slog.WarnContext(ctx, "ignored a telegram message", "user_id", m.From.ID, "chat_type", m.Chat.Type)
	return false
}

func (b *Bot) answer(ctx context.Context, m telegram.Message) {
	reply, err := b.handle(ctx, m)
	if err != nil {
		slog.ErrorContext(ctx, "telegram message failed", "err", err)
		reply = "Sorry, that did not work. Please try again."
		if errors.Is(err, domain.ErrUnavailable) || errors.Is(err, domain.ErrInvalid) {
			reply = "Sorry, that did not work: " + err.Error()
		}
	}
	b.send(ctx, m.Chat.ID, reply)
}

func (b *Bot) send(ctx context.Context, chatID int64, text string) {
	if err := b.telegram.Send(ctx, chatID, text); err != nil {
		slog.WarnContext(ctx, "telegram reply failed", "err", err)
	}
}

func (b *Bot) handle(ctx context.Context, m telegram.Message) (string, error) {
	intent, err := b.understand(ctx, strings.TrimSpace(m.Text))
	if err != nil {
		return "", err
	}
	switch intent.Kind {
	case domain.IntentTask:
		task, err := b.home.Add(ctx, domain.HomeItem{Type: domain.ItemTask, Title: intent.Text})
		if err != nil {
			return "", err
		}
		return "Added to the kitchen tasks: " + task.Title, nil
	case domain.IntentRecipe:
		b.send(ctx, m.Chat.ID, "Writing the recipe, this can take a minute…")
		recipe, err := b.assistant.CreateRecipe(ctx, intent.Text, "telegram")
		if err != nil {
			return "", err
		}
		return describe(recipe), nil
	default:
		return help, nil
	}
}

// understand handles commands itself and lets Gemini interpret everything else.
func (b *Bot) understand(ctx context.Context, text string) (domain.Intent, error) {
	command, rest, _ := strings.Cut(text, " ")
	rest = strings.TrimSpace(rest)
	switch {
	case command == "/cook" && rest != "":
		return domain.Intent{Kind: domain.IntentRecipe, Text: rest}, nil
	case command == "/task" && rest != "":
		return domain.Intent{Kind: domain.IntentTask, Text: rest}, nil
	case text == "" || strings.HasPrefix(text, "/"):
		return domain.Intent{Kind: domain.IntentOther}, nil
	default:
		return b.assistant.Understand(ctx, text)
	}
}

func describe(r domain.Recipe) string {
	var s strings.Builder
	fmt.Fprintf(&s, "%s is on the kitchen screen (%d servings, about %d min).\n", r.Title, r.Servings, r.EstTotalSec/60)
	if len(r.Ingredients) > 0 {
		s.WriteString("\nShopping list:\n")
	}
	for _, i := range r.Ingredients {
		fmt.Fprintf(&s, "• %s\n", strings.TrimSpace(i.Name+" "+i.Quantity()))
	}
	return strings.TrimSpace(s.String())
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
