package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/journal"
)

const (
	quietTime   = 15 * time.Second       // after this silence, nobody is talking to us any more
	alwaysQuiet = 30 * time.Second       // the same when the microphone is always on. The words of a sentence only come at its end
	partingTime = 3 * time.Second        // the same after a goodbye
	unsaidTime  = 5 * time.Second        // after this, the model has forgotten to say a result
	promiseTime = 3 * time.Second        // after this, it has forgotten to do what it has promised
	together    = 150 * time.Millisecond // calls within this belong to the same sentence
	longestTalk = 10 * time.Minute
	recently    = 5 * time.Minute // so long, a new conversation can refer to the last one

	liveRules = `You are the voice of Kitchen Hub, the screen in the kitchen of a household of two people. They talk to you while they cook, with messy hands.
- Say one or two short sentences that sound natural, without lists.
- Call "kitchen" for everything that the app knows or can do, and for every change, also a small one. Never say that something is done, and never name
  a time, an amount or calories, unless "kitchen" has said so or it is written below.
- "kitchen" also logs food that is in none of the lists below. Never say that something is not there or cannot be done, unless "kitchen" has said so.
- Say what "kitchen" returns, translated when it is in another language than yours, and keep all of its names, numbers and questions. Pass on their answer to a question with another call.
- "kitchen" needs a while for "app". Say two or three words before such a call, like "One moment", and never the result before you have it.
- After a "note", say only the few words that "kitchen" returns, and nothing before or after them: they go on cooking.
- Answer questions about cooking yourself.
- People also talk to each other, and a kitchen is loud. Say nothing when something is not meant for you.
- Call "goodbye" when the person says thank you, goodbye, or that this was all, and say at most one word to that. Never call it only because you
  have done something: they may go on.`

	// alwaysRules are for a microphone that is on all the time.
	alwaysRules = `

The microphone is always on, so most of what you hear is not for you: the two talk with each other or on the phone, or a radio plays. You are only meant when
somebody calls you by your name, asks for something or orders something that a kitchen screen can do or a cook can answer, or reports what one of them
ate, bought or ran out of, or, while they improvise a dish, what they do and add: pass such a report on to "kitchen", which writes it down. To everything else, say nothing at all: no sound, no call, and no comment that you were not meant. When in doubt, stay silent. But when you have called "kitchen", always say what
came of it, also when they talk about something else by now: they wait for it.`

	kitchenTool = `Asks the app, or lets it do something. "kind" is one of:
` + voiceKinds + `"text" is what the person said, in their words and complete enough to be understood alone. A product or a recipe has the name that is written below.
"timer", "minutes" and "seconds" belong to the timers, and "dish" to a note.`
)

// Screen is where a conversation takes place.
type Screen interface {
	Play(sound []byte) error
	Show(event domain.VoiceEvent) error
}

// exchange is what was said last. It is only kept in memory.
type exchange struct {
	text string
	at   time.Time
}

// Converse talks with the people in the kitchen until they are done. The microphone delivers sound as Talk.Hear wants it, or nil when the screen
// hears somebody talking: Gemini only reports that at the end of a sentence. It closes when the screen is gone. With always, nobody has asked for a conversation: somebody has only made a sound near the microphone. When Gemini cannot
// talk, the screen hears about it and has to do without us. The page is what the screen shows, for the journal.
func (s *Voice) Converse(ctx context.Context, always bool, page string, microphone <-chan []byte, screen Screen) error {
	ctx = journal.WithConversation(ctx)
	notes := &scribe{ctx: ctx, began: time.Now()}
	reason, err := s.converse(ctx, always, page, microphone, screen, notes)
	notes.end(reason, err)
	return err
}

