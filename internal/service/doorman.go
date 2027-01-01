package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/journal"
)

const (
	newSentence = 2500 * time.Millisecond // after a longer pause, somebody says something else
	nextWords   = time.Second             // the words of one sentence come in pieces, and right after each other
	surelyMeant = 0.5                     // up to here, nothing happens, unless they say the name. Private talk had at most 0.16, questions that make sense at least 0.52
	surelyAsked = 0.8                     // the same when only the answer is known: good ones had at least 0.90, and "I do not make calls" 0.66
	resultTime  = 8 * time.Second         // after a result, the model talks about it
	mostHeard   = 400                     // characters that decide who is meant
	firstWords  = 25                      // characters that show what the model talks about

	someoneTalks = `A microphone in a kitchen is always on. Two people live there. A voice assistant called %q listens as well. It runs timers and the steps of a
recipe, changes recipes, keeps the shopping list, the fridge, the calendar and a food diary, writes down feedback about its app, knows the weather, and answers questions about cooking. It has no hands and knows
nothing else about the lives of the people. Its name can be written as it sounds.`
)

// line is a connection to a model that talks.
type line interface {
	Hear(sound []byte) error
	Answer(call gemini.Call, result string, aloud bool) error
	Remind(result string) error
	Urge(words string) error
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
	name      string        // of the assistant
	situation func() string // of the kitchen now: somebody can have started to cook in the middle of a conversation
	now       func() time.Time
	notes     *scribe // gets everything that the doorman does not let pass

	heard   string // what was said, but not passed on yet
	heardAt time.Time
	meant   verdict
	held    gemini.Moment // what the model says before we know the words that it reacts to
	over    bool          // the model has finished, so the next words are something new
	blind   time.Time     // when he has let something pass without the words that it reacts to. They can still come
	follows bool          // some of them have come
	heldAt  time.Time     // when the last part of that came
	owed    atomic.Pointer[debt]
	context string // the last things that were meant for the kitchen
}

// debt is a result that people wait for. Until then, the model may talk about it, whatever was said meanwhile.
type debt struct {
	result string
	until  time.Time
}

// Answer passes on the result of a call. People hear about it, also when they talk about something else by now.
func (d *doorman) Answer(call gemini.Call, result string, aloud bool) error {
	if aloud {
		d.owed.Store(&debt{result, d.now().Add(resultTime)})
	}
	return d.line.Answer(call, result, aloud)
}

// Remind passes on a result again.
func (d *doorman) Remind(result string) error {
	d.owed.Store(&debt{result, d.now().Add(resultTime)})
	return d.line.Remind(result)
}

// Urge asks for what the model has promised. It may do that, whatever was said meanwhile.
func (d *doorman) Urge(words string) error {
	d.owed.Store(&debt{"You have promised to do this, so do it now: " + words, d.now().Add(resultTime)})
	return d.line.Urge(words)
}

