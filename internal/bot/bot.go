// Package bot lets the household control the kitchen from Telegram. Like the HTTP
// handlers it is only an entry point: the work happens in services.
package bot

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/journal"
	"github.com/JustCreature/cooky/internal/service"
	"github.com/JustCreature/cooky/internal/telegram"
)

const (
	retryDelay = 5 * time.Second
	maxReplies = 4 // at a time, because Gemini rejects bursts

	help = `Hi! Tell me what you want to cook and I will put the recipe on the kitchen screen:
"I want to cook ramen"
Then say "plan it" to put what is missing on the shopping list, or "take the ramen off the plan".
You can change a recipe at any time: "use tofu instead of the eggs in the ramen", "undo that".

I can also add kitchen tasks:
"Remind me to take out the compost"

Or run timers on the kitchen screen, and write to you when they are over:
"10 minutes for the eggs", "How long do the eggs need?", "Start a stopwatch for the dough"

And I keep the shopping list and the fridge up to date:
"Bought everything except lemon", "We are out of milk", "What do we need?"

After shopping, send photos of what you bought, with the text "I bought everything" or right after it. I read the barcode or
the nutrition table, or estimate the calories, and put everything into the fridge.

Anything else, just say it: "I had a döner for lunch", "The tofu has 150 kcal", "How much protein did I have today?", "Pause the music".
I see our last 10 messages; say "read the last 30" if I need more.

Out of ideas? "What can we cook in under 20 min with what we have?"

Send photos or a video and tell me what they are for: "We ate this for breakfast, 50/50", "I want to cook this", "What is that?".
I also find the ones that you sent in the last half hour.

Send me links of YouTube videos or Instagram reels, and they play on the kitchen screen.

At the supermarket: send photos of the aisles in walking order, one by one or as an album, with the caption "/aisle REWE".
Then "/list REWE" sorts the shopping list for that store.

Shortcuts: /cook ramen, /task take out the compost, /list, /fridge (for photos of groceries), /memory we danced in the rain (also as the caption of a photo)

What should the app call you? /name Alex

Something in this app does not work well, or is missing? /feedback the timer is too small. We collect it and plan with it later.`
)

// answerTime is how long the next message counts as the answer to a question of ours.
const answerTime = 30 * time.Minute

// Bot answers the people on the allowlist and ignores everyone else.
type Bot struct {
	telegram  *telegram.Client
	allowed   []int64
	assistant *service.Assistant
	home      *service.Home
	fridge    *service.Fridge
	recipes   *service.Recipes
	media     *service.Media
	memories  *service.Memories
	stores    *service.Stores
	groceries *service.Groceries
	operator  *service.Operator
	videos    *service.MediaRecipes
	feedback  *service.Feedback
	household *service.Macros
	now       func() time.Time

	mu    sync.Mutex
	chats map[int64]shared
}

// New returns a bot for the given Telegram user ids.
func New(t *telegram.Client, allowed []int64, assistant *service.Assistant, home *service.Home, fridge *service.Fridge, recipes *service.Recipes, media *service.Media, memories *service.Memories, stores *service.Stores, groceries *service.Groceries, operator *service.Operator, videos *service.MediaRecipes, feedback *service.Feedback, household *service.Macros, now func() time.Time) *Bot {
	return &Bot{
		telegram: t, allowed: allowed, assistant: assistant, home: home, fridge: fridge, recipes: recipes, media: media,
		memories: memories, stores: stores, groceries: groceries, operator: operator, videos: videos, feedback: feedback, household: household, now: now,
		chats: map[int64]shared{},
	}
}

