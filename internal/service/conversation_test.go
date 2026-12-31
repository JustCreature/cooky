package service

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/gemini"
)

// quietLine is a model that only reports what it has heard.
type quietLine struct{ moments chan gemini.Moment }

func (quietLine) Hear([]byte) error                      { return nil }
func (quietLine) Answer(gemini.Call, string, bool) error { return nil }
func (quietLine) Remind(string) error                    { return nil }
func (quietLine) Urge(string) error                      { return nil }
func (l quietLine) Next() (gemini.Moment, error)         { return <-l.moments, nil }

type lastEvent struct{ typ string }

func (*lastEvent) Play([]byte) error { return nil }
func (s *lastEvent) Show(e domain.VoiceEvent) error {
	s.typ = e.Type
	return nil
}

// A conversation ended right after somebody had said something, because only the voice of the model counted.
func TestAConversationEndsWhenEverybodyIsQuiet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		line, microphone, screen, begun := quietLine{make(chan gemini.Moment)}, make(chan []byte), &lastEvent{}, time.Now()
		go func() {
			time.Sleep(20 * time.Second)
			line.moments <- gemini.Moment{Heard: "We need butter."}
			time.Sleep(25 * time.Second)
			microphone <- nil // somebody is talking, at 45 s
			time.Sleep(5 * time.Second)
			microphone <- []byte{1, 2} // and only makes noise now
		}()
		if reason, err := (&Voice{}).talkOn(t.Context(), line, 30*time.Second, microphone, screen, &scribe{ctx: t.Context()}); err != nil || reason != endSilence {
			t.Fatalf("ended because of %s, %v", reason, err)
		}
		if took := time.Since(begun); took != 75*time.Second || screen.typ != domain.VoiceEnd {
			t.Errorf("the conversation ended after %s with %q, want 30 s after the last words", took, screen.typ)
		}
		close(line.moments)
	})
}