func (d *doorman) Next() (gemini.Moment, error) {
	m, err := d.line.Next()
	if err != nil {
		return m, err
	}
	nothing := gemini.Moment{Interrupted: m.Interrupted}
	owed := d.owed.Load()
	if owed != nil && d.now().After(owed.until) {
		owed = nil
	}
	if m.Heard != "" {
		if d.over || d.meant == undecided && d.now().Sub(d.heardAt) > newSentence {
			d.keep(d.heard, gemini.Moment{}) // nobody has reacted to it
			d.heard, d.meant, d.over = "", undecided, false
		}
		if d.now().Sub(d.heldAt) > newSentence {
			d.keep("", d.held)
			d.held = gemini.Moment{} // the words that belong to it have never come
		}
		more := d.follows && d.now().Sub(d.heardAt) < nextWords
		d.heard, d.heardAt, m.Heard = d.heard+m.Heard, d.now(), ""
		// The words of something that he has let pass already. The app needs them, when the model has only promised to do it.
		if d.meant == undecided && d.held.Said == "" && m.Said == "" && m.Calls == nil && d.now().Sub(d.blind) < newSentence && (more || d.whoIsMeant(d.heard) == forKitchen) {
			m.Heard, d.heard, d.follows = d.heard, "", true
			d.remember("They: ", m.Heard)
			return m, nil
		}
	}
	if d.meant == private && d.over && (m.Said != "" || m.Sound != nil || m.Calls != nil) {
		d.keep(d.heard, gemini.Moment{})
		d.meant, d.heard, d.over = undecided, "", false // the answer to private talk has ended, and this is something else
	}
	d.over = d.over || m.Finished || m.Interrupted
	if d.meant == undecided {
		d.held = gemini.Moment{
			Said: d.held.Said + m.Said, Sound: append(d.held.Sound, m.Sound...), Calls: append(d.held.Calls, m.Calls...),
			Finished: d.held.Finished || m.Finished,
		}
		if m.Interrupted {
			d.keep("", d.held)
			d.held = gemini.Moment{} // nobody will hear that any more
			return nothing, nil
		}
		d.heldAt = d.now()
		reacts := d.held.Said != "" || d.held.Sound != nil || d.held.Calls != nil
		late := d.heard == "" || d.now().Sub(d.heardAt) > newSentence // the words can come later than the answer to them, or never
		switch {
		case !reacts:
			d.held = gemini.Moment{}
			return nothing, nil
		case owed != nil && !late && len(d.held.Said) < firstWords && !d.held.Finished && d.held.Calls == nil:
			return nothing, nil // is it the result, or an answer to what was said meanwhile?
		case owed != nil && (late || d.held.Calls != nil || d.isResult(owed.result)):
			d.keep(d.heard, gemini.Moment{})
			d.meant, d.heard = forKitchen, ""
		case late && wishOf(d.held.Calls) != "":
			d.keep(d.heard, gemini.Moment{})
			d.meant, d.heard = d.whoIsMeant(wishOf(d.held.Calls)), ""
			d.passedBlindly()
		case late && !d.held.Finished:
			return nothing, nil
		case late: // no words will come any more
			d.keep(d.heard, gemini.Moment{})
			d.meant, d.heard = d.whoIsAnswered(d.held.Said), ""
			d.passedBlindly()
		default:
			d.meant = d.whoIsMeant(d.heard)
		}
		m, d.held = d.held, gemini.Moment{}
	}
	if d.meant == private {
		d.keep(d.heard, m)
		d.heard = ""
		for _, call := range m.Calls { // or the model waits for them
			if err := d.line.Answer(call, "Nothing was done, because nobody has talked with you. Stay silent.", false); err != nil {
				return m, err
			}
		}
		return nothing, nil
	}
	if m.Finished {
		d.owed.Store(nil)
	}
	m.Heard, d.heard = d.heard, ""
	d.remember("They: ", m.Heard)
	d.remember("Assistant: ", m.Said)
	return m, nil
}

func (d *doorman) passedBlindly() {
	if d.meant == forKitchen {
		d.blind, d.follows = d.now(), false
	}
}

// keep writes down for the journal what nobody else gets to know: private talk, and what the model would have said to it. Words with the name of the
// assistant were meant for it, also when the model has not reacted to them.
func (d *doorman) keep(heard string, m gemini.Moment) {
	if d.meant != private && calls(heard, d.name) {
		d.notes.note(gemini.Moment{Heard: heard, Finished: true}, false)
		heard = ""
	}
	m.Heard = heard
	d.notes.note(m, true)
}

// leave writes down what is left when the conversation ends.
func (d *doorman) leave() { d.keep(d.heard, d.held) }

func (d *doorman) remember(who, text string) {
	if text == "" {
		return
	}
	if !strings.HasPrefix(d.context[strings.LastIndex(d.context, "\n")+1:], who) {
		text = "\n" + who + text
	}
	d.context = lastOf(d.context+text, 2*mostHeard)
}

// wishOf returns what somebody has said, as the model repeats it in its calls.
func wishOf(calls []gemini.Call) string {
	for _, call := range calls {
		if text, ok := call.Input["text"].(string); ok && text != "" {
			return text
		}
	}
	return ""
}

