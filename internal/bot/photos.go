package bot

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
	"github.com/JustCreature/cooky/internal/telegram"
)

// keepTime is how long after a purchase photos without a text still show groceries, and how long the bot remembers photos and
// videos.
const keepTime = 30 * time.Minute

// mostFiles is how many photos and videos the assistant looks at together.
const mostFiles = 10

// shared is what the bot remembers about a chat. It is lost when the app restarts.
type shared struct {
	shopping time.Time // until then, photos without a text show what was bought
	files    []*chatFile
	naming   bool // the last message of the bot asks for a name
}

// chatFile is a message with a photo or a video.
type chatFile struct {
	telegram.Message
	at   time.Time
	done bool // it did what the person wanted. Until then, it is not clear what it is for
}

// change changes what the bot remembers about a chat, without the files that are too old.
func (b *Bot) change(chatID int64, change func(*shared)) shared {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.chats[chatID]
	s.files = slices.DeleteFunc(slices.Clone(s.files), func(f *chatFile) bool { return b.now().Sub(f.at) > keepTime })
	change(&s)
	b.chats[chatID] = s
	return s
}

// keep remembers new files. They stay open until something has been done with them.
func (b *Bot) keep(chatID int64, messages []telegram.Message) []*chatFile {
	files := make([]*chatFile, len(messages))
	for i, m := range messages {
		files[i] = &chatFile{Message: m, at: b.now()}
	}
	b.change(chatID, func(s *shared) { s.files = append(s.files, files...) })
	return files
}

// open returns the files of a chat of which nobody has said yet what they are for.
func (b *Bot) open(chatID int64) []*chatFile {
	var open []*chatFile
	b.change(chatID, func(s *shared) {
		for _, f := range s.files {
			if !f.done {
				open = append(open, f)
			}
		}
	})
	return open
}

// onlyPhotos leaves out the videos, because groceries are read only from photos.
func onlyPhotos(files []*chatFile) []*chatFile {
	return slices.DeleteFunc(slices.Clone(files), func(f *chatFile) bool { return f.Video != nil })
}

// settle remembers that files have done what the person wanted.
func (b *Bot) settle(files []*chatFile) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, f := range files {
		f.done = true
	}
}

// shopped makes the photos of the next half hour groceries, unless the conversation turns to something else.
func (b *Bot) shopped(chatID int64) {
	b.change(chatID, func(s *shared) { s.shopping = b.now().Add(keepTime) })
}

const onlyLinks = "Only links go to the Media tab: send me the link of a YouTube video or an Instagram reel. " +
	"Photos and videos I look at myself, so tell me what to do with them."

// sortFiles finds out what photos and videos are for. Purchases go into the fridge, a recipe can come from what they show, and
// for everything else the assistant looks at them.
func (b *Bot) sortFiles(ctx context.Context, t *turn) (string, error) {
	chatID := t.message.Chat.ID
	files := b.keep(chatID, t.photos.messages)
	command, caption, video := "", "", false
	for _, f := range files {
		first, rest := splitCommand(f.Caption)
		command, caption, video = cmp.Or(command, first), cmp.Or(caption, rest), video || f.Video != nil
	}
	link, _ := service.FindLink(caption)
	switch {
	case command == "/fridge":
		return b.putAway(ctx, chatID, "", files, nil)
	case command == "/media" && link == "":
		return onlyLinks, nil
	case command == "/cook":
		return b.cook(ctx, t, caption, files)
	case command != "" && command != "/media":
		return b.ask(ctx, t.message, command+" "+caption, files)
	case link != "":
		b.settle(files)
		return b.addLink(ctx, t.message, caption)
	case caption == "" && !video && b.now().Before(b.change(chatID, func(*shared) {}).shopping):
		return b.putAway(ctx, chatID, "", files, nil)
	}
	history, err := b.operator.History(ctx, chatID)
	if err != nil {
		return "", err
	}
	intent, err := b.assistant.Understand(ctx, caption, history, len(files))
	if err != nil {
		return "", fmt.Errorf("%w. Then tell me again what to do with these photos, or send /fridge for groceries", err)
	}
	switch intent.Kind {
	case domain.IntentShopping:
		return b.updateShopping(ctx, chatID, caption, files)
	case domain.IntentGroceries:
		return b.putAway(ctx, chatID, "", files, nil)
	case domain.IntentRecipe:
		return b.cook(ctx, t, cmp.Or(intent.Text, caption), files)
	}
	return b.ask(ctx, t.message, caption, files)
}

