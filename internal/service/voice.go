package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/journal"
)

// What people can ask for by voice.
const (
	voiceStart    = "start"
	voiceStop     = "stop"
	voicePause    = "pause"
	voiceNext     = "next"
	voiceRepeat   = "repeat"
	voiceLeft     = "left"
	voiceAdjust   = "adjust"
	voiceTimer    = "timer"
	voicePrepare  = "prepare"
	voiceWarn     = "warn"
	voiceWatch    = "stopwatch"
	voiceShopping = "shopping"
	voiceTask     = "task"
	voiceNote     = "note"
	voiceAnswer   = "answer"
	voiceApp      = "app"
	voiceNothing  = "nothing"
)

const (
	voiceKinds = `- "next": the current step of the recipe is finished. "repeat": read it again. "start": start its timer, or any timer that was paused or prepared.
- "timer": start a new timer that does not belong to a step, also a reminder in some minutes, such as "10 minutes for the eggs". "minutes" and
  "seconds" say how long, or are 0 when they do not say it. "stopwatch": start to count up until somebody stops it, such as "time the dough".
  "prepare": like "timer", but it waits until they start it. For these three, "timer" is a short name in the language that you answer in, such as "Eggs". It
  comes from the words that they have just said about this new timer. When they say none, it is empty: never give it the name of an earlier timer.
- "pause": pause a timer that they want to continue later. "stop": they do not need a timer any more: stop, remove or cancel it, or silence its alarm.
  "left": how much time is left, or how much a stopwatch has counted. "adjust": change a timer; "minutes" and "seconds" say by how much, negative for
  less time. "warn": tell them before a timer is over, such as "tell me when one minute is left", or when a stopwatch has got so far, such as "tell me when ten minutes have passed";
  "minutes" and "seconds" say how much is left or has passed then.
  For these five and "start", "timer" is the name of the one they mean, as it is written below, or empty when they name none.
- "shopping": something is needed, was bought or ran out, but not the ingredients of a recipe. "task": something to remember that is not shopping, and no feedback about this app; "text" is the task.
- "note": only about an improvisation, which is a dish without a recipe: what they do with it, what they add and how much of it, or a correction of that. "text" is all of it, in their words. "dish" is the name of
  the improvisation, as it is written below, when they name another one than the one that they cook now: "the salad had 50 g of cheese" is about a paused "Greek salad". Otherwise it is empty. Who has
  eaten how much is never a note but "app", and so is every answer to your last question, also when an amount is in it.
- "app": they want to know or change something else in the app: what somebody ate, calories and nutrients, a correction such as
  "the tofu has 150 kcal", recipes, changing one ("50 g more cream", "we fry it instead", "undo that"), planning one ("plan it") or adding its ingredients to the shopping list, the calendar, memories, music, feedback for the people who build this app ("make a note that the timer was wrong"), or cooking without a recipe ("let us improvise"), finishing or pausing the dish, going on with a paused one, writing its recipe, making two dishes of it or one of two, or any answer to your last question, such as yes or no.
`

	voiceRules = `You are the voice assistant in a kitchen. Someone with messy hands says something. Decide what they want:
` + voiceKinds + `- "answer": anything else, mostly questions about cooking. Answer in "text", in at most 3 short sentences that sound natural when read aloud. No lists, no markdown.
- "nothing": noise, or talk that is not meant for you.
"heard" is exactly what was said, in the original language.
"minutes" and "seconds" are 0, and "text", "timer" and "dish" are empty, when they do not apply.`
)

// sameTalk is how long a yes still belongs to the last question.
const sameTalk = 3 * time.Minute

