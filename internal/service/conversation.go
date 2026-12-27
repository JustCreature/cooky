package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/gemini"
)

const (
	quietTime   = 15 * time.Second // after this silence, nobody is talking to us any more
	partingTime = 3 * time.Second  // the same after a goodbye
	longestTalk = 10 * time.Minute

	liveRules = `You are the voice of Kitchen Hub, the screen in the kitchen of a household of two people. They talk to you while they cook, with messy hands.
- Speak the language of the person, and change it when they do. One or two short sentences that sound natural, without lists.
- Call "kitchen" for everything that the app knows or can do, and for every change, also a small one. Never say that something is done, and never name
  a time, an amount or calories, unless "kitchen" has said so or it is written below.
- Say what "kitchen" returns in the language of the person, and keep all of its names, numbers and questions. Pass on their answer to a question with another call.
- "kitchen" needs a while for "app". Say two or three words before such a call, like "One moment", and never the result before you have it.
- Answer questions about cooking yourself.
- People also talk to each other, and a kitchen is loud. Say nothing when something is not meant for you.
- Call "goodbye" when the person says thank you, goodbye, or that this was all, and say at most one word to that. Never call it only because you
  have done something: they may go on.`

	kitchenTool = `Asks the app, or lets it do something. "kind" is one of:
` + voiceKinds + `"text" is what the person said, in their words and complete enough to be understood alone. For "task" it is only the task.
"minutes" belongs to "adjust", and "language" is the language of the person, like "en" or "de".`
)

// Screen is where a conversation takes place.
type Screen interface {
	Play(sound []byte) error
	Show(event domain.VoiceEvent) error
}

// Converse talks with the people in the kitchen until they are done. The microphone delivers sound as Talk.Hear wants it, and closes when the screen is gone.
// What was said together with the wake word comes first. When Gemini cannot talk, the screen gets a written answer to that, and has to do the rest without us.
func (s *Voice) Converse(ctx context.Context, first string, microphone <-chan []byte, screen Screen) error {
	ctx, cancel := context.WithTimeout(ctx, longestTalk)
	defer cancel()
	go func() {
		select {
		case <-s.stopping:
			cancel()
		case <-ctx.Done():
		}
	}()

	var done domain.VoiceReply
	var err error
	if first != "" { // at once, because an answer without a conversation can take a while
		if err = screen.Show(domain.VoiceEvent{Type: domain.VoiceHeard, Text: first}); err != nil {
			return err
		}
	}
	// A timer has to stop at once, so nobody waits for a connection first.
	if _, known := phrase(first); known {
		if done, err = s.Say(ctx, first, nil); err != nil {
			return err
		}
	}
	situation, err := s.situation(ctx)
	if err != nil {
		return err
	}
	talk, err := s.live.Talk(ctx, liveRules+"\n\n"+situation, kitchenTools())
	if errors.Is(err, domain.ErrUnavailable) {
		return s.withoutTalking(ctx, first, done, screen)
	}
	if err != nil {
		return err
	}
	defer talk.Close()
	switch {
	case done.Text != "":
		err = talk.Tell(fmt.Sprintf("I said %q, and the app has done that already. Its answer, for you to say: %s", first, done.Text))
	case first != "":
		err = talk.Tell(first)
	}
	if err != nil {
		return err
	}
	return s.talkOn(ctx, talk, microphone, screen)
}

// withoutTalking answers what was said together with the wake word, if anything.
func (s *Voice) withoutTalking(ctx context.Context, first string, done domain.VoiceReply, screen Screen) error {
	if first == "" {
		return screen.Show(domain.VoiceEvent{Type: domain.VoiceUnavailable})
	}
	if done.Text == "" {
		var err error
		if done, err = s.Say(ctx, first, nil); err != nil {
			return err
		}
	}
	return screen.Show(domain.VoiceEvent{Type: domain.VoiceAnswered, Text: done.Text, Language: done.Language})
}