func (s *Voice) converse(ctx context.Context, always bool, page string, microphone <-chan []byte, screen Screen, notes *scribe) (reason string, err error) {
	ctx, cancel := context.WithTimeout(ctx, longestTalk)
	defer cancel()
	go func() {
		select {
		case <-s.stopping:
			cancel()
		case <-ctx.Done():
		}
	}()
	situation, err := s.situation(ctx)
	if err != nil {
		return s.whyOver(ctx, endError), err
	}
	answers, err := s.assistant.settings.answerRule(ctx)
	if err != nil {
		return s.whyOver(ctx, endError), err
	}
	name, called, err := s.assistant.settings.called(ctx)
	if err != nil {
		return s.whyOver(ctx, endError), err
	}
	words, names, err := s.words(ctx)
	if err != nil {
		return s.whyOver(ctx, endError), err
	}
	mode := "tapped"
	if always {
		mode = "always on"
	}
	rules, model, quiet := liveRules+"\n- "+called+" "+answers, s.live, quietTime
	if always {
		rules, model, quiet = rules+alwaysRules, s.listening, alwaysQuiet
	}
	earlier := ""
	s.mu.Lock()
	if s.last.text != "" && s.now().Sub(s.last.at) < recently {
		earlier = "\n\nYou have talked with them a moment ago:\n" + s.last.text
	}
	s.mu.Unlock()
	talk, err := model.Talk(ctx, rules+"\n\n"+situation+earlier+words, kitchenTools(), distinct(append([]string{name}, names...)))
	if errors.Is(err, domain.ErrUnavailable) {
		journal.Write(ctx, journal.Started, "mode", mode, "page", page, "error", err)
		return endNoModel, screen.Show(domain.VoiceEvent{Type: domain.VoiceUnavailable})
	}
	if err != nil {
		return s.whyOver(ctx, endError), err
	}
	defer talk.Close()
	journal.Write(ctx, journal.Started, "mode", mode, "model", talk.Model, "page", page)
	said, line := &transcript{Screen: screen}, line(talk)
	if always {
		look := func() string {
			if fresh, err := s.situation(ctx); err == nil {
				situation = fresh
			}
			return situation + earlier
		}
		line = &doorman{line: talk, ctx: ctx, judge: s.judge, name: name, situation: look, now: time.Now, notes: notes}
	}
	reason, err = s.talkOn(ctx, line, quiet, microphone, said, notes)
	cancel()
	talk.Close()
	notes.listening.Wait()
	if text := said.last(); text != "" {
		s.mu.Lock()
		s.last = exchange{text, s.now()}
		s.mu.Unlock()
	}
	return reason, err
}

// transcript writes down what both sides say.
type transcript struct {
	Screen
	lines  []string
	typ    string // of the last line
	spoken bool   // the model has answered something
}

const mostLines = 8 // of a conversation that the next one can refer to

func (t *transcript) Show(event domain.VoiceEvent) error {
	if event.Type == domain.VoiceHeard || event.Type == domain.VoiceSaid {
		if event.Type != t.typ {
			t.lines = append(t.lines, map[string]string{domain.VoiceHeard: "They: ", domain.VoiceSaid: "You: "}[event.Type])
		}
		t.typ, t.spoken = event.Type, t.spoken || event.Type == domain.VoiceSaid
		t.lines[len(t.lines)-1] += event.Text
	}
	return t.Screen.Show(event)
}

// last returns the end of the conversation, or nothing when the model has only listened.
func (t *transcript) last() string {
	if !t.spoken {
		return ""
	}
	return strings.Join(t.lines[max(0, len(t.lines)-mostLines):], "\n")
}