// phrases work without Gemini, because a timer has to stop at once and also without internet.
var phrases = map[language]map[string]string{
	english: {
		"stop": voiceStop, "stop timer": voiceStop, "stop the timer": voiceStop, "pause": voicePause, "pause timer": voicePause, "pause the timer": voicePause,
		"start": voiceStart, "start timer": voiceStart, "start the timer": voiceStart, "resume": voiceStart, "continue": voiceStart, "go on": voiceStart,
		"next": voiceNext, "next step": voiceNext, "done": voiceNext, "step done": voiceNext,
		"repeat": voiceRepeat, "repeat that": voiceRepeat, "repeat the step": voiceRepeat, "read the step": voiceRepeat,
		"how long": voiceLeft, "how much time is left": voiceLeft, "how long is left": voiceLeft, "time left": voiceLeft,
	},
	german: {
		"timer pausieren": voicePause, "pausiere den timer": voicePause,
		"stopp": voiceStop, "timer stoppen": voiceStop, "stopp den timer": voiceStop, "timer starten": voiceStart, "starte den timer": voiceStart,
		"weiter": voiceNext, "nächster schritt": voiceNext, "fertig": voiceNext,
		"wiederholen": voiceRepeat, "noch mal": voiceRepeat, "nochmal": voiceRepeat, "wie lange noch": voiceLeft,
	},
}

type voiceWish struct {
	Heard   string `json:"heard"`
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	Timer   string `json:"timer"` // its name
	Dish    string `json:"dish"`  // the name of an improvisation
	Minutes int    `json:"minutes"`
	Seconds int    `json:"seconds"`
}

func (w voiceWish) length() time.Duration {
	return time.Duration(w.Minutes)*time.Minute + time.Duration(w.Seconds)*time.Second
}

// Voice does what people say in the kitchen.
type Voice struct {
	assistant *Assistant
	cooking   *Cooking
	notes     *Improviser
	timers    *Timers
	home      *Home
	operator  *Operator
	live      *gemini.Client
	listening *gemini.Client
	judge     *gemini.Judge
	stopping  <-chan struct{}
	now       func() time.Time

	mu       sync.Mutex
	last     exchange
	asked    time.Time    // when the assistant has asked something that nobody has answered yet
	lastRead atomic.Int64 // timer of the step that was read aloud last
}

// NewVoice returns a Voice service. The live client has the conversations that somebody has asked for, and the listening one those of a microphone
// that is always on: its models must be able to stay silent, and the judge says whether the kitchen was meant. All of them end when the stopping channel closes.
func NewVoice(assistant *Assistant, cooking *Cooking, notes *Improviser, timers *Timers, home *Home, operator *Operator, live, listening *gemini.Client, judge *gemini.Judge, stopping <-chan struct{}, now func() time.Time) *Voice {
	return &Voice{assistant: assistant, cooking: cooking, notes: notes, timers: timers, home: home, operator: operator, live: live, listening: listening, judge: judge, stopping: stopping, now: now}
}

// Say acts on a sentence, or on a WAV recording of one.
func (s *Voice) Say(ctx context.Context, sentence string, recording []byte) (domain.VoiceReply, error) {
	if strings.TrimSpace(sentence) == "" && len(recording) == 0 {
		return domain.VoiceReply{}, fmt.Errorf("%w: nothing was said", domain.ErrInvalid)
	}
	if len(recording) > 0 && !isWAV(recording) {
		return domain.VoiceReply{}, fmt.Errorf("%w: the recording must be a WAV file", domain.ErrInvalid)
	}
	began := time.Now()
	ctx = journal.WithRequest(ctx, journal.Kitchen)
	journal.Remember(ctx)
	reply, err := s.obey(ctx, sentence, recording)
	journal.Write(ctx, journal.Reply, "text", reply.Text, "error", err, "ms", time.Since(began).Milliseconds())
	return reply, err
}

func (s *Voice) obey(ctx context.Context, sentence string, recording []byte) (domain.VoiceReply, error) {
	if sentence != "" {
		journal.Write(ctx, journal.Heard, "text", sentence)
	}
	wish, known := phrase(sentence)
	if !known {
		var err error
		if wish, err = s.understand(ctx, sentence, recording); err != nil {
			return domain.VoiceReply{}, err
		}
	}
	journal.Write(ctx, journal.Understood, "as", wish) // it has the words of a recording
	return s.act(ctx, wish)
}

