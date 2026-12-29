package bot

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/telegram"
)

// setName stores what the app calls the sender. Without a name, it is the one from Telegram.
func (b *Bot) setName(ctx context.Context, m telegram.Message, name string) (string, error) {
	person := b.person(m.From.ID)
	if person == "" {
		return "", fmt.Errorf("%w: the food diary is for the first two people in ALLOWED_TELEGRAM_USER_IDS", domain.ErrInvalid)
	}
	name, err := b.household.CheckName(ctx, person, cmp.Or(strings.TrimSpace(name), m.From.FirstName))
	if err != nil {
		return "", err
	}
	if name == "" { // storing it would forget the name from before
		return "", fmt.Errorf("%w: send your name with it, for example /name Sam", domain.ErrInvalid)
	}
	if err := b.household.SetName(ctx, person, name); err != nil {
		return "", err
	}
	return "Nice to meet you, " + name + ".", nil
}

// nameQuestion asks somebody once for their name, below the reply to a message. It does not come between a question of the bot and
// its answer, or between a command and what belongs to it.
func (b *Bot) nameQuestion(ctx context.Context, m telegram.Message, reply string) string {
	command, _ := splitCommand(m.Caption + m.Text)
	person := b.person(m.From.ID)
	if person == "" || command != "" && command != "/start" || strings.HasSuffix(strings.TrimSpace(reply), "?") {
		return ""
	}
	ask, err := b.household.AskName(ctx, person)
	if err != nil {
		slog.WarnContext(ctx, "could not look up the name", "err", err)
	}
	if !ask {
		return ""
	}
	name, err := b.household.CheckName(ctx, person, m.From.FirstName)
	if err != nil || name == "" { // the other person has it, for example
		return "\n\nBy the way, what should the app call you?"
	}
	b.change(m.Chat.ID, func(s *shared) { s.naming = true })
	return fmt.Sprintf("\n\nBy the way, should the app call you “%s”, as in Telegram? Say yes, or tell me another name.", name)
}

var yes = []string{"yes", "yeah", "yep", "ok", "okay", "sure", "ja", "klar", "да", "ага", "так", "sí", "si", "oui", "sì", "tak", "evet"}

func agrees(text string) bool {
	return slices.Contains(yes, strings.ToLower(strings.Trim(text, " .!👍"))) || strings.TrimSpace(text) == "👍"
}
