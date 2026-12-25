// Package bot lets the household control the kitchen from Telegram. Like the HTTP
// handlers it is only an entry point: the work happens in services.
package bot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
	"github.com/JustCreature/cooky/internal/telegram"
)

const (
	retryDelay = 5 * time.Second
	maxReplies = 4 // at a time, because Gemini rejects bursts

	help = `Hi! Tell me what you want to cook and I will put the recipe on the kitchen screen:
"I want to cook ramen"

I can also add kitchen tasks:
"Remind me to take out the compost"

And I keep the shopping list and the fridge up to date:
"Bought everything except lemon", "We are out of milk", "What do we need?"

Out of ideas? "What can we cook in under 20 min with what we have?"

Send me YouTube links, Instagram reels or videos, and they play on the kitchen screen.

Shortcuts: /cook ramen, /task take out the compost, /list`
)

// Bot answers the people on the allowlist and ignores everyone else.
type Bot struct {
	telegram  *telegram.Client
	allowed   []int64
	assistant *service.Assistant
	home      *service.Home
	fridge    *service.Fridge
	recipes   *service.Recipes
	media     *service.Media
}

// New returns a bot for the given Telegram user ids.
func New(t *telegram.Client, allowed []int64, assistant *service.Assistant, home *service.Home, fridge *service.Fridge, recipes *service.Recipes, media *service.Media) *Bot {
	return &Bot{telegram: t, allowed: allowed, assistant: assistant, home: home, fridge: fridge, recipes: recipes, media: media}
}

// Run handles messages until ctx ends, then waits for the replies in progress.
func (b *Bot) Run(ctx context.Context) {
	var replies sync.WaitGroup
	defer replies.Wait()
	slots := make(chan struct{}, maxReplies)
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
			// After an outage many messages arrive at once, and all but a few wait here for their turn.
			replies.Go(func() {
				select {
				case slots <- struct{}{}:
					defer func() { <-slots }()
					b.answer(ctx, *update.Message)
				case <-ctx.Done():
				}
			})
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
	if m.Video != nil || len(m.Photo) > 0 {
		return b.receive(ctx, m)
	}
	if link, rest := service.FindLink(m.Text); link != "" {
		drop, err := b.media.AddLink(ctx, link, rest, m.From.FirstName)
		if err != nil {
			return "", err
		}
		return drop.Title + " is on the Media tab.", nil
	}
	intent, err := b.understand(ctx, m.Text)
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
		list, err := b.fridge.ShoppingList(ctx)
		if err != nil {
			return "", err
		}
		return describe(recipe, list), nil
	case domain.IntentShopping:
		update, err := b.assistant.UpdateShopping(ctx, m.Text)
		if err != nil {
			return "", err
		}
		return summary(update), nil
	case domain.IntentList:
		return b.shoppingList(ctx)
	case domain.IntentIdeas:
		return b.ideas(ctx, intent)
	default:
		return help, nil
	}
}

// receive saves a video, or a screenshot with the caption of a reel.
func (b *Bot) receive(ctx context.Context, m telegram.Message) (string, error) {
	var picture []byte
	var video io.Reader
	thumbnail := telegram.File{}
	if m.Video != nil {
		if m.Video.MIME != "" && m.Video.MIME != "video/mp4" {
			return "", fmt.Errorf("%w: please send the video as MP4", domain.ErrInvalid)
		}
		file, err := b.telegram.Download(ctx, m.Video.File)
		if err != nil {
			return "", err
		}
		defer func() { _ = file.Close() }()
		video = io.LimitReader(file, telegram.MaxFile)
		if m.Video.Thumbnail != nil {
			thumbnail = *m.Video.Thumbnail
		}
	} else {
		thumbnail = m.Photo[len(m.Photo)-1]
	}
	if thumbnail.ID != "" {
		file, err := b.telegram.Download(ctx, thumbnail)
		if err != nil {
			return "", err
		}
		defer func() { _ = file.Close() }()
		if picture, err = io.ReadAll(io.LimitReader(file, telegram.MaxFile)); err != nil {
			return "", fmt.Errorf("read picture: %w", err)
		}
	}
	drop, err := b.media.AddFile(ctx, video, picture, m.Caption, m.From.FirstName)
	if err != nil {
		return "", err
	}
	return drop.Title + " is on the Media tab.", nil
}