// act does what somebody wants, and says what came of it.
func (s *Voice) act(ctx context.Context, wish voiceWish) (domain.VoiceReply, error) {
	session, now, err := s.cooking.Active(ctx)
	if err != nil {
		return domain.VoiceReply{}, err
	}
	settings, err := s.assistant.settings.Get(ctx)
	if err != nil {
		return domain.VoiceReply{}, err
	}
	l := replyLanguage(settings.Language)
	reply := domain.VoiceReply{Heard: wish.Heard, Language: string(l)}
	improvising, meant, err := s.notes.Meant(ctx, wish.Dish)
	if err != nil {
		return domain.VoiceReply{}, err
	}
	if answers := s.answering(); wish.Kind == voiceNote && (answers || meant == nil) {
		wish.Kind = voiceApp // it can have more in it than a note, such as who has eaten how much, or be about the recipe on the stove
	}
	switch wish.Kind {
	case voiceNote:
		err = s.notes.Note(ctx, meant.ID, wish.Heard)
		if reply.Text = l.say("Noted."); meant.CookingSince == nil { // so that they notice a misunderstanding
			reply.Text = l.say("Noted for %s.", meant.Title)
		}
		return reply, err // the dish remembers that better than the conversation
	case voiceAnswer:
		reply.Text, reply.Language = strings.TrimSpace(wish.Text), settings.Language
	case voiceApp:
		var answer Answer
		answer, err = s.operator.Reply(ctx, Request{ChatID: kitchenChat, Text: wish.Heard, Spoken: true})
		reply.Text, reply.Language = answer.Text, settings.Language
		if strings.HasSuffix(strings.TrimSpace(answer.Text), "?") {
			s.mu.Lock()
			s.asked = s.now()
			s.mu.Unlock()
		}
	case voiceNothing:
		reply.Text = l.say("Sorry, I did not understand that.")
	case voiceShopping:
		reply.Text, err = s.shopping(ctx, wish.Heard, l)
	case voiceTask:
		reply.Text, err = s.remember(ctx, wish.Text, l)
	case voiceTimer, voiceWatch, voicePrepare:
		reply.Text, err = s.startTimer(ctx, wish, l)
	default:
		var steps []domain.Timer
		if session != nil {
			steps = session.Timers
		}
		var own bool
		if reply.Text, own, err = s.ownTimer(ctx, steps, wish, l); own || err != nil {
			break
		}
		if session == nil {
			reply.Text = l.say("Nothing is cooking right now.")
			switch {
			case wish.Kind == voiceStart:
				reply.Text = l.say("How long should the timer run?")
			case improvising != nil:
				reply.Text = l.say("No timer is running.")
			}
			break
		}
		var step *domain.Timer
		if reply.Text, step, err = s.control(ctx, session.Timers, now, wish, l); err != nil || step == nil {
			break
		}
		var instructions string
		instructions, err = s.read(ctx, session.RecipeID, step, l)
		// Unlike the fixed replies, the recipe exists in every language of a kitchen.
		reply.Text, reply.Language = strings.TrimSpace(reply.Text+" "+instructions), settings.Language
	}
	if _, known := phrase(wish.Heard); err == nil && !known && wish.Kind != voiceNothing {
		s.operator.Remember(ctx, kitchenChat, wish.Heard, reply.Text)
	}
	return reply, err
}

// answering reports whether somebody is probably answering a question of the assistant. That is true only once after each of them.
func (s *Voice) answering() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	asked := s.asked
	s.asked = time.Time{}
	return s.now().Sub(asked) < sameTalk
}

func isWAV(data []byte) bool {
	return len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE"
}

// phrase finds out what a sentence means without Gemini.
func phrase(sentence string) (voiceWish, bool) {
	words := plainWords(sentence)
	for _, known := range phrases {
		if kind := known[words]; kind != "" {
			return voiceWish{Heard: strings.TrimSpace(sentence), Kind: kind}, true
		}
	}
	return voiceWish{}, false
}

// plainWords removes punctuation and capital letters: "Stop the timer!" becomes "stop the timer".
func plainWords(sentence string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(sentence), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ")
}