// whoIsMeant asks the judge about what was said, unless somebody has said the name of the assistant.
func (d *doorman) whoIsMeant(heard string) verdict {
	if calls(heard, d.name) {
		slog.InfoContext(d.ctx, "somebody has called the assistant by its name")
		journal.Write(d.ctx, journal.Judged, "meant", "assistant", "by_name", true, "let_through", true)
		return forKitchen
	}
	return d.judged(fmt.Sprintf("Now somebody says: %q. Who is meant, at least by the end of it?", lastOf(strings.TrimSpace(heard), mostHeard)), surelyMeant)
}

// whoIsAnswered asks the judge about a sentence of which only the answer is known. Without an answer in words, nobody can say that the
// assistant was meant.
func (d *doorman) whoIsAnswered(answer string) verdict {
	if strings.TrimSpace(answer) == "" {
		journal.Write(d.ctx, journal.Judged, "meant", "nobody knows", "why", "only a sound")
		return private
	}
	return d.judged(fmt.Sprintf("Now somebody says something, but the words are missing. The assistant would answer: %q. Who was meant?", lastOf(strings.TrimSpace(answer), mostHeard)), surelyAsked)
}

// judged lets the judge answer a question. When it is not sure, or cannot answer, nobody was meant: people can say the name, but they cannot
// take back what the assistant has heard in their private talk.
func (d *doorman) judged(question string, limit float64) verdict {
	situation := d.around()
	if d.context != "" {
		situation += "\n\nThey have talked with it a moment ago:" + d.context
	}
	picks, err := d.judge.Choose(d.ctx, situation, map[string]gemini.Choice{"meant": {
		Question: question,
		Options: map[string]string{
			"assistant": "The assistant: a question or an order that it can fulfil, or a report about what they ate, bought, need or ran out of, or what its app does wrong or cannot do yet, which it writes down",
			"other":     "The other person, somebody on the phone, or nobody: private talk, a request that needs hands, a radio",
		},
	}})
	if err != nil {
		slog.WarnContext(d.ctx, "nobody knows who was meant", "err", err)
		journal.Write(d.ctx, journal.Judged, "meant", "nobody knows", "error", err)
		return private
	}
	slog.InfoContext(d.ctx, "somebody has talked near the microphone", "meant", picks["meant"].Option, "confidence", picks["meant"].Confidence)
	passes := picks["meant"].Option == "assistant" && picks["meant"].Confidence > limit
	journal.Write(d.ctx, journal.Judged, "meant", picks["meant"].Option, "confidence", picks["meant"].Confidence, "limit", limit, "let_through", passes)
	if passes {
		return forKitchen
	}
	return private
}

func (d *doorman) around() string { return fmt.Sprintf(someoneTalks, d.name) + "\n" + d.situation() }

// calls reports whether somebody says a name: "Jay, how long do eggs take?"
func calls(said, name string) bool {
	return name != "" && strings.Contains(" "+plainWords(said)+" ", " "+plainWords(name)+" ")
}

// isResult reports whether the model talks about a result of the app, and not about the talk of the people that came at the same time.
func (d *doorman) isResult(result string) bool {
	picks, err := d.judge.Choose(d.ctx, fmt.Sprintf("%s\nThe app has just told the assistant: %q\nAt the same time, somebody has said: %q", fmt.Sprintf(someoneTalks, d.name), lastOf(result, mostHeard), lastOf(d.heard, mostHeard)),
		map[string]gemini.Choice{"about": {
			Question: fmt.Sprintf("Now the assistant says: %q. What is that about?", d.held.Said),
			Options:  map[string]string{"result": "What the app has told it", "talk": "What somebody has said"},
		}})
	return err != nil || picks["about"].Option != "talk"
}

// lastOf returns the end of a text.
func lastOf(text string, length int) string {
	letters := []rune(text)
	return string(letters[max(0, len(letters)-length):])
}
