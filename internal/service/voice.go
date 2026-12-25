package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/gemini"
)

// What people can ask for by voice.
const (
	voiceStart    = "start"
	voiceStop     = "stop"
	voiceNext     = "next"
	voiceRepeat   = "repeat"
	voiceLeft     = "left"
	voiceAdjust   = "adjust"
	voiceShopping = "shopping"
	voiceTask     = "task"
	voiceAnswer   = "answer"
	voiceNothing  = "nothing"
)

const voiceRules = `You are the voice assistant in a kitchen. Someone with messy hands says something. Decide what they want:
- "start": start or resume the timer. "stop": stop or pause the timer, or silence its alarm.
- "next": the current step is finished. "repeat": read the current step again. "left": how much time is left.
- "adjust": change the timer; "minutes" says by how much, negative for less time.
- "shopping": something is needed, was bought or ran out. "task": something to remember that is not shopping; "text" is the task.
- "answer": anything else. Answer in "text" in the language of the speaker, in at most 3 short sentences that sound natural when read aloud. No lists, no markdown.
- "nothing": noise, or talk that is not meant for you.
"heard" is exactly what was said, in the original language. "language" is the language of the speaker, like "en" or "de".
"minutes" is 0 and "text" is empty when they do not apply.`

// phrases work without Gemini, because a timer has to stop at once and also without internet.
var phrases = map[string]string{
	"stop": voiceStop, "stop timer": voiceStop, "stop the timer": voiceStop, "pause": voiceStop, "pause timer": voiceStop, "pause the timer": voiceStop,
	"start": voiceStart, "start timer": voiceStart, "start the timer": voiceStart, "resume": voiceStart, "continue": voiceStart, "go on": voiceStart,
	"next": voiceNext, "next step": voiceNext, "done": voiceNext, "step done": voiceNext,
	"repeat": voiceRepeat, "repeat that": voiceRepeat, "repeat the step": voiceRepeat, "read the step": voiceRepeat,
	"how long": voiceLeft, "how much time is left": voiceLeft, "how long is left": voiceLeft, "time left": voiceLeft,
	"stopp": voiceStop, "timer stoppen": voiceStop, "stopp den timer": voiceStop, "timer starten": voiceStart, "starte den timer": voiceStart, "weiter": voiceNext,
	"nächster schritt": voiceNext, "fertig": voiceNext, "wiederholen": voiceRepeat, "noch mal": voiceRepeat, "nochmal": voiceRepeat, "wie lange noch": voiceLeft,
}

type voiceWish struct {
	Heard    string `json:"heard"`
	Kind     string `json:"kind"`
	Text     string `json:"text"`
	Minutes  int    `json:"minutes"`
	Language string `json:"language"`
}

// Voice does what people say in the kitchen.
type Voice struct {
	assistant *Assistant
	cooking   *Cooking
	home      *Home
}

// NewVoice returns a Voice service.
func NewVoice(assistant *Assistant, cooking *Cooking, home *Home) *Voice {
	return &Voice{assistant: assistant, cooking: cooking, home: home}
}

// Say acts on a sentence, or on a WAV recording of one.
func (s *Voice) Say(ctx context.Context, sentence string, recording []byte) (domain.VoiceReply, error) {
	if strings.TrimSpace(sentence) == "" && len(recording) == 0 {
		return domain.VoiceReply{}, fmt.Errorf("%w: nothing was said", domain.ErrInvalid)
	}
	session, now, err := s.cooking.Active(ctx)
	if err != nil {
		return domain.VoiceReply{}, err
	}
	wish := voiceWish{Heard: strings.TrimSpace(sentence), Kind: phrases[plainWords(sentence)]}
	if wish.Kind == "" {
		if wish, err = s.understand(ctx, session, sentence, recording); err != nil {
			return domain.VoiceReply{}, err
		}
	}
	reply := domain.VoiceReply{Heard: wish.Heard, Language: "en"}
	switch wish.Kind {
	case voiceAnswer:
		reply.Text, reply.Language = strings.TrimSpace(wish.Text), wish.Language
	case voiceNothing:
		reply.Text = "Sorry, I did not understand that."
	case voiceShopping:
		reply.Text, err = s.shopping(ctx, wish.Heard)
	case voiceTask:
		var task domain.HomeItem
		task, err = s.home.Add(ctx, domain.HomeItem{Type: domain.ItemTask, Title: wish.Text})
		reply.Text = "Added to the tasks: " + task.Title
	default:
		reply.Text, err = s.control(ctx, session, now, wish)
	}
	return reply, err
}

// plainWords removes punctuation and capital letters: "Stop the timer!" becomes "stop the timer".
func plainWords(sentence string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(sentence), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ")
}

func (s *Voice) understand(ctx context.Context, session *domain.Session, sentence string, recording []byte) (voiceWish, error) {
	situation := "Nobody is cooking right now."
	if session != nil {
		var err error
		if situation, err = s.assistant.situation(ctx, session.RecipeID); err != nil {
			return voiceWish{}, err
		}
	}
	question, sound := "They said: "+sentence, []gemini.Attachment(nil)
	if len(recording) > 0 {
		question, sound = "They said what is on the recording.", []gemini.Attachment{{MIME: "audio/wav", Data: recording}}
	}
	schema := object(map[string]any{
		"heard": text(), "text": text(), "language": text(), "minutes": map[string]any{"type": "integer"},
		"kind": choice(voiceStart, voiceStop, voiceNext, voiceRepeat, voiceLeft, voiceAdjust, voiceShopping, voiceTask, voiceAnswer, voiceNothing),
	}, "heard", "kind", "text", "minutes", "language")
	var wish voiceWish
	err := s.assistant.quick.JSON(ctx, voiceRules+"\n\n"+situation, question, schema, &wish, sound...)
	return wish, err
}