// situation says what is on the stove, and what has just been said.
func (s *Voice) situation(ctx context.Context) (string, error) {
	session, _, err := s.cooking.Active(ctx)
	if err != nil {
		return "", err
	}
	situation := "Nobody is cooking a recipe right now."
	if session != nil {
		if situation, err = s.assistant.situation(ctx, session.RecipeID); err != nil {
			return "", err
		}
	}
	improvised, err := s.notes.Situation(ctx)
	if err != nil {
		return "", err
	}
	if improvised != "" {
		situation += "\n" + improvised
	}
	timers, now, err := s.timers.List(ctx)
	if err != nil {
		return "", err
	}
	if len(timers) > 0 {
		situation += fmt.Sprintf("\nIt was %s when this was written, so ask for the times below with \"left\" when somebody wants to know them:", now.In(s.operator.zone).Format("15:04"))
	}
	for _, t := range timers {
		kind, so := "Timer", ""
		if !t.CountsDown() {
			kind, so = "Stopwatch", " so far"
		}
		if t.Paused() {
			so += ", but it does not run now"
		}
		situation += fmt.Sprintf("\n%s %q, not of the recipe: %s%s", kind, t.Name, english.counted(t, now), so)
	}
	people, err := s.operator.macros.Profiles(ctx)
	if err != nil {
		return "", err
	}
	var names []string
	for _, p := range people {
		if p.HasName {
			names = append(names, p.DisplayName)
		}
	}
	if len(names) > 0 {
		situation += "\nIn this household live " + strings.Join(names, " and ") + ". A name that sounds like one of these is probably meant to be it."
	}
	before, err := s.operator.chats.Last(ctx, kitchenChat, 1)
	if err != nil {
		return "", err
	}
	if len(before) > 0 && s.operator.now().Sub(before[0].At) < sameTalk {
		situation += "\nThe last thing you said, a moment ago: " + before[0].Text
	}
	return situation, nil
}

const mostWords = 150 // products that the voice knows by name

// words are the names that people say here, explained in a text and as a list. A model that has never seen "Zitronenkuchen" hears "citron and cucumber".
func (s *Voice) words(ctx context.Context) (text string, names []string, err error) {
	products, err := s.operator.macros.products.List(ctx)
	if err != nil {
		return "", nil, err
	}
	recipes, err := s.assistant.recipes.List(ctx)
	if err != nil {
		return "", nil, err
	}
	habits, err := s.operator.macros.Habits(ctx, s.now())
	if err != nil {
		return "", nil, err
	}
	slices.SortStableFunc(products, func(a, b domain.Product) int { // what is there goes before what is out
		return cmp.Compare(btoi(a.StockStatus == domain.StockOut), btoi(b.StockStatus == domain.StockOut))
	})
	var b strings.Builder
	fmt.Fprintf(&b, "\n\nThey live in %s, and many names are in the language of that country, also in the middle of a sentence in another one. "+
		"These are the names in this kitchen, as the app writes them, with what they are. People say them in any language, or only a part of them. "+
		"When you hear something that makes no sense here but sounds like one of them, it is that one: \"citron and cucumber\" is the \"Zitronenkuchen\". "+
		"If two of them fit, ask.\nProducts:", s.assistant.settings.country)
	for _, p := range products[:min(len(products), mostWords)] {
		b.WriteString("\n- " + inWords(p))
		names = append(names, p.Name)
	}
	b.WriteString("\nRecipes:")
	for _, r := range recipes[:min(len(recipes), mostWords)] {
		b.WriteString("\n- " + r.Title)
		names = append(names, r.Title)
	}
	b.WriteString("\n" + habits)
	return b.String(), names, nil
}

// distinct leaves out empty names and those that are there already: a dish can be a product and a recipe.
func distinct(names []string) []string {
	seen := map[string]bool{"": true}
	return slices.DeleteFunc(names, func(name string) bool {
		key := nameKey(name)
		known := seen[key]
		seen[key] = true
		return known
	})
}