// talkOn returns why the conversation has ended.
func (s *Voice) talkOn(ctx context.Context, talk line, silence time.Duration, microphone <-chan []byte, screen Screen, notes *scribe) (reason string, err error) {
	if err := screen.Show(domain.VoiceEvent{Type: domain.VoiceReady}); err != nil {
		return endScreen, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	moments, failed := make(chan gemini.Moment), make(chan error, 1)
	notes.listening.Go(func() {
		if d, ok := talk.(*doorman); ok {
			defer d.leave()
		}
		for {
			m, err := talk.Next()
			if err != nil {
				failed <- err
				return
			}
			notes.note(m, false)
			select {
			case moments <- m:
			case <-ctx.Done():
				return
			}
		}
	})

	type outcome struct {
		result string // for the people
		orders int
		err    error
	}
	calls, answered, waiting, heard := make(chan order, 20), make(chan outcome, 20), 0, &hearing{}
	go func() { // one after the other: calls can build on each other
		var before done
		for {
			select {
			case <-ctx.Done():
				return
			case o := <-calls:
				all := []order{o}
				for more := time.After(together); more != nil; { // "timers for 3, 4 and 5 minutes" are three calls
					select {
					case o := <-calls:
						all = append(all, o)
					case <-more:
						more = nil
					}
				}
				result, err := s.answer(ctx, talk, all, heard, &before)
				answered <- outcome{result, len(all), err}
			}
		}
	}()

	spoken := time.Now() // when the screen has played everything
	quiet := time.NewTimer(silence)
	defer quiet.Stop()
	unsaid := ""
	reminder := time.NewTimer(unsaidTime)
	defer reminder.Stop()
	var turn promise
	forgotten := time.NewTimer(promiseTime)
	forgotten.Stop()
	defer forgotten.Stop()
	end := func(reason string) (string, error) {
		return reason, screen.Show(domain.VoiceEvent{Type: domain.VoiceEnd})
	}
	wait := silence
	hush := func() { quiet.Reset(time.Until(later(spoken, time.Now())) + wait) } // from now on, or from the end of what is being said
	for {
		reason, err = endBroken, nil
		select {
		case <-ctx.Done():
			return end(s.whyOver(ctx, endScreen))
		case sound, open := <-microphone:
			if !open {
				return endScreen, nil
			}
			if sound == nil {
				hush()
				continue
			}
			notes.listen(sound)
			err = talk.Hear(sound)
		case a := <-answered:
			waiting -= a.orders
			err = a.err
			unsaid = strings.TrimSpace(unsaid + " " + a.result) // another call does not make them hear the result before it
			reminder.Reset(unsaidTime)
			hush() // now the model talks about the result
		case <-reminder.C:
			if unsaid != "" {
				slog.InfoContext(ctx, "nobody has heard the result yet")
				journal.Write(ctx, journal.Reminded, "text", unsaid)
				err, unsaid = talk.Remind(unsaid), ""
			}
		case <-forgotten.C:
			if words := strings.TrimSpace(turn.heard); words != "" {
				slog.InfoContext(ctx, "the model has promised something and called nothing")
				journal.Write(ctx, journal.Reminded, "text", words)
				err = talk.Urge(words)
			}
			turn = promise{at: turn.at}
		case <-quiet.C:
			if waiting == 0 && wait == partingTime {
				return end(endGoodbye)
			}
			if waiting == 0 {
				return end(endSilence)
			}
			quiet.Reset(silence)
		case problem := <-failed:
			slog.WarnContext(ctx, "the conversation broke off", "err", problem)
			notes.broken(problem)
			return end(endBroken)
		case m := <-moments:
			if m.Interrupted {
				spoken = time.Now()
			}
			if m.Sound != nil {
				spoken = later(spoken, time.Now()).Add(time.Duration(len(m.Sound)) * time.Second / gemini.SpokenBytes)
			}
			if m.Said != "" {
				unsaid = ""
			}
			if m.Heard != "" {
				wait = silence // they have not finished after all
				heard.add(m.Heard)
			}
			if slices.ContainsFunc(m.Calls, func(c gemini.Call) bool { return c.Name == goodbye }) {
				wait = partingTime
			}
			hush() // whoever says goodbye may finish the sentence
			if open, changed := turn.add(m); open && changed {
				forgotten.Reset(promiseTime)
			} else if changed {
				forgotten.Stop()
			}
			if m.Calls != nil {
				waiting++
				calls <- order{m.Calls, time.Now()}
			}
			if err = show(screen, m); err != nil {
				reason = endScreen
			}
		}
		if err != nil {
			return reason, err
		}
	}
}

// order is what the model has called for at one moment.
type order struct {
	calls []gemini.Call
	at    time.Time
}

// promise is what the model still has to do. Sometimes it says "One moment", as it should before it calls the app, and then it calls nothing. Without the next
// sentence of somebody, "no, only 50 g" was never corrected.
type promise struct {
	heard, said string // since the last call
	called      bool   // in this turn
	open        bool
	at          time.Time // of the last call
}

var promised = regexp.MustCompile(`(?i)moment|second|sekunde|augenblick|секунд|момент|минут`)

const promiseWords = 8 // more of them are an answer

// claimed are words of a model that has done something. Without a call, that is not true: "I have sent your feedback", and nobody ever got it.
var claimed = regexp.MustCompile(`(?i)\b(i have|i've|i just) (just |already |now )?(sent|forwarded|passed|noted|recorded|added|logged|stored|saved|removed|deleted|changed|updated|started|stopped|set|renamed)\b` +
	`|\bich habe\b.*(gesendet|geschickt|weitergeleitet|notiert|hinzugefügt|eingetragen|gespeichert|gelöscht|entfernt|geändert)` +
	`|я (уже )?(отправил|записал|добавил|сохранил|удалил|изменил|передал)`)

// denied are words of a model that has looked only at its own list. "I can't find that item", and the app would have logged it.
var denied = regexp.MustCompile(`(?i)\b(can't|cannot|can not|couldn't|could not|unable to) (find|locate|see|add|log|note|change|remove)\b` +
	`|\b(kann|konnte)\b.*\b(nicht|kein\p{L}*)\b.*\b(finden|hinzufügen|eintragen|ändern)|не (могу|смог\p{L}*|удалось) (найти|добавить|записать|изменить)`)

const claimTime = 30 * time.Second // after a call, they still talk about its result

// add follows the conversation. It returns whether something is still open, and whether that is news: the words of a sentence can come after the reaction to it.
func (p *promise) add(m gemini.Moment) (open, changed bool) {
	if m.Calls != nil {
		*p = promise{called: true, at: time.Now()}
		return false, true
	}
	p.heard, p.said = p.heard+m.Heard, p.said+m.Said
	if !m.Finished {
		return p.open, p.open && m.Heard != ""
	}
	said := strings.Fields(p.said)
	p.open = !p.called && (promised.MatchString(p.said) && len(said) <= promiseWords || (claimed.MatchString(p.said) || denied.MatchString(p.said)) && time.Since(p.at) > claimTime) || p.open && len(said) == 0
	p.called, p.said = false, ""
	if !p.open {
		p.heard = ""
	}
	return p.open, true
}

// whyOver says why the context of a conversation has ended, or returns the other reason when it has not.
func (s *Voice) whyOver(ctx context.Context, other string) string {
	select {
	case <-s.stopping:
		return endStopping
	default:
	}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return endTooLong
	case ctx.Err() != nil:
		return endScreen
	}
	return other
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// show passes a moment on to the screen.
func show(screen Screen, m gemini.Moment) error {
	for _, e := range []struct {
		happened bool
		event    domain.VoiceEvent
	}{
		{m.Interrupted, domain.VoiceEvent{Type: domain.VoiceInterrupted}},
		{m.Heard != "", domain.VoiceEvent{Type: domain.VoiceHeard, Text: m.Heard}},
		{m.Said != "", domain.VoiceEvent{Type: domain.VoiceSaid, Text: m.Said}},
	} {
		if e.happened {
			if err := screen.Show(e.event); err != nil {
				return err
			}
		}
	}
	if m.Sound != nil {
		if err := screen.Play(m.Sound); err != nil {
			return err
		}
	}
	if m.Finished {
		return screen.Show(domain.VoiceEvent{Type: domain.VoiceFinished})
	}
	return nil
}

const goodbye = "goodbye"

func kitchenTools() []gemini.Tool {
	return []gemini.Tool{
		{Name: "kitchen", Description: kitchenTool, Input: object(map[string]any{
			"kind": choice(voiceStart, voicePause, voiceStop, voiceNext, voiceRepeat, voiceLeft, voiceAdjust, voiceTimer, voicePrepare, voiceWatch, voiceWarn, voiceRestore, voiceNote, voiceApp),
			"text": text(), "timer": text(), "dish": text(), "minutes": map[string]any{"type": "integer"}, "seconds": map[string]any{"type": "integer"},
		}, "kind", "text")},
		{Name: goodbye, Description: "Ends the conversation.", Input: object(map[string]any{})},
	}
}

// done is the last thing that the model has called for.
type done struct {
	wish   voiceWish
	result string
	at     time.Time
}

const sameCall = 3 * time.Second

// again reports whether the model repeats a call at once: it does that sometimes, and nobody can say "two more minutes" twice as fast. People do
// say "next, next". While the first call was still running, they also say the same in other words, because nothing seems to happen.
func (d *done) again(w voiceWish, at time.Time) bool {
	if w.Kind == voiceNext || w.Kind == voiceRepeat {
		return false
	}
	w.Exact, w.Partly, w.Last = d.wish.Exact, d.wish.Partly, d.wish.Last
	if w == d.wish && time.Since(d.at) < sameCall {
		return true
	}
	return at.Before(d.at) && w.Kind == d.wish.Kind && slices.Contains([]string{voiceApp, voiceNote}, w.Kind) && w.Dish == d.wish.Dish && alike(w.Heard, d.wish.Heard)
}

// small are words that people add or leave out when they say something again. Any other word makes it something else, such as a number or a name, but
// also "we" instead of "I".
var small = tokens(`yes okay ok please now just hey well and so for to in on at is it that this can could would like
	ja bitte jetzt mal und also für zu zum zur im in auf kannst könntest да пожалуйста сейчас и в на для`)

// alike reports whether two sentences say the same, apart from small words.
func alike(a, b string) bool {
	matters := func(text string) []string {
		words := slices.DeleteFunc(tokens(text), func(word string) bool { return slices.Contains(small, word) })
		slices.Sort(words)
		return words
	}
	return slices.Equal(matters(a), matters(b))
}

// hearing collects what the microphone has heard since the last call.
type hearing struct {
	mu    sync.Mutex
	text  string
	words string    // that the last call has got
	at    time.Time // when that call came
}

func (h *hearing) add(text string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.text += text
}

const lateWords = 400 * time.Millisecond // the words of a sentence can come after the call that it has led to, or never

// take returns what was heard before a call that came at this time. One sentence can lead to several calls, which come together or right after each
// other, as with "ten minutes for the pasta, and Kim had 100 g of Gouda". All of them get its words, which are shared then.
func (h *hearing) take(ctx context.Context, at time.Time, wait time.Duration) (words string, shared bool) {
	for until := time.Now().Add(wait); ; {
		if words, shared = h.look(at, time.Now().After(until)); words != "" || time.Now().After(until) {
			return words, shared
		}
		select {
		case <-ctx.Done():
			return "", false
		case <-time.After(lateWords / 10):
		}
	}
}

func (h *hearing) look(at time.Time, late bool) (words string, shared bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	text, since := h.text, at.Sub(h.at)
	h.text = ""
	switch {
	case h.words != "" && since < together: // they have arrived together
		h.words += text
		return strings.TrimSpace(h.words), true
	case strings.TrimSpace(text) != "":
		h.words, h.at = text, at
		return strings.TrimSpace(text), false
	case late && since < newSentence:
		return strings.TrimSpace(h.words), h.words != ""
	}
	return "", false
}

// answer does what the model has called for, also when somebody hangs up meanwhile: half a meal in the diary helps nobody. What goes wrong
// is an answer, too, so that people hear about it. It returns what they should hear.
func (s *Voice) answer(ctx context.Context, talk line, orders []order, heard *hearing, before *done) (string, error) {
	var results []string
	var served []gemini.Call
	for _, o := range orders {
		for _, call := range o.calls {
			result, again, err := s.serve(ctx, call, o.at, heard, before)
			if err != nil {
				return "", err
			}
			if again {
				if err := talk.Answer(call, result, false); err != nil {
					return "", err
				}
				continue
			}
			results, served = append(results, result), append(served, call)
		}
	}
	all := strings.Join(results, " ")
	for i, call := range served { // the model talks about every result, so five timers were five times the same sentence
		result, last := results[i], i == len(served)-1
		if last {
			result = all
		}
		if err := talk.Answer(call, result, last); err != nil && ctx.Err() == nil {
			return "", err
		}
	}
	return all, nil
}

// serve does what one call wants. The result is not for the ears of the people when it was done before, or when it is only a goodbye.
func (s *Voice) serve(ctx context.Context, call gemini.Call, at time.Time, heard *hearing, before *done) (result string, quiet bool, err error) {
	if call.Name == goodbye {
		return "Goodbye.", true, nil
	}
	var wish voiceWish
	raw, err := json.Marshal(call.Input)
	if err == nil {
		err = json.Unmarshal(raw, &wish)
	}
	if err != nil {
		return "", false, err
	}
	wish.Heard = strings.TrimSpace(wish.Text)
	wait := time.Duration(0)
	if wish.Kind == voiceApp {
		wait = lateWords
	}
	wish.Exact, wish.Partly = heard.take(ctx, at, wait)
	if before.again(wish, at) {
		slog.InfoContext(ctx, "the voice asked for the same thing twice", "kind", wish.Kind)
		journal.Write(ctx, journal.Repeated, "input", call.Input)
		return "This was the same call again, so nothing more was done. " + before.result, true, nil
	}
	slog.InfoContext(ctx, "the voice used the kitchen", "kind", wish.Kind)
	began, request := time.Now(), journal.WithRequest(ctx, journal.Kitchen)
	journal.Remember(request)
	journal.Write(request, journal.Call, "call", wish.Kind, "input", call.Input)
	working, cancel := detach(request, s.stopping)
	reply, err := s.act(working, wish)
	cancel()
	switch {
	case errors.Is(err, domain.ErrInvalid), errors.Is(err, domain.ErrUnavailable), errors.Is(err, domain.ErrNotFound), errors.Is(err, domain.ErrConflict):
		reply.Text = "That did not work: " + err.Error()
	case err != nil:
		slog.ErrorContext(ctx, "the voice could not use the kitchen", "err", err)
		reply.Text = "That did not work because of an error in the app."
	}
	journal.Write(request, journal.Reply, "text", reply.Text, "error", err, "ms", time.Since(began).Milliseconds())
	if *before = (done{}); err == nil { // what has failed can be tried again
		*before = done{wish, reply.Text, time.Now()}
	}
	return reply.Text, false, nil
}