// Run handles messages until ctx ends, then waits for the replies in progress.
func (b *Bot) Run(ctx context.Context) {
	var replies sync.WaitGroup
	defer replies.Wait()
	slots := make(chan struct{}, maxReplies)
	waiting := newQueue(b.now)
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
			next := waiting.enter(*update.Message)
			if next == nil {
				continue
			}
			replies.Go(func() {
				defer next.done()
				select { // first of all, because a message that waits must not take a slot from the one before it
				case <-next.ready:
				case <-ctx.Done():
					return
				}
				if next.photos != nil {
					next.photos.settle(ctx)
				}
				select {
				case slots <- struct{}{}:
					defer func() { <-slots }()
					b.answer(ctx, next)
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

func (b *Bot) answer(ctx context.Context, t *turn) {
	began := time.Now()
	ctx = journal.WithRequest(ctx, fmt.Sprint("chat ", t.message.Chat.ID))
	if !t.feedback { // that is about the message before it
		journal.Remember(ctx)
	}
	journal.Write(ctx, journal.Message, "person", b.person(t.message.From.ID), "text", t.String())
	var reply, noted string
	var err error
	var naming bool
	b.change(t.message.Chat.ID, func(s *shared) { naming, s.naming = s.naming, false })
	switch {
	case t.photos != nil:
		reply, err = b.sortFiles(ctx, t)
	case naming && agrees(t.message.Text):
		reply, err = b.setName(ctx, t.message, "")
	default:
		reply, err = b.handle(ctx, t)
	}
	if err != nil {
		slog.ErrorContext(ctx, "telegram message failed", "err", err)
		// The context keeps the message for "try again", but no apology that Gemini could imitate.
		reply, noted = "Sorry, that did not work. Please try again.", "(This message failed.)"
		if errors.Is(err, domain.ErrUnavailable) || errors.Is(err, domain.ErrInvalid) {
			reply = "Sorry, that did not work: " + err.Error()
			if errors.Is(err, domain.ErrInvalid) { // the person may answer to this
				noted = reply
			}
		}
	} else {
		reply += b.nameQuestion(ctx, t.message, reply)
	}
	journal.Write(ctx, journal.Reply, "text", reply, "error", err, "ms", time.Since(began).Milliseconds())
	b.operator.Remember(ctx, t.message.Chat.ID, t.String(), cmp.Or(noted, reply)) // first, because the next message can follow at once
	b.send(ctx, t.message.Chat.ID, reply)
}

func (b *Bot) send(ctx context.Context, chatID int64, text string) {
	if err := b.telegram.Send(ctx, chatID, text); err != nil {
		slog.WarnContext(ctx, "telegram reply failed", "err", err)
		journal.Write(ctx, journal.Reply, "not_sent", true, "error", err)
	}
}

// handle runs explicit commands before it looks for links, so "/task check https://..." stays a task.
// Only what is left goes to Gemini. New commands belong into the first switch.
func (b *Bot) handle(ctx context.Context, t *turn) (string, error) {
	m := t.message
	command, text := splitCommand(m.Text)
	open := b.open(m.Chat.ID)
	photos := onlyPhotos(open)
	switch {
	case t.feedback:
		return b.storeFeedback(ctx, m)
	case m.Video != nil || len(m.Photo) > 0:
		return b.store(ctx, m)
	case command == "/fridge" && len(photos) > 0:
		return b.putAway(ctx, m.Chat.ID, text, photos, nil)
	case command == "/fridge":
		b.shopped(m.Chat.ID)
		return "Send me photos of what you bought, and I put it into the fridge.", nil
	case command == "/media":
		return onlyLinks, nil
	case command == "/cook" && (text != "" || len(open) > 0):
		about, err := b.meant(ctx, m.Chat.ID, text, open)
		if err != nil {
			return "", err
		}
		return b.cook(ctx, t, text, about)
	case command == "/task" && text != "":
		return b.addTask(ctx, text)
	case command == "/memory" && text != "":
		return b.remember(ctx, m, text)
	case command == "/name":
		return b.setName(ctx, m, text)
	case command == "/list" && text != "":
		return b.route(ctx, text)
	case command == "/list":
		return b.shoppingList(ctx)
	case command != "" || text == "":
		return help, nil
	}
	if link, _ := service.FindLink(text); link != "" {
		return b.addLink(ctx, m, text)
	}
	history, err := b.operator.History(ctx, m.Chat.ID)
	if err != nil {
		return "", err
	}
	if len(open) == 0 { // sorted by its words alone, the answer "1 liter" went to the shopping list
		engaged, err := b.operator.Engaged(ctx, m.Chat.ID)
		if err != nil {
			return "", err
		}
		if engaged || b.hasAsked(history) {
			return b.ask(ctx, m, text, nil)
		}
	}
	intent, err := b.assistant.Understand(ctx, text, history, len(open))
	if err != nil {
		return "", err
	}
	about := open
	if !intent.AboutPhotos {
		about = nil
	}
	switch intent.Kind {
	case domain.IntentTask:
		return b.addTask(ctx, intent.Text)
	case domain.IntentRecipe:
		return b.cook(ctx, t, intent.Text, about)
	case domain.IntentShopping:
		return b.updateShopping(ctx, m.Chat.ID, cmp.Or(intent.Text, m.Text), onlyPhotos(about))
	case domain.IntentList:
		return b.shoppingList(ctx)
	case domain.IntentIdeas:
		return b.ideas(ctx, intent)
	case domain.IntentGroceries:
		if len(photos) > 0 {
			return b.putAway(ctx, m.Chat.ID, text, photos, nil)
		}
	}
	return b.ask(ctx, m, text, nil)
}

// hasAsked reports whether the last message was a question of ours, so that the next one is probably the answer.
func (b *Bot) hasAsked(history []domain.SaidMessage) bool {
	if len(history) == 0 {
		return false
	}
	last := history[len(history)-1]
	return last.Role == domain.ChatAssistant && strings.HasSuffix(strings.TrimSpace(last.Text), "?") && b.now().Sub(last.At) < answerTime
}

// meant returns the open files when a wish for a recipe is about them: "/cook" and "/cook make it vegetarian" are, but a
// photo of the breakfast has nothing to do with "/cook ramen".
func (b *Bot) meant(ctx context.Context, chatID int64, wish string, open []*chatFile) ([]*chatFile, error) {
	if wish == "" || len(open) == 0 {
		return open, nil
	}
	if link, _ := service.FindLink(wish); link != "" {
		return nil, nil
	}
	history, err := b.operator.History(ctx, chatID)
	if err != nil {
		return nil, err
	}
	intent, err := b.assistant.Understand(ctx, "/cook "+wish, history, len(open))
	if err != nil || !intent.AboutPhotos {
		return nil, err
	}
	return open, nil
}

// addLink puts the video that a text links to on the Media tab.
func (b *Bot) addLink(ctx context.Context, m telegram.Message, text string) (string, error) {
	link, rest := service.FindLink(text)
	drop, err := b.media.AddLink(ctx, link, rest, m.From.FirstName)
	if err != nil {
		return "", err
	}
	return drop.Title + " is on the Media tab.", nil
}

// person says who of the household has a Telegram id. ALLOWED_TELEGRAM_USER_IDS has them in the order of the app.
func (b *Bot) person(id int64) string {
	if at := slices.Index(b.allowed, id); at >= 0 && at < len(domain.People) {
		return domain.People[at]
	}
	return ""
}

func (b *Bot) remember(ctx context.Context, m telegram.Message, note string) (string, error) {
	if _, err := b.memories.Add(ctx, domain.Memory{Text: note, Person: b.person(m.From.ID)}); err != nil {
		return "", err
	}
	return "I will remember that.", nil
}

func (b *Bot) addTask(ctx context.Context, title string) (string, error) {
	task, err := b.home.Add(ctx, domain.HomeItem{Type: domain.ItemTask, Title: title})
	if err != nil {
		return "", err
	}
	return "Added to the kitchen tasks: " + task.Title, nil
}

// cook writes a recipe for a wish, from the video that the wish links to, or from what somebody has sent.
func (b *Bot) cook(ctx context.Context, t *turn, wish string, files []*chatFile) (string, error) {
	m := t.message
	write := func() (domain.Recipe, error) { return b.assistant.CreateRecipe(ctx, wish, "telegram") }
	if link, rest := service.FindLink(wish); link != "" { // Gemini cannot open links in a text
		drop, err := b.media.AddLink(ctx, link, rest, m.From.FirstName)
		if err != nil {
			return "", err
		}
		if drop.Download != domain.DownloadNone {
			return drop.Title + " is on the Media tab. Turn it into a recipe there when it has been downloaded.", nil
		}
		write = func() (domain.Recipe, error) { return b.videos.Write(ctx, drop.ID) }
	} else if len(files) > 0 {
		attached, err := b.download(ctx, files[max(0, len(files)-mostFiles):])
		if err != nil {
			return "", err
		}
		for _, f := range attached {
			journal.Write(ctx, journal.Seen, "photo", journal.Photo(ctx, f.Data), "video", f.IsVideo())
		}
		write = func() (domain.Recipe, error) { return b.videos.FromFiles(ctx, wish, attached) }
	}
	b.send(ctx, m.Chat.ID, "Writing the recipe, this can take a minute…")
	t.done() // nobody has to wait for it
	recipe, err := write()
	if err != nil {
		return "", err
	}
	b.settle(files)
	missing, err := b.recipes.Missing(ctx, recipe)
	if err != nil {
		return "", err
	}
	return describe(recipe, missing), nil
}

// store keeps the photo of a memory or of an aisle. For these, the command says everything.
func (b *Bot) store(ctx context.Context, m telegram.Message) (string, error) {
	if m.Video != nil {
		return "", fmt.Errorf("%w: this works only with photos, not with a video", domain.ErrInvalid)
	}
	picture, err := b.read(ctx, m.Photo[len(m.Photo)-1])
	if err != nil {
		return "", err
	}
	journal.Write(ctx, journal.Seen, "photo", journal.Photo(ctx, picture))
	command, text := splitCommand(m.Caption)
	if command == "/aisle" {
		return b.addAisle(ctx, text, picture)
	}
	if _, err := b.memories.AddPhoto(ctx, domain.Memory{Text: text, Person: b.person(m.From.ID)}, picture); err != nil {
		return "", err
	}
	return "I will remember that.", nil
}

func (b *Bot) addAisle(ctx context.Context, name string, picture []byte) (string, error) {
	store, aisle, err := b.stores.AddPhoto(ctx, name, picture)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s, stop %d: %s. Send the next aisle when you get there.", store.Name, len(store.Aisles), aisle.Name), nil
}

// route is the shopping list in the order of a store.
func (b *Bot) route(ctx context.Context, name string) (string, error) {
	store, err := b.stores.ByName(ctx, name)
	if errors.Is(err, domain.ErrNotFound) {
		return "I do not know this store yet. Send me a photo of each aisle with the caption /aisle " + name, nil
	}
	if err != nil {
		return "", err
	}
	route, err := b.stores.Route(ctx, store.ID)
	if err != nil {
		return "", err
	}
	if len(route.Others) > 0 {
		route.Stops = append(route.Stops, domain.Stop{Aisle: "Somewhere else", Items: route.Others})
	}
	var s strings.Builder
	for _, stop := range route.Stops {
		s.WriteString(stop.Aisle + "\n")
		for _, i := range stop.Items {
			if i.RecipeTitle != "" {
				i.Quantity = strings.TrimSpace(i.Quantity + " (" + i.RecipeTitle + ")")
			}
			s.WriteString(bullet(i))
		}
		s.WriteString("\n")
	}
	if s.Len() == 0 {
		return "The shopping list is empty.", nil
	}
	if route.Busy {
		s.WriteString("Gemini is busy, so new items have no place yet. Try again in a minute.")
	}
	return strings.TrimSpace(s.String()), nil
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
	items = slices.DeleteFunc(items, func(i domain.ShoppingItem) bool { return i.IsBought })
	if len(items) == 0 {
		return "The shopping list is empty.", nil
	}
	slices.SortStableFunc(items, func(a, b domain.ShoppingItem) int { return cmp.Compare(recipeOf(a), recipeOf(b)) }) // without a recipe first
	var s strings.Builder
	s.WriteString("Shopping list:\n")
	for n, i := range items {
		if recipe := recipeOf(i); recipe != 0 && (n == 0 || recipe != recipeOf(items[n-1])) {
			fmt.Fprintf(&s, "\nFor %s:\n", i.RecipeTitle)
		}
		s.WriteString(bullet(i))
	}
	return strings.TrimSpace(s.String()), nil
}

// recipeOf returns the recipe that needs an item, or 0.
func recipeOf(i domain.ShoppingItem) int64 {
	if i.RecipeID == nil {
		return 0
	}
	return *i.RecipeID
}

func bullet(i domain.ShoppingItem) string {
	return "• " + strings.TrimSpace(i.Name+" "+i.Quantity) + "\n"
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

func describe(r domain.Recipe, missing []domain.ShoppingItem) string {
	var s strings.Builder
	fmt.Fprintf(&s, "%s is on the kitchen screen (%d servings, about %d min).\n\n", r.Title, r.Servings, r.EstTotalSec/60)
	if len(missing) == 0 {
		s.WriteString("Everything you need is in the kitchen.")
		return s.String()
	}
	s.WriteString("Not in the kitchen:\n")
	for _, i := range missing {
		s.WriteString(bullet(i))
	}
	s.WriteString("\nWrite \"plan it\" to put this on the shopping list.")
	return s.String()
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