// inWords is a product as the app writes it, with what it is.
func inWords(p domain.Product) string {
	if p.Info == "" {
		return p.Name
	}
	return p.Name + " (" + p.Info + ")"
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Voice) understand(ctx context.Context, sentence string, recording []byte) (voiceWish, error) {
	situation, err := s.situation(ctx)
	if err != nil {
		return voiceWish{}, err
	}
	question, sound := "They said: "+sentence, []gemini.Attachment(nil)
	if len(recording) > 0 {
		question, sound = "They said what is on the recording.", []gemini.Attachment{{MIME: "audio/wav", Data: recording}}
	}
	schema := object(map[string]any{
		"heard": text(), "text": text(), "timer": text(), "dish": text(), "minutes": map[string]any{"type": "integer"}, "seconds": map[string]any{"type": "integer"},
		"kind": choice(voiceStart, voicePause, voiceStop, voiceNext, voiceRepeat, voiceLeft, voiceAdjust, voiceTimer, voicePrepare, voiceWatch, voiceWarn, voiceShopping, voiceTask, voiceNote, voiceApp, voiceAnswer, voiceNothing),
	}, "heard", "kind", "text", "timer", "dish", "minutes", "seconds")
	answers, err := s.assistant.settings.answerRule(ctx)
	if err != nil {
		return voiceWish{}, err
	}
	words, _, err := s.words(ctx)
	if err != nil {
		return voiceWish{}, err
	}
	var wish voiceWish
	err = s.assistant.quick.JSON(ctx, voiceRules+"\n"+answers+"\n\n"+situation+words, question, schema, &wish, sound...)
	return wish, err
}

func (s *Voice) remember(ctx context.Context, title string, l language) (string, error) {
	if strings.TrimSpace(title) == "" { // somebody only said "remind me"
		return l.say("What should I remember? For example, say: Remind me to water the basil."), nil
	}
	task, err := s.home.Add(ctx, domain.HomeItem{Type: domain.ItemTask, Title: title})
	return l.say("Added to the tasks: %s", task.Title), err
}

func (s *Voice) shopping(ctx context.Context, heard string, l language) (string, error) {
	done, err := s.assistant.UpdateShopping(ctx, heard)
	if err != nil {
		return "", err
	}
	for i, change := range done.Stock { // like "Milk: low"
		if level := strings.LastIndex(change, ": ") + 2; level >= 2 {
			done.Stock[i] = change[:level] + l.say(change[level:])
		}
	}
	var parts []string
	for _, group := range []struct {
		sentence string
		names    []string
	}{{"On the shopping list: %s.", done.Added}, {"Bought: %s.", done.Bought}, {"Fridge: %s.", done.Stock}} {
		if len(group.names) > 0 {
			parts = append(parts, l.say(group.sentence, strings.Join(group.names, ", ")))
		}
	}
	if len(parts) == 0 {
		return l.say("I found nothing to change on the shopping list."), nil
	}
	return strings.Join(parts, " "), nil
}

// control changes the timers. Replies name the step, so that a misunderstanding is noticed at once.
// When it returns a step, that one has to be read aloud after the reply.
func (s *Voice) control(ctx context.Context, timers []domain.Timer, now time.Time, wish voiceWish, l language) (string, *domain.Timer, error) {
	current := s.current(timers)
	if current == nil {
		return l.say("All steps are done. Enjoy your meal!"), nil, nil
	}
	running, paused := soonest(timers, domain.TimerRunning, now), soonest(timers, domain.TimerPaused, now)
	if meant := meantStep(timers, wish.Timer, now); meant != nil && wish.Kind != voiceNext && wish.Kind != voiceRepeat {
		stops := wish.Kind == voiceStop || wish.Kind == voicePause
		switch current, running, paused = meant, nil, nil; meant.Status {
		case domain.TimerRunning:
			running = meant
		case domain.TimerPaused:
			if paused = meant; stops {
				return l.say("Paused: %s, %s.", meant.Label, l.timeLeft(meant.Remaining(now))), nil, nil
			}
		case domain.TimerDone:
			return l.say("%s is done.", meant.Label), nil, nil
		case domain.TimerIdle:
			if stops {
				return l.say("%s has not started yet.", meant.Label), nil, nil
			}
		}
		if wish.Kind == voiceWarn { // also about one that does not run yet
			running = meant
		}
	}
	timer := cmp.Or(running, paused, current)
	switch wish.Kind {
	case voiceNext:
		return s.next(ctx, timers, current, now, l)
	case voiceRepeat:
		return "", current, nil
	case voiceStart: // something else can be running already
		timer = cmp.Or(paused, current)
	case voiceStop, voicePause, voiceWarn:
		if running == nil {
			return l.say("No timer is running."), nil, nil
		}
	}
	if timer.EstSec == 0 {
		return l.say("%s needs no timer.", timer.Label), nil, nil
	}
	left := timer.Remaining(now)
	action, delta, sentence := "", 0, "%s: %s."
	switch wish.Kind {
	case voiceStart:
		if timer.Status == domain.TimerRunning {
			return l.say("%s is already running, %s.", timer.Label, l.timeLeft(left)), nil, nil
		}
		action, sentence = domain.ActionStart, "Started: %s, %s."
	case voiceStop:
		if left <= 0 { // the alarm is ringing
			_, err := s.cooking.ControlTimer(ctx, timer.ID, domain.ActionDone, 0)
			return l.say("%s is done.", timer.Label), nil, err
		}
		action, sentence = domain.ActionPause, "Paused: %s, %s."
	case voicePause:
		if left <= 0 {
			return l.say("%s: %s.", timer.Label, l.timeLeft(left)), nil, nil
		}
		action, sentence = domain.ActionPause, "Paused: %s, %s."
	case voiceWarn:
		if reply := l.noWarning(timer.Label, wish.length(), left); reply != "" {
			return reply, nil, nil
		}
		_, err := s.cooking.ControlTimer(ctx, timer.ID, domain.ActionWarn, int(wish.length()/time.Second))
		return l.say("I will tell you when %s has %s.", timer.Label, l.timeLeft(int(wish.length()/time.Second))), nil, err
	case voiceAdjust:
		by := wish.length()
		if by == 0 || by.Abs() > 10*time.Hour {
			return l.say("By how many minutes?"), nil, nil
		}
		action, delta = domain.ActionAdjust, int(by/time.Second)
	default: // how much time is left
		if timer.Status == domain.TimerIdle {
			return l.say("%s has not started yet.", timer.Label), nil, nil
		}
		return l.say(sentence, timer.Label, l.timeLeft(left)), nil, nil
	}
	changed, err := s.cooking.ControlTimer(ctx, timer.ID, action, delta)
	return l.say(sentence, changed.Label, l.timeLeft(changed.Remaining(now))), nil, err
}

