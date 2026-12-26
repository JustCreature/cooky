package bot

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
	"github.com/JustCreature/cooky/internal/telegram"
)

// shoppingTime is how long after a purchase photos without a text still show groceries, and how long the bot
// remembers photos that it has asked about.
const shoppingTime = 30 * time.Minute

// purchase is what the bot remembers about the shopping of a chat. It is lost when the app restarts.
type purchase struct {
	until   time.Time          // photos without a text belong to it
	waiting []telegram.Message // photos of which the bot does not know yet what they are
	asked   time.Time
}

func (b *Bot) purchaseOf(chatID int64) purchase {
	return b.changePurchase(chatID, func(*purchase) {})
}

// changePurchase changes what the bot remembers about a chat, without the photos that nobody has explained in time.
func (b *Bot) changePurchase(chatID int64, change func(*purchase)) purchase {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.purchases[chatID]
	if b.now().Sub(p.asked) > shoppingTime {
		p.waiting = nil
	}
	change(&p)
	b.purchases[chatID] = p
	return p
}

// shopped makes the photos of the next half hour groceries.
func (b *Bot) shopped(chatID int64) {
	b.changePurchase(chatID, func(p *purchase) { p.until = b.now().Add(shoppingTime) })
}

// keep stores photos until the person says what they are, together with others that already wait for that.
func (b *Bot) keep(chatID int64, messages []telegram.Message) {
	b.changePurchase(chatID, func(p *purchase) { p.waiting, p.asked = append(p.waiting, messages...), b.now() })
}

// takeWaiting returns the photos that the bot has asked about, once.
func (b *Bot) takeWaiting(chatID int64) []telegram.Message {
	var waiting []telegram.Message
	b.changePurchase(chatID, func(p *purchase) { waiting, p.waiting = p.waiting, nil })
	return waiting
}

const askAboutPhotos = "Are these groceries? Answer “yes” and I put them into the fridge. Send /media to see them on the Media tab instead."

// sortPhotos finds out what photos show: groceries for the fridge, or screenshots for the Media tab.
func (b *Bot) sortPhotos(ctx context.Context, messages []telegram.Message) (string, error) {
	chatID := messages[0].Chat.ID
	command, caption := "", ""
	for _, m := range messages {
		first, rest := splitCommand(m.Caption)
		command, caption = cmp.Or(command, first), cmp.Or(caption, rest)
	}
	link, _ := service.FindLink(caption)
	switch {
	case command == "/fridge":
		return b.putAway(ctx, chatID, messages)
	case link != "" || command == "/media":
		return b.addPictures(ctx, messages)
	case caption == "" && b.now().Before(b.purchaseOf(chatID).until):
		return b.putAway(ctx, chatID, messages)
	case caption == "":
		b.keep(chatID, messages)
		return askAboutPhotos, nil
	}
	history, err := b.operator.History(ctx, chatID)
	if err != nil {
		return "", err
	}
	intent, err := b.assistant.Understand(ctx, caption, history, len(messages))
	if err != nil {
		b.keep(chatID, messages)
		return "", fmt.Errorf("%w. Send /fridge for groceries, or /media for the Media tab, and I use these photos", err)
	}
	switch intent.Kind {
	case domain.IntentShopping:
		return b.updateShopping(ctx, chatID, caption, messages)
	case domain.IntentGroceries:
		return b.putAway(ctx, chatID, messages)
	}
	return b.addPictures(ctx, messages)
}

// updateShopping applies a report about the shopping, and then puts the groceries on the photos into the fridge.
func (b *Bot) updateShopping(ctx context.Context, chatID int64, text string, messages []telegram.Message) (string, error) {
	update, err := b.assistant.UpdateShopping(ctx, text)
	if err != nil {
		b.keep(chatID, messages)
		return "", err
	}
	if len(messages) == 0 {
		if len(update.Bought) == 0 {
			return summary(update), nil
		}
		b.shopped(chatID)
		return summary(update) + "\n\nSend me photos of what you bought, and I add the nutrition.", nil
	}
	report, err := b.putAway(ctx, chatID, messages)
	if err != nil {
		return "", err
	}
	if len(update.Bought)+len(update.Added)+len(update.Stock) == 0 {
		return report, nil
	}
	return summary(update) + "\n\n" + report, nil
}

// putAway puts the groceries on some photos into the fridge.
func (b *Bot) putAway(ctx context.Context, chatID int64, messages []telegram.Message) (string, error) {
	pictures := make([][]byte, 0, len(messages))
	for _, m := range messages {
		picture, err := b.picture(ctx, m.Photo[len(m.Photo)-1])
		if err != nil {
			b.keep(chatID, messages)
			return "", err
		}
		pictures = append(pictures, picture)
	}
	b.shopped(chatID)
	done, err := b.groceries.PutAway(ctx, pictures)
	if errors.Is(err, domain.ErrUnavailable) {
		b.keep(chatID, messages)
		err = fmt.Errorf("%w. Send /fridge to try these photos again", err)
	}
	if err != nil {
		return "", err
	}
	return describeGroceries(done), nil
}

func describeGroceries(done domain.Groceries) string {
	if len(done.Products) == 0 {
		return "I do not recognise any groceries on these photos."
	}
	var s strings.Builder
	s.WriteString("🧺 In the fridge now:\n")
	for _, p := range done.Products {
		if !p.HasNutrition() {
			fmt.Fprintf(&s, "• %s: nutrition not known yet\n", amountOf(p))
			continue
		}
		fmt.Fprintf(&s, "• %s: %.0f kcal, %s\n", amountOf(p), p.Kcal, describeOrigin(p.Origin))
	}
	if len(done.Bought) > 0 {
		s.WriteString("✅ Checked off the list: " + strings.Join(done.Bought, ", ") + "\n")
	}
	s.WriteString("Calories are per 100 g or 100 ml. Is something wrong? Tell me, or tap the product on the Fridge tab.")
	return s.String()
}

// amountOf is a product with how much of it there is now, such as "Milk (1.5 l)".
func amountOf(p domain.Product) string {
	if p.Quantity == nil {
		return p.Name
	}
	return p.Name + " (" + domain.FormatAmount(*p.Quantity, p.DefaultUnit) + ")"
}

func describeOrigin(o domain.Origin) string {
	name := map[string]string{
		domain.SourceManual: "typed in", domain.SourceFacts: "Open Food Facts", domain.SourceLabel: "read from the label",
		domain.SourceEstimate: "estimated", domain.SourceMixed: "several sources",
	}[o.Source]
	if o.Confidence == nil {
		return name
	}
	return fmt.Sprintf("%s, %d%% sure", name, *o.Confidence)
}

// addPictures puts screenshots on the Media tab.
func (b *Bot) addPictures(ctx context.Context, messages []telegram.Message) (string, error) {
	replies := make([]string, 0, len(messages))
	for _, m := range messages {
		_, m.Caption = splitCommand(m.Caption)
		reply, err := b.receive(ctx, m)
		if err != nil {
			return "", err
		}
		replies = append(replies, reply)
	}
	return strings.Join(replies, "\n"), nil
}

func (b *Bot) picture(ctx context.Context, f telegram.File) ([]byte, error) {
	file, err := b.telegram.Download(ctx, f)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	picture, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("read picture: %w", err)
	}
	return picture, nil
}
