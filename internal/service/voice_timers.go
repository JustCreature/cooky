package service

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// Timekeeper does what people say about timers: those of the steps of a recipe, and all others.
type Timekeeper struct {
	cooking *Cooking
	recipes *Recipes
	notes   *Improviser
	timers  *Timers

	lastRead atomic.Int64 // timer of the step that was read aloud last
}

// NewTimekeeper returns a Timekeeper service.
func NewTimekeeper(cooking *Cooking, recipes *Recipes, notes *Improviser, timers *Timers) *Timekeeper {
	return &Timekeeper{cooking: cooking, recipes: recipes, notes: notes, timers: timers}
}

// do changes timers and steps, and says what came of it. Reading is true when the instructions of a step are in the reply, in the language of the kitchen.
func (s *Timekeeper) do(ctx context.Context, wish voiceWish, l language) (reply string, reading bool, err error) {
	if wish.Kind == voiceTimer || wish.Kind == voiceWatch || wish.Kind == voicePrepare {
		reply, err = s.startTimer(ctx, wish, l)
		return reply, false, err
	}
	if wish.Kind == voiceRestore {
		reply, err = s.restore(ctx, wish, l)
		return reply, false, err
	}
	session, now, err := s.cooking.Active(ctx)
	if err != nil {
		return "", false, err
	}
	var steps []domain.Timer
	if session != nil {
		steps = session.Timers
	}
	reply, own, err := s.ownTimer(ctx, steps, wish, l)
	if own || err != nil {
		return reply, false, err
	}
	if session == nil {
		if wish.Kind == voiceStart {
			return l.say("How long should the timer run?"), false, nil
		}
		if saysName(wish.Timer) && !wish.meansAll() {
			return l.say("There is no timer %s.", strings.TrimSpace(wish.Timer)), false, nil
		}
		if improvising, _, err := s.notes.Meant(ctx, ""); improvising != nil || err != nil {
			return l.say("No timer is running."), false, err
		}
		return l.say("Nothing is cooking right now."), false, nil
	}
	reply, step, err := s.control(ctx, steps, now, wish, l)
	if err != nil || step == nil {
		return reply, false, err
	}
	instructions, err := s.read(ctx, session.RecipeID, step, l)
	return strings.TrimSpace(reply + " " + instructions), true, err
}

// restore brings back what somebody has stopped or removed by mistake.
func (s *Timekeeper) restore(ctx context.Context, wish voiceWish, l language) (string, error) {
	name := wish.Timer
	if wish.meansAllTimers() {
		name = ""
	}
	back, err := s.timers.Restore(ctx, name)
	if err != nil {
		return "", err
	}
	if len(back) == 0 {
		return l.say("No timer was removed lately."), nil
	}
	now, replies := s.timers.now(), make([]string, len(back))
	for i, t := range back {
		replies[i] = l.say("%s is back, %s.", t.Name, l.counted(t, now))
	}
	return strings.Join(replies, " "), nil
}

var openEnded = regexp.MustCompile(`(?i)open[\s-]*end|stopwatch|count(s|ing)? up|no end|without (an end|a time)|stoppuhr|hochz[aä]hl|ohne (ende|zeit)|offen|секундомер|без (конца|времени)`)

// startTimer starts or prepares a countdown or a stopwatch that does not belong to the recipe.
func (s *Timekeeper) startTimer(ctx context.Context, wish voiceWish, l language) (string, error) {
	lasts := wish.length()
	switch {
	case wish.Kind == voiceWatch && lasts > 0: // people call it that, but "three stopwatches for 20, 25 and 30 minutes" have to ring
		wish.Kind = voiceTimer
	case wish.Kind == voiceWatch:
	case wish.Kind == voicePrepare && lasts == 0 && (wish.Open || openEnded.MatchString(wish.Heard+" "+wish.Exact)):
	case lasts == 0:
		return l.say("How long should the timer run?"), nil
	}
	if nameless(wish.Timer) {
		wish.Timer = ""
	}
	timer, err := s.timers.Start(ctx, wish.Timer, lasts, wish.Kind == voicePrepare, 0)
	switch {
	case err != nil:
		return "", err
	case !timer.CountsDown() && timer.Paused():
		return l.say("Prepared: %s, which counts up. Say start when you need it.", timer.Name), nil
	case !timer.CountsDown():
		return l.say("Started: %s. It counts until you stop it.", timer.Name), nil
	case timer.Paused():
		return l.say("Prepared: %s, %s. Say start when you need it.", timer.Name, l.timeLeft(timer.Seconds)), nil
	default:
		return l.say("Started: %s, %s.", timer.Name, l.timeLeft(timer.Seconds)), nil
	}
}