// next goes on to another step. A timer that still has time left keeps running in the background.
func (s *Voice) next(ctx context.Context, timers []domain.Timer, current *domain.Timer, now time.Time, l language) (string, *domain.Timer, error) {
	reply := ""
	if current.Status == domain.TimerRunning && current.Remaining(now) > 0 {
		reply = l.say("%s keeps running.", current.Label)
	} else {
		if _, err := s.cooking.ControlTimer(ctx, current.ID, domain.ActionDone, 0); err != nil {
			return "", nil, err
		}
		current.Status = domain.TimerDone
	}
	for i := range timers {
		if t := &timers[i]; t.Status == domain.TimerIdle || t.Status == domain.TimerPaused {
			return reply, t, nil
		}
	}
	if running := soonest(timers, domain.TimerRunning, now); running != nil {
		return l.say("%s: %s.", running.Label, l.timeLeft(running.Remaining(now))), nil, nil
	}
	return l.say("That was the last step. Enjoy your meal!"), nil, nil
}

func (s *Voice) read(ctx context.Context, recipeID int64, step *domain.Timer, l language) (string, error) {
	recipe, err := s.assistant.recipes.Get(ctx, recipeID)
	if err != nil {
		return "", err
	}
	s.lastRead.Store(step.ID)
	instructions := ""
	for _, r := range recipe.Steps {
		if r.StepNum == step.StepNum {
			instructions = r.Text
		}
	}
	return strings.TrimSpace(l.say("Step %d: %s. %s", step.StepNum, step.Label, instructions)), nil
}

// current is the step that people are at: the one that was read last if it is still open, otherwise the first open one.
func (s *Voice) current(timers []domain.Timer) *domain.Timer {
	var first *domain.Timer
	for i := range timers {
		t := &timers[i]
		if t.Status == domain.TimerDone {
			continue
		}
		if t.ID == s.lastRead.Load() {
			return t
		}
		if first == nil {
			first = t
		}
	}
	return first
}

// soonest returns the timer with this status that ends first, or nil.
func soonest(timers []domain.Timer, status string, now time.Time) *domain.Timer {
	var best *domain.Timer
	for i := range timers {
		if t := &timers[i]; t.Status == status && (best == nil || t.Remaining(now) < best.Remaining(now)) {
			best = t
		}
	}
	return best
}
