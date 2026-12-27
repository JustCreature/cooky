package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/JustCreature/cooky/internal/gemini"
)

const (
	newSentence = 2500 * time.Millisecond // after a longer pause, somebody says something else
	resultTime  = 8 * time.Second         // after a result, the model talks about it
	mostHeard   = 400                     // characters that decide who is meant

	someoneTalks = `A microphone in a kitchen is always on. Two people live there. A voice assistant called "Kitchen" listens as well. It runs timers and the steps of a
recipe, keeps the shopping list, the fridge, the calendar and a food diary, and answers questions about cooking. It has no hands and knows
nothing else about the lives of the people.`
)

// line is a connection to a model that talks.
type line interface {
	Hear(sound []byte) error
	Answer(call gemini.Call, result string, aloud bool) error
	Next() (gemini.Moment, error)
}

// verdict says who was meant by what somebody has said.
type verdict int

const (
	undecided verdict = iota // the model has not reacted yet
	forKitchen
	private
)

// doorman stands between a microphone that is always on and the model. The model is allowed to stay silent, but too often it answers when people talk
// with each other. So the doorman lets an answer pass only when somebody has meant the kitchen. From everything else, he returns empty moments.
type doorman struct {
	line
	ctx       context.Context //nolint:containedctx // he lives as long as the conversation
	judge     *gemini.Judge
	situation string
	now       func() time.Time

	heard   string // what was said, but not passed on yet
	heardAt time.Time
	meant   verdict
	held    gemini.Moment // what the model says before we know the words that it reacts to
	over    bool          // the model has finished, so the next words are something new
	owed    atomic.Int64  // until when the model may talk about a result, whatever was said meanwhile, in milliseconds
	context string        // the last things that were meant for the kitchen
}

// Answer passes on the result of a call. People hear about it, also when they talk about something else by now.
func (d *doorman) Answer(call gemini.Call, result string, aloud bool) error {
	if aloud {
		d.owed.Store(d.now().Add(resultTime).UnixMilli())
	}
	return d.line.Answer(call, result, aloud)
}

func (d *doorman) Next() (gemini.Moment, error) {
	m, err := d.line.Next()
	if err != nil {
		return m, err
	}
	nothing := gemini.Moment{Interrupted: m.Interrupted}
	if m.Heard != "" {
		if d.over || d.meant == undecided && d.now().Sub(d.heardAt) > newSentence {
			d.heard, d.meant, d.over = "", undecided, false
		}
		d.heard, d.heardAt, m.Heard = d.heard+m.Heard, d.now(), ""
	}
	d.over = d.over || m.Finished || m.Interrupted
	if d.meant == undecided {
		d.held = gemini.Moment{
			Said: d.held.Said + m.Said, Sound: append(d.held.Sound, m.Sound...), Calls: append(d.held.Calls, m.Calls...),
			Finished: d.held.Finished || m.Finished, Interrupted: m.Interrupted,
		}
		reacts := d.held.Said != "" || d.held.Sound != nil || d.held.Calls != nil
		switch {
		case !reacts:
			d.held = gemini.Moment{}
			return nothing, nil
		case d.now().UnixMilli() < d.owed.Load():
			d.meant, d.heard = forKitchen, "" // the result, and not an answer to what was said meanwhile
		case d.heard == "":
			return nothing, nil // the words can come later than the answer to them
		default:
			d.meant = d.whoIsMeant()
		}
		m, d.held = d.held, gemini.Moment{}
	}
	if d.meant == private {
		for _, call := range m.Calls { // or the model waits for them
			if err := d.line.Answer(call, "Nothing was done, because nobody has talked with you. Stay silent.", false); err != nil {
				return m, err
			}
		}
		return nothing, nil
	}
	if m.Finished {
		d.owed.Store(0)
	}
	m.Heard, d.heard = d.heard, ""
	d.remember("They: ", m.Heard)
	d.remember("Assistant: ", m.Said)
	return m, nil
}

func (d *doorman) remember(who, text string) {
	if text == "" {
		return
	}
	if !strings.HasPrefix(d.context[strings.LastIndex(d.context, "\n")+1:], who) {
		text = "\n" + who + text
	}
	d.context = lastOf(d.context+text, 2*mostHeard)
}

// whoIsMeant asks the judge. When nobody can tell, the model has decided it by answering.
func (d *doorman) whoIsMeant() verdict {
	situation := someoneTalks + "\n" + d.situation
	if d.context != "" {
		situation += "\n\nThey have talked with it a moment ago:" + d.context
	}
	picks, err := d.judge.Choose(d.ctx, situation, map[string]gemini.Choice{"meant": {
		Question: fmt.Sprintf("Now somebody says: %q. Who is meant, at least by the end of it?", lastOf(strings.TrimSpace(d.heard), mostHeard)),
		Options: map[string]string{
			"assistant": "The assistant: a question or an order that it can fulfil, or a report about what they ate, bought or ran out of, which it writes down",
			"other":     "The other person, somebody on the phone, or nobody: private talk, a request that needs hands, a radio",
		},
	}})
	if err != nil {
		slog.WarnContext(d.ctx, "nobody knows who was meant", "err", err)
		return forKitchen
	}
	slog.InfoContext(d.ctx, "somebody has talked near the microphone", "meant", picks["meant"].Option, "confidence", picks["meant"].Confidence)
	if picks["meant"].Option == "other" {
		return private
	}
	return forKitchen
}

// lastOf returns the end of a text.
func lastOf(text string, length int) string {
	letters := []rune(text)
	return string(letters[max(0, len(letters)-length):])
}