var timerWords = tokens("timer stopwatch stoppuhr countdown minute min minuten second sec sekunde hour h stunde таймер секундомер минут минута минуты")

// nameless reports whether a name says nothing more than the time. "Stopwatch 20 minutes" is too long for the screen, and nobody has said it.
func nameless(name string) bool {
	return !slices.ContainsFunc(tokens(name), func(word string) bool {
		_, err := strconv.Atoi(word)
		return err != nil && !slices.Contains(timerWords, word)
	})
}

// ownTimer does what somebody wants with the timers that do not belong to the recipe. It returns false when one of its steps is meant.
func (s *Timekeeper) ownTimer(ctx context.Context, steps []domain.Timer, wish voiceWish, l language) (string, bool, error) {
	if wish.Kind == voiceNext || wish.Kind == voiceRepeat {
		return "", false, nil
	}
	timers, now, err := s.timers.List(ctx)
	if err != nil {
		return "", false, err
	}
	if few := wish.those(timers); len(few) > 0 && wish.control() {
		return s.allTimers(ctx, few, nil, wish, now, l)
	}
	if several := eachNamed(timers, wish.Timer); len(several) > 1 {
		return s.allTimers(ctx, several, nil, wish, now, l)
	}
	if wish.meansAll() {
		return s.allTimers(ctx, timers, steps, wish, now, l)
	}
	step := cmp.Or(soonest(steps, domain.TimerRunning, now), soonest(steps, domain.TimerPaused, now))
	said, known := saysName(wish.Timer) || wish.meantLength() > 0, false
	meant := named(timers, wish.Timer)
	if len(meant) == 0 {
		meant = lasting(timers, wish.meantLength(), now)
	}
	if len(meant) > 0 {
		timers, step, said, known = meant, nil, true, true
	} else {
		if meantStep(steps, wish.Timer, now) != nil {
			return "", false, nil
		}
		timers = slices.DeleteFunc(timers, func(t domain.KitchenTimer) bool { return !possible(wish.Kind, t, now) })
		if wish.Kind == voiceStart {
			step = s.waiting(steps, now)
		}
	}
	if len(timers) == 0 {
		return "", false, nil
	}

	var replies []string
	if wish.Kind == voiceLeft {
		for _, t := range timers {
			replies = append(replies, l.say("%s: %s.", t.Name, l.counted(t, now)))
		}
		if step != nil {
			replies = append(replies, l.say("%s: %s.", step.Label, l.timeLeft(step.Remaining(now))))
		}
		return strings.Join(replies, " "), true, nil
	}
	// Without a name, people mean what is over: "stop" is for all of those, and "two more minutes" for the only one.
	over := slices.DeleteFunc(slices.Clone(timers), func(t domain.KitchenTimer) bool { return !t.Over(now) })
	allOver := len(over) == len(timers)
	switch {
	case !said && (len(over) == 1 || len(over) > 1 && wish.Kind == voiceStop):
		timers, step = over, nil
	case !said && len(over) == 0 && step != nil && wish.Kind != voiceStart && step.Remaining(now) <= 0:
		return "", false, nil
	case known && allOver && wish.Kind == voiceStop:
	case len(timers) > 1, step != nil, said && !known: // never do something with another one than people have said
		names := make([]string, 0, len(timers)+1)
		for _, t := range timers {
			names = append(names, t.Name)
		}
		if step != nil {
			names = append(names, step.Label)
		}
		return l.say("Which one: %s?", strings.Join(names, ", ")), true, nil
	}
	for _, t := range timers {
		reply, err := s.changeTimer(ctx, t, wish, now, l)
		if err != nil {
			return "", true, err
		}
		replies = append(replies, reply)
	}
	return strings.Join(replies, " "), true, nil
}

// allTimers does the same with every timer, also with those of the recipe that run.
func (s *Timekeeper) allTimers(ctx context.Context, timers []domain.KitchenTimer, steps []domain.Timer, wish voiceWish, now time.Time, l language) (string, bool, error) {
	var replies []string
	for _, t := range timers {
		if !possible(wish.Kind, t, now) {
			continue
		}
		reply := l.say("%s: %s.", t.Name, l.counted(t, now))
		if wish.Kind != voiceLeft {
			var err error
			if reply, err = s.changeTimer(ctx, t, wish, now, l); err != nil {
				return "", true, err
			}
		}
		replies = append(replies, reply)
	}
	for _, step := range steps {
		if step.Status != domain.TimerRunning && (step.Status != domain.TimerPaused || wish.Kind != voiceStart && wish.Kind != voiceLeft) {
			continue
		}
		wish.Timer = step.Label
		reply, _, err := s.control(ctx, steps, now, wish, l)
		if err != nil {
			return "", true, err
		}
		replies = append(replies, reply)
	}
	if len(replies) == 0 {
		return l.say("No timer is running."), true, nil
	}
	return strings.Join(replies, " "), true, nil
}