// ask lets the assistant answer. It sees the files of the message, and can look at the ones before it.
func (b *Bot) ask(ctx context.Context, m telegram.Message, text string, files []*chatFile) (string, error) {
	known := b.change(m.Chat.ID, func(s *shared) { s.shopping = time.Time{} }).files // photos that come now belong to this conversation
	earlier := slices.DeleteFunc(slices.Clone(known), func(f *chatFile) bool { return slices.Contains(files, f) })
	attached, err := b.download(ctx, files)
	if err != nil {
		return "", err
	}
	seen := files
	answer, err := b.operator.Reply(ctx, service.Request{
		ChatID: m.Chat.ID, Name: m.From.FirstName, Person: b.person(m.From.ID), Text: text, Manual: help, Files: attached,
		Earlier: func(ctx context.Context) ([]domain.ChatFile, error) {
			seen = known
			return b.download(ctx, earlier[max(0, len(earlier)+len(attached)-mostFiles):])
		},
	})
	if answer.UsedFiles {
		b.settle(seen)
	}
	return answer.Text, err
}

// updateShopping applies a report about the shopping, and then puts the groceries on the photos into the fridge.
func (b *Bot) updateShopping(ctx context.Context, chatID int64, text string, files []*chatFile) (string, error) {
	update, err := b.assistant.UpdateShopping(ctx, text)
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		if len(update.Bought) == 0 {
			return summary(update), nil
		}
		b.shopped(chatID)
		return summary(update) + "\n\nSend me photos of what you bought, and I add the nutrition.", nil
	}
	report, err := b.putAway(ctx, chatID, text, files, update.Counted)
	if err != nil {
		return "", err
	}
	if len(update.Bought)+len(update.Added)+len(update.Stock) == 0 {
		return report, nil
	}
	return summary(update) + "\n\n" + report, nil
}

// putAway puts the groceries on some photos into the fridge. The text is what somebody has said about them, next to the captions.
// Counted is what the fridge already has because of that text, or nil.
func (b *Bot) putAway(ctx context.Context, chatID int64, text string, files []*chatFile, counted map[int64]float64) (string, error) {
	if slices.ContainsFunc(files, func(f *chatFile) bool { return f.Video != nil }) {
		return "", fmt.Errorf("%w: I can read groceries only from photos, not from a video", domain.ErrInvalid)
	}
	pictures, err := b.download(ctx, files)
	if err != nil {
		return "", err
	}
	for i := range pictures {
		if _, pictures[i].Text = splitCommand(pictures[i].Text); pictures[i].Text == text {
			pictures[i].Text = "" // once is enough
		}
	}
	b.shopped(chatID)
	done, err := b.groceries.PutAway(ctx, text, pictures, counted)
	if errors.Is(err, domain.ErrUnavailable) {
		err = fmt.Errorf("%w. Send /fridge to try these photos again", err)
	}
	if err != nil {
		return "", err
	}
	b.settle(files)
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
	switch { // one question at a time, and the answer goes to the assistant like any message
	case len(done.Doubtful) > 0:
		fmt.Fprintf(&s, "\n\nThe photos seem to show %s as well, but I am not sure, so it is not in the fridge. Did you buy it?", strings.Join(done.Doubtful, ", "))
	case len(done.Unsized) > 0: // with the number, because nothing else remembers it
		p := done.Unsized[0]
		fmt.Fprintf(&s, "\n\nYou bought %g packages of %s. How much is in one?", p.Count, p.Name)
	case len(done.Uncounted) > 0:
		fmt.Fprintf(&s, "\n\nHow many pieces are in a package of %s?", strings.Join(done.Uncounted, ", and of "))
	}
	return s.String()
}

// amountOf is a product with how much of it there is now, such as "Milk (1.5 l)" or "Wraps (640 g, 16 pcs)".
func amountOf(p domain.Product) string {
	if p.Quantity == nil {
		return p.Name
	}
	amount := domain.FormatAmount(*p.Quantity, p.DefaultUnit)
	if p.DefaultUnit != "pcs" && p.GramsPerPiece != nil {
		amount += ", " + domain.FormatAmount(*p.Quantity / *p.GramsPerPiece, "pcs")
	}
	return p.Name + " (" + amount + ")"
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

// download gets files from Telegram.
func (b *Bot) download(ctx context.Context, files []*chatFile) ([]domain.ChatFile, error) {
	var loaded []domain.ChatFile
	for _, f := range files {
		sent := domain.ChatFile{At: f.at, Text: f.Caption, MIME: "image/jpeg"}
		var file telegram.File
		if f.Video != nil {
			file, sent.MIME = f.Video.File, cmp.Or(f.Video.MIME, "video/mp4")
		} else {
			file = f.Photo[len(f.Photo)-1]
		}
		var err error
		if sent.Data, err = b.read(ctx, file); err != nil {
			return nil, err
		}
		loaded = append(loaded, sent)
	}
	return loaded, nil
}

func (b *Bot) read(ctx context.Context, f telegram.File) ([]byte, error) {
	file, err := b.telegram.Download(ctx, f)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}
	return data, nil
}
