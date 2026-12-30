package service

import (
	"cmp"
	"context"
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
}

// note writes down a moment. It is private when people never get to know of it.
func (s *scribe) note(m gemini.Moment, private bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.add(journal.Heard, m.Heard, private)
	s.add(journal.Said, m.Said, private)
	if m.Calls != nil || m.Finished || m.Interrupted {
		s.flush()
	}
	for _, call := range m.Calls {
		if private { // the others are written down when somebody works on them
			text, _ := call.Input["text"].(string)
			journal.Write(s.ctx, journal.Call, "call", call.Name, "text", text, "private", true)
		} else if call.Name != goodbye {
			s.calls++
		}
	}
	if m.Interrupted && !private {
		journal.Write(s.ctx, journal.Interrupted)
	}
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
	journal.Write(s.ctx, journal.Ended, "reason", reason, "calls", s.calls, "ms", time.Since(s.began).Milliseconds(), "error", cmp.Or(s.problem, err))
}