var (
	allWords      = []string{"all", "alle", "every", "both", "beide", "все"}
	lengthPattern = regexp.MustCompile(`(\d+)[\s-]*(min|мин|se[ck]|сек)`)
)

// control reports whether the same can be done with several timers.
func (w voiceWish) control() bool {
	return w.Kind == voiceStop || w.Kind == voicePause || w.Kind == voiceStart || w.Kind == voiceLeft
}

// meansAll reports whether somebody means every timer. Some models write that into the name, and some leave it out: "stop all timers".
func (w voiceWish) meansAll() bool {
	if !w.control() {
		return false
	}
	if name := strings.Fields(plainWords(w.Timer)); w.All || len(name) > 0 {
		return w.All || slices.Contains(allWords, name[0])
	}
	heard := strings.Fields(plainWords(w.Heard))
	return slices.ContainsFunc(heard, func(word string) bool {
		at := slices.Index(heard, word)
		return slices.Contains(allWords, word) && slices.ContainsFunc(heard[at+1:min(at+3, len(heard))], func(next string) bool {
			return strings.HasPrefix(next, "timer") || strings.HasPrefix(next, "таймер")
		})
	})
}

// meansAllTimers reports whether the name of a timer is only a word for all of them.
func (w voiceWish) meansAllTimers() bool {
	name := strings.Fields(plainWords(w.Timer))
	return w.All || len(name) > 0 && slices.Contains(allWords, name[0])
}

