package service

import (
	"cmp"
	"context"
	"encoding/binary"
	"math"
	"sync"
	"time"

	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/journal"
)

// Why a conversation has ended.
const (
	endSilence  = "silence"
	endGoodbye  = "goodbye"
	endScreen   = "the screen is gone"
	endBroken   = "the connection broke"
	endTooLong  = "too long"
	endStopping = "the app stops"
	endNoModel  = "no model"
	endError    = "error"
)

const soundBytes = 32_000 // of a second from the microphone: 16 bit at 16 kHz

// scribe writes down for the journal what both sides say in a conversation. The words come in pieces, so he waits until a sentence is complete. They
// come from the connection to the model, while the conversation can end at any time.
type scribe struct {
	ctx   context.Context //nolint:containedctx // he lives as long as the conversation
	began time.Time

	listening sync.WaitGroup // to the model

	mu      sync.Mutex
	kind    string // journal.Heard or journal.Said
	text    string
	private bool
	calls   int   // of the kitchen
	problem error // that has broken the connection
	spoken  bool  // somebody has said something since the last turn of the model
	called  bool  // and the model has called the kitchen because of it

	sound   int // bytes from the microphone
	loudest int // of its samples. 0 is a microphone that gives nothing at all
}

// listen measures what comes from the microphone. Three conversations began with somebody who spoke and was not heard, and nobody knew whether any sound had arrived.
func (s *scribe) listen(sound []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sound += len(sound)
	for i := 0; i+1 < len(sound); i += 2 {
		sample := int(int16(binary.LittleEndian.Uint16(sound[i:]))) //nolint:gosec // these are the same 16 bits
		s.loudest = max(s.loudest, sample, -sample)
	}
}

// note writes down a moment. It is private when people never get to know of it.
func (s *scribe) note(m gemini.Moment, private bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.add(journal.Heard, m.Heard, private)
	s.add(journal.Said, m.Said, private)
	s.spoken = s.spoken || !private && m.Heard+m.Said != ""
	if m.Calls != nil || m.Finished || m.Interrupted {
		s.flush()
	}
	for _, call := range m.Calls {
		if private { // the others are written down when somebody works on them
			text, _ := call.Input["text"].(string)
			journal.Write(s.ctx, journal.Call, "call", call.Name, "text", text, "private", true)
		} else if call.Name != goodbye {
			s.calls++
			s.called = true
		}
	}
	if m.Interrupted && !private {
		journal.Write(s.ctx, journal.Interrupted)
	}
	if (m.Finished || m.Interrupted) && !private {
		s.turn()
	}
}

// turn ends a turn of the model. Without a call, feedback can be about the conversation: the model has given an answer of its own, or none at all.
func (s *scribe) turn() {
	if s.spoken && !s.called {
		journal.Remember(s.ctx)
	}
	s.spoken, s.called = false, false
}

func (s *scribe) add(kind, text string, private bool) {
	if text == "" {
		return
	}
	if kind != s.kind || private != s.private {
		s.flush()
	}
	s.kind, s.private = kind, private
	s.text += text
}

func (s *scribe) flush() {
	if s.text != "" {
		journal.Write(s.ctx, s.kind, "text", s.text, "private", s.private)
	}
	s.text = ""
}

func (s *scribe) broken(problem error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.problem = problem
}

// end writes down why the conversation has ended.
func (s *scribe) end(reason string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flush()
	s.turn()
	journal.Write(s.ctx, journal.Ended, "reason", reason, "calls", s.calls, "ms", time.Since(s.began).Milliseconds(), "error", cmp.Or(s.problem, err),
		"sound_ms", s.sound*1000/soundBytes, "loudest_percent", 100*s.loudest/math.MaxInt16)
}