func (b *Bot) ideas(ctx context.Context, want domain.Intent) (string, error) {
	recipes, err := b.recipes.Ideas(ctx, want.MaxMinutes, want.FromFridge)
	if err != nil {
		return "", err
	}
	if len(recipes) == 0 {
		return "None of our recipes fits. Tell me what you feel like and I will write a new one.", nil
	}
	var s strings.Builder
	s.WriteString("You could cook:\n")
	for _, r := range recipes[:min(len(recipes), 10)] {
		s.WriteString("• " + r.Title)
		if minutes := (r.EstTotalSec + 30) / 60; minutes > 0 { // recipes entered by hand may have no estimate
			fmt.Fprintf(&s, ", %d min", minutes)
		}
		if r.FromFridge {
			s.WriteString(" (everything is at home)")
		}
		s.WriteString("\n")
	}
	return strings.TrimSpace(s.String()), nil
}

func (b *Bot) shoppingList(ctx context.Context) (string, error) {
	items, err := b.fridge.ShoppingList(ctx)
	if err != nil {
		return "", err
	}
	var s strings.Builder
	for _, i := range items {
		if !i.IsBought {
			fmt.Fprintf(&s, "• %s\n", strings.TrimSpace(i.Name+" "+i.Quantity))
		}
	}
	if s.Len() == 0 {
		return "The shopping list is empty.", nil
	}
	return "Shopping list:\n" + strings.TrimSpace(s.String()), nil
}

func summary(u domain.ShoppingUpdate) string {
	var lines []string
	add := func(label string, names []string) {
		if len(names) > 0 {
			lines = append(lines, label+strings.Join(names, ", "))
		}
	}
	add("✅ Bought: ", u.Bought)
	add("🛒 Added to the list: ", u.Added)
	add("📉 Fridge: ", u.Stock)
	if len(lines) == 0 {
		return "I did not find anything to change. /list shows what is on the shopping list."
	}
	add("Still needed: ", u.Left)
	return strings.Join(lines, "\n")
}

// understand handles commands itself and lets Gemini interpret everything else.
func (b *Bot) understand(ctx context.Context, text string) (domain.Intent, error) {
	command, rest := splitCommand(text)
	switch {
	case command == "/cook" && rest != "":
		return domain.Intent{Kind: domain.IntentRecipe, Text: rest}, nil
	case command == "/task" && rest != "":
		return domain.Intent{Kind: domain.IntentTask, Text: rest}, nil
	case command == "/list":
		return domain.Intent{Kind: domain.IntentList}, nil
	case command != "" || rest == "":
		return domain.Intent{Kind: domain.IntentOther}, nil
	default:
		return b.assistant.Understand(ctx, rest)
	}
}

// splitCommand separates a command such as "/cook" or "/cook@OurBot" from the text after it.
// Without a command it returns only the text.
func splitCommand(text string) (command, rest string) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "/") {
		return "", text
	}
	command = text
	if end := strings.IndexFunc(text, unicode.IsSpace); end >= 0 {
		command, rest = text[:end], strings.TrimSpace(text[end:])
	}
	command, _, _ = strings.Cut(command, "@")
	return strings.ToLower(command), rest
}

func describe(r domain.Recipe, list []domain.ShoppingItem) string {
	var s strings.Builder
	fmt.Fprintf(&s, "%s is on the kitchen screen (%d servings, about %d min).\n", r.Title, r.Servings, r.EstTotalSec/60)
	missing := 0
	for _, i := range list {
		if i.RecipeID == nil || *i.RecipeID != r.ID || i.IsBought {
			continue
		}
		if missing++; missing == 1 {
			s.WriteString("\nShopping list:\n")
		}
		fmt.Fprintf(&s, "• %s\n", strings.TrimSpace(i.Name+" "+i.Quantity))
	}
	if missing == 0 {
		s.WriteString("\nEverything you need is in the kitchen.")
	}
	return strings.TrimSpace(s.String())
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