func (s *Voice) talkOn(ctx context.Context, talk *gemini.Talk, microphone <-chan []byte, screen Screen) error {
	if err := screen.Show(domain.VoiceEvent{Type: domain.VoiceReady}); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	moments, failed := make(chan gemini.Moment), make(chan error, 1)
	go func() {
		for {
			m, err := talk.Next()
			if err != nil {
				failed <- err
				return
			}
			select {
			case moments <- m:
			case <-ctx.Done():
				return
			}
		}
	}()

	calls, answered, waiting := make(chan []gemini.Call, 20), make(chan error, 20), 0
	go func() { // one after the other: calls can build on each other
		for {
			select {
			case <-ctx.Done():
				return
			case list := <-calls:
				answered <- s.answer(ctx, talk, list)
			}
		}
	}()

	spoken := time.Now() // when the screen has played everything
	quiet := time.NewTimer(quietTime)
	defer quiet.Stop()
	end := func() error { return screen.Show(domain.VoiceEvent{Type: domain.VoiceEnd}) }
	wait := quietTime
	for {
		var err error
		select {
		case <-ctx.Done():
			return end()
		case sound, open := <-microphone:
			if !open {
				return nil
			}
			err = talk.Hear(sound)
		case err = <-answered:
			waiting--
			quiet.Reset(time.Until(spoken) + wait) // now the model talks about the result
		case <-quiet.C:
			if waiting == 0 {
				return end()
			}
			quiet.Reset(quietTime)
		case problem := <-failed:
			slog.WarnContext(ctx, "the conversation broke off", "err", problem)
			return end()
		case m := <-moments:
			if m.Interrupted {
				spoken = time.Now()
			}
			if m.Sound != nil {
				spoken = later(spoken, time.Now()).Add(time.Duration(len(m.Sound)) * time.Second / gemini.SpokenBytes)
			}
			if m.Heard != "" {
				wait = quietTime // they have not finished after all
			}
			if slices.ContainsFunc(m.Calls, func(c gemini.Call) bool { return c.Name == goodbye }) {
				wait = partingTime
			}
			if m.Heard != "" || m.Said != "" || m.Sound != nil || m.Interrupted || m.Calls != nil {
				quiet.Reset(time.Until(spoken) + wait) // whoever says goodbye may finish the sentence
			}
			if m.Calls != nil {
				waiting++
				calls <- m.Calls
			}
			err = show(screen, m)
		}
		if err != nil {
			return err
		}
	}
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
			"kind": choice(voiceStart, voiceStop, voiceNext, voiceRepeat, voiceLeft, voiceAdjust, voiceShopping, voiceTask, voiceApp),
			"text": text(), "minutes": map[string]any{"type": "integer"}, "language": text(),
		}, "kind", "text", "language")},
		{Name: goodbye, Description: "Ends the conversation.", Input: object(map[string]any{})},
	}
}

// answer does what the model has called for, also when somebody hangs up meanwhile: half a meal in the diary helps nobody. What goes wrong is an answer, too, so that people hear about it.
func (s *Voice) answer(ctx context.Context, talk *gemini.Talk, calls []gemini.Call) error {
	for _, call := range calls {
		if call.Name == goodbye {
			if err := talk.Answer(call, "Goodbye."); err != nil {
				return err
			}
			continue
		}
		var wish voiceWish
		raw, err := json.Marshal(call.Input)
		if err == nil {
			err = json.Unmarshal(raw, &wish)
		}
		if err != nil {
			return err
		}
		wish.Heard = strings.TrimSpace(wish.Text)
		slog.InfoContext(ctx, "the voice used the kitchen", "kind", wish.Kind)
		working, cancel := detach(ctx, s.stopping)
		reply, err := s.act(working, wish)
		cancel()
		switch {
		case errors.Is(err, domain.ErrInvalid), errors.Is(err, domain.ErrUnavailable), errors.Is(err, domain.ErrNotFound), errors.Is(err, domain.ErrConflict):
			reply.Text = "That did not work: " + err.Error()
		case err != nil:
			slog.ErrorContext(ctx, "the voice could not use the kitchen", "err", err)
			reply.Text = "That did not work because of an error in the app."
		}
		if err := talk.Answer(call, reply.Text); err != nil && ctx.Err() == nil {
			return err
		}
	}
	return nil
}