var (
	everyone  = regexp.MustCompile(`(?i)(^|[^\p{L}])(all|alle|every|everything|все)([^\p{L}]|$)`)
	fewOfThem = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(?:those|these|the|last|other|die|diese|diesen|den|letzten|эти|последние) (two|three|four|2|3|4|zwei|drei|vier|beiden|два|две|три|четыре)|(both|beide|оба|обе))(?:[^\p{L}]+(\p{L}*)|$)`)
	fewWords  = map[string]int{"two": 2, "2": 2, "zwei": 2, "beiden": 2, "два": 2, "две": 2, "three": 3, "3": 3, "drei": 3, "три": 3, "four": 4, "4": 4, "vier": 4, "четыре": 4, "both": 2, "beide": 2, "оба": 2, "обе": 2}
	timeWords = regexp.MustCompile(`(?i)^(min|sec|sek|hour|stund|мин|сек|час)`)
)

// those returns the timers that somebody means with "those two" or "both", when there are more: those that the app has just talked about, or otherwise the
// newest ones. Models take all of them, or the wrong two, and a stopwatch with two minutes was lost.
func (w voiceWish) those(timers []domain.KitchenTimer) []domain.KitchenTimer {
	words := w.Heard + " " + w.Exact
	found := fewOfThem.FindStringSubmatch(words)
	if found == nil || timeWords.MatchString(found[3]) || everyone.MatchString(words) { // "the three minutes timer"
		return nil
	}
	few := fewWords[strings.ToLower(found[1]+found[2])]
	in := func(text string) []domain.KitchenTimer {
		return slices.DeleteFunc(slices.Clone(timers), func(t domain.KitchenTimer) bool {
			return !strings.Contains(" "+plainWords(text)+" ", " "+plainWords(t.Name)+" ")
		})
	}
	if few >= len(timers) || len(in(words)) > 1 { // "both of them, the eggs and the rice"
		return nil
	}
	if last := in(w.Last); len(last) == few {
		return last
	}
	return timers[len(timers)-few:]
}

// meantLength is the time by which somebody names a timer: "stop the one with 3 minutes". It is 0 when they do not.
func (w voiceWish) meantLength() time.Duration {
	if w.Kind != voiceStop && w.Kind != voicePause && w.Kind != voiceStart && w.Kind != voiceLeft {
		return 0 // there, the time says something else
	}
	if w.length() > 0 {
		return w.length()
	}
	for _, words := range []string{w.Timer, w.Heard} {
		if found := lengthPattern.FindStringSubmatch(strings.ToLower(words)); found != nil {
			count, _ := strconv.Atoi(found[1]) // the pattern allows only numbers
			if strings.HasPrefix(found[2], "min") || found[2] == "мин" {
				return time.Duration(count) * time.Minute
			}
			return time.Duration(count) * time.Second
		}
	}
	return 0
}

// lasting returns the timers that somebody names by their time: those that were set for it, or otherwise those that show about as much.
func lasting(timers []domain.KitchenTimer, length time.Duration, now time.Time) []domain.KitchenTimer {
	var set, shown []domain.KitchenTimer
	for _, t := range timers {
		switch left := time.Duration(t.Counted(now)) * time.Second; {
		case length <= 0:
		case t.EndsAt != nil && (t.EndsAt.Sub(t.StartedAt)-length).Abs() < time.Second:
			set = append(set, t)
		case (left - length).Abs() < time.Minute:
			shown = append(shown, t)
		}
	}
	if len(set) > 0 {
		return set
	}
	return shown
}

// possible reports whether somebody can mean a timer without its name: nobody starts what is running.
func possible(kind string, t domain.KitchenTimer, now time.Time) bool {
	switch kind {
	case voiceStart:
		return t.Paused()
	case voicePause:
		return !t.Paused() && !t.Over(now)
	case voiceWarn:
		return !t.Over(now)
	default:
		return true
	}
}

// waiting returns the step whose timer somebody can mean with "start": one that was paused, or the current one.
func (s *Timekeeper) waiting(steps []domain.Timer, now time.Time) *domain.Timer {
	if paused := soonest(steps, domain.TimerPaused, now); paused != nil {
		return paused
	}
	if step := s.current(steps); step != nil && step.Status == domain.TimerIdle && step.EstSec > 0 {
		return step
	}
	return nil
}

// changeTimer does something with one timer.
func (s *Timekeeper) changeTimer(ctx context.Context, t domain.KitchenTimer, wish voiceWish, now time.Time, l language) (string, error) {
	change := domain.TimerChange{}
	switch {
	case wish.Kind == voiceStart && t.Paused():
		change.Running = new(true)
		_, err := s.timers.Change(ctx, t.ID, change)
		return l.say("Started: %s, %s.", t.Name, l.counted(t, now)), err
	case wish.Kind == voiceStart && !t.Over(now):
		return l.say("%s is already running, %s.", t.Name, l.counted(t, now)), nil
	case wish.Kind == voicePause && t.Paused():
		return l.say("%s is paused, %s.", t.Name, l.counted(t, now)), nil
	case wish.Kind == voicePause && !t.Over(now):
		change.Running = new(false)
		_, err := s.timers.Change(ctx, t.ID, change)
		return l.say("Paused: %s, %s.", t.Name, l.counted(t, now)), err
	case wish.Kind == voiceStart, wish.Kind == voicePause:
		return l.say("%s: %s.", t.Name, l.counted(t, now)), nil
	case !t.CountsDown() && wish.Kind == voiceAdjust:
		return l.say("%s counts up, so it has no end.", t.Name), nil
	case !t.CountsDown() && wish.Kind == voiceWarn:
		switch counted := t.Counted(now); {
		case wish.length() <= 0:
			return l.say("After how much time should I tell you?"), nil
		case int(wish.length()/time.Second) <= counted:
			return l.say("%s has already counted %s.", t.Name, l.duration(counted)), nil
		}
		change.Warn = new(int(wish.length() / time.Second))
		_, err := s.timers.Change(ctx, t.ID, change)
		return l.say("I will tell you when %s has %s.", t.Name, l.duration(*change.Warn)), err
	case wish.Kind == voiceWarn:
		if reply := l.noWarning(t.Name, wish.length(), t.Counted(now)); reply != "" {
			return reply, nil
		}
		change.Warn = new(int(wish.length() / time.Second))
		_, err := s.timers.Change(ctx, t.ID, change)
		return l.say("I will tell you when %s has %s.", t.Name, l.timeLeft(*change.Warn)), err
	case wish.Kind == voiceAdjust && wish.length() == 0:
		return l.say("By how many minutes?"), nil
	case wish.Kind == voiceAdjust:
		t, err := s.timers.Change(ctx, t.ID, domain.TimerChange{AddSeconds: int(wish.length() / time.Second)})
		return l.say("%s: %s.", t.Name, l.counted(t, now)), err
	case !t.CountsDown() && !t.Paused() && !wish.removes(): // it stays on the screen, so that people can read the time
		s.timers.keep(t)
		change.Running = new(false)
		t, err := s.timers.Change(ctx, t.ID, change)
		return l.say("Stopped: %s, %s.", t.Name, l.counted(t, now)), err
	case t.CountsDown() && !t.Over(now):
		return l.say("Stopped: %s, %s.", t.Name, l.counted(t, now)), s.timers.Remove(ctx, t.ID)
	default:
		return l.say("%s is done.", t.Name), s.timers.Remove(ctx, t.ID)
	}
}

var removing = regexp.MustCompile(`(?i)\b(remove|delete|clear|dismiss|get rid)|entfern|lösch|удал|убер|убра`)

// removes reports whether nobody wants to see a stopwatch any more. "Remove all stopwatches" only stopped them, until somebody had said it twice.
func (w voiceWish) removes() bool { return w.Gone || removing.MatchString(w.Heard+" "+w.Exact) }

// noWarning says why nobody can hear about a timer when this much is left. It is empty when that works.
func (l language) noWarning(name string, before time.Duration, left int) string {
	switch {
	case before <= 0:
		return l.say("How much time should be left then?")
	case int(before/time.Second) >= left:
		return l.say("%s has less time than that: %s.", name, l.timeLeft(left))
	default:
		return ""
	}
}

// counted says what a timer shows: the time left of a countdown, or the time so far.
func (l language) counted(t domain.KitchenTimer, now time.Time) string {
	if t.CountsDown() {
		return l.timeLeft(t.Counted(now))
	}
	return l.duration(t.Counted(now))
}

var betweenNames = regexp.MustCompile(`(?i)\s*(?:,|&| and | und | и )\s*`)

// eachNamed returns the timers of a list, such as "Timer 2, Timer 3", or nothing when one of these names is not clear: "Salt and pepper" is one.
func eachNamed(timers []domain.KitchenTimer, names string) (each []domain.KitchenTimer) {
	for _, name := range betweenNames.Split(names, -1) {
		found := named(timers, name)
		if len(found) != 1 || slices.ContainsFunc(each, func(t domain.KitchenTimer) bool { return t.ID == found[0].ID }) {
			return nil
		}
		each = append(each, found[0])
	}
	return each
}

// named returns the timers with a name, as people say it: "the eggs" are "Eggs". The one with exactly this name goes before "Eggs 2".
func named(timers []domain.KitchenTimer, name string) []domain.KitchenTimer {
	var similar []domain.KitchenTimer
	if plainWords(name) == "" {
		return nil
	}
	for _, t := range timers {
		if plainWords(t.Name) == plainWords(name) {
			return []domain.KitchenTimer{t}
		}
		if soundsLike(t.Name, name) {
			similar = append(similar, t)
		}
	}
	return similar
}

// saysName reports whether somebody has said which timer they mean, and not only "the timer".
func saysName(said string) bool {
	return !slices.Contains([]string{"", "timer", "the timer", "der timer", "den timer"}, plainWords(said))
}

// meantStep returns the step whose name somebody has said, or nil. Of several, it is the one that needs somebody first.
func meantStep(steps []domain.Timer, name string, now time.Time) *domain.Timer {
	similar := slices.DeleteFunc(slices.Clone(steps), func(t domain.Timer) bool { return !soundsLike(t.Label, name) })
	if meant := cmp.Or(soonest(similar, domain.TimerRunning, now), soonest(similar, domain.TimerPaused, now)); meant != nil {
		return meant
	}
	for i, t := range similar {
		if t.Status == domain.TimerIdle || i == len(similar)-1 {
			return &similar[i]
		}
	}
	return nil
}

func soundsLike(name, said string) bool {
	name, said = plainWords(name), plainWords(said)
	return name != "" && said != "" && (strings.Contains(name, said) || strings.Contains(said, name))
}

// control changes the timers. Replies name the step, so that a misunderstanding is noticed at once.
// When it returns a step, that one has to be read aloud after the reply.
func (s *Timekeeper) control(ctx context.Context, timers []domain.Timer, now time.Time, wish voiceWish, l language) (string, *domain.Timer, error) {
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
func (s *Timekeeper) next(ctx context.Context, timers []domain.Timer, current *domain.Timer, now time.Time, l language) (string, *domain.Timer, error) {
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

func (s *Timekeeper) read(ctx context.Context, recipeID int64, step *domain.Timer, l language) (string, error) {
	recipe, err := s.recipes.Get(ctx, recipeID)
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
func (s *Timekeeper) current(timers []domain.Timer) *domain.Timer {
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