func (s *Voice) shopping(ctx context.Context, heard string) (string, error) {
	done, err := s.assistant.UpdateShopping(ctx, heard)
	if err != nil {
		return "", err
	}
	var parts []string
	for _, group := range []struct {
		label string
		names []string
	}{{"On the shopping list: ", done.Added}, {"Bought: ", done.Bought}, {"Fridge: ", done.Stock}} {
		if len(group.names) > 0 {
			parts = append(parts, group.label+strings.Join(group.names, ", ")+".")
		}
	}
	if len(parts) == 0 {
		return "I found nothing to change on the shopping list.", nil
	}
	return strings.Join(parts, " "), nil
}

// control changes the timers. Replies name the step, so that a misunderstanding is noticed at once.
func (s *Voice) control(ctx context.Context, session *domain.Session, now time.Time, wish voiceWish) (string, error) {
	if session == nil {
		return "Nothing is cooking right now.", nil
	}
	step := currentStep(session.Timers, now)
	if step == nil {
		return "All steps are done. Enjoy your meal!", nil
	}
	left := step.Remaining(now)
	switch wish.Kind {
	case voiceStart:
		if step.Status == domain.TimerRunning {
			return fmt.Sprintf("%s is already running, %s.", step.Label, spokenTime(left)), nil
		}
		if step.EstSec == 0 {
			return step.Label + " needs no timer.", nil
		}
		return fmt.Sprintf("Started: %s, %s.", step.Label, spokenTime(left)), s.cooking.ControlTimer(ctx, step.ID, domain.ActionStart, 0)
	case voiceStop:
		switch {
		case step.Status != domain.TimerRunning:
			return "No timer is running.", nil
		case left <= 0:
			return step.Label + " is done.", s.cooking.ControlTimer(ctx, step.ID, domain.ActionDone, 0)
		}
		return fmt.Sprintf("Paused: %s, %s.", step.Label, spokenTime(left)), s.cooking.ControlTimer(ctx, step.ID, domain.ActionPause, 0)
	case voiceAdjust:
		if wish.Minutes == 0 || wish.Minutes < -600 || wish.Minutes > 600 {
			return "By how many minutes?", nil
		}
		delta := wish.Minutes * 60
		return fmt.Sprintf("%s: %s.", step.Label, spokenTime(left+delta)), s.cooking.ControlTimer(ctx, step.ID, domain.ActionAdjust, delta)
	case voiceLeft:
		if step.Status == domain.TimerIdle {
			return step.Label + " has not started yet.", nil
		}
		return fmt.Sprintf("%s: %s.", step.Label, spokenTime(left)), nil
	case voiceNext:
		if err := s.cooking.ControlTimer(ctx, step.ID, domain.ActionDone, 0); err != nil {
			return "", err
		}
		i := slices.IndexFunc(session.Timers, func(t domain.Timer) bool { return t.ID == step.ID })
		session.Timers[i].Status = domain.TimerDone
		if step = currentStep(session.Timers, now); step == nil {
			return "That was the last step. Enjoy your meal!", nil
		}
	}
	return s.read(ctx, session.RecipeID, step)
}

func (s *Voice) read(ctx context.Context, recipeID int64, step *domain.Timer) (string, error) {
	recipe, err := s.assistant.recipes.Get(ctx, recipeID)
	if err != nil {
		return "", err
	}
	for _, r := range recipe.Steps {
		if r.StepNum == step.StepNum {
			return fmt.Sprintf("Step %d: %s. %s", r.StepNum, r.Title, r.Text), nil
		}
	}
	return fmt.Sprintf("Step %d: %s.", step.StepNum, step.Label), nil
}

// currentStep prefers the running timer that ends first, then a paused one, then the first step that is not done.
func currentStep(timers []domain.Timer, now time.Time) *domain.Timer {
	var best *domain.Timer
	rank := map[string]int{domain.TimerRunning: 3, domain.TimerPaused: 2, domain.TimerIdle: 1}
	for i := range timers {
		t := &timers[i]
		if rank[t.Status] == 0 {
			continue
		}
		if best == nil || rank[t.Status] > rank[best.Status] ||
			(t.Status == domain.TimerRunning && best.Status == domain.TimerRunning && t.Remaining(now) < best.Remaining(now)) {
			best = t
		}
	}
	return best
}

func spokenTime(seconds int) string {
	if seconds <= 0 {
		return "time is up"
	}
	minutes, rest := seconds/60, seconds%60
	unit := func(n int, name string) string {
		if n == 1 {
			return "1 " + name
		}
		return fmt.Sprintf("%d %ss", n, name)
	}
	switch {
	case minutes == 0:
		return unit(rest, "second") + " left"
	case rest == 0 || minutes >= 10:
		return unit(minutes, "minute") + " left"
	}
	return unit(minutes, "minute") + " " + unit(rest, "second") + " left"
}
