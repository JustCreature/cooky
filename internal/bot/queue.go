package bot

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/JustCreature/cooky/internal/telegram"
)

// photoPause is how long the bot waits for another photo. An album arrives as one message per photo.
const photoPause = 1200 * time.Millisecond

// queue decides which messages have to wait for others. Only the loop that receives the messages uses it.
type queue struct {
	lanes  map[int64]<-chan struct{} // closed when the newest message in it is done
	newest map[int64]telegram.Message
	photos map[int64]*photos   // the newest ones of each chat; more may join
	asked  map[int64]time.Time // for feedback: a chat has sent /feedback, but no words yet
	albums map[int64]string    // the last one of each chat that came with feedback
	now    func() time.Time
}

func newQueue(now func() time.Time) *queue {
	return &queue{now: now, asked: map[int64]time.Time{}, albums: map[int64]string{}, lanes: map[int64]<-chan struct{}{}, newest: map[int64]telegram.Message{}, photos: map[int64]*photos{}}
}

// Lanes. A conversation has the number of its chat: "I bought everything" must count before the photos that follow it.
const (
	noLane    = -1 // commands do not depend on each other
	aisleLane = 0  // photos of aisles arrive in walking order, and Gemini may answer in any order
)

// turn is the place of a message, or of some photos, in the queue.
type turn struct {
	message telegram.Message
	photos  *photos // when the message has photos or a video: this and the ones that arrived with it
	ready   <-chan struct{}
	done    func() // lets the next message start; may be called more than once

	feedback bool   // it is about the app, whatever else it looks like
	heard    string // the words of a voice message
}

// String is how the turn appears in the history of the chat.
func (t *turn) String() string {
	if t.message.Voice != nil {
		return strings.TrimSpace("[a voice message] " + t.heard)
	}
	messages := []telegram.Message{t.message}
	if t.photos != nil {
		messages = t.photos.messages
	}
	photos, videos, text := 0, 0, ""
	for _, m := range messages {
		if m.Video != nil {
			videos++
		} else if len(m.Photo) > 0 {
			photos++
		}
		text = strings.TrimSpace(text + " " + m.Text + m.Caption)
	}
	for _, sent := range []struct {
		n    int
		kind string
	}{{videos, "video"}, {photos, "photo"}} {
		switch sent.n {
		case 0:
		case 1:
			text = "[1 " + sent.kind + "] " + text
		default:
			text = fmt.Sprintf("[%d %ss] %s", sent.n, sent.kind, text)
		}
	}
	return strings.TrimSpace(text)
}

// enter gives a message its turn. It returns nil when a photo joins the ones before it.
func (q *queue) enter(m telegram.Message) *turn {
	chat, lane := m.Chat.ID, m.Chat.ID
	if m.Caption == "" && m.Album != "" && m.Album == q.albums[chat] {
		return nil // one more screenshot for the same words
	}
	before := q.newest[chat]
	if m.Caption == "" && m.Album != "" && m.Album == before.Album && isCommand(before.Caption) {
		m.Caption = before.Caption // only the first photo of an album has it
	}
	q.newest[chat] = m
	t := &turn{message: m}
	command, text := splitCommand(m.Caption + m.Text) // a message has only one of them
	// Decided here, where messages are still in order. Commands run next to each other, and could be too late to end the wait.
	asked, waiting := q.asked[chat]
	delete(q.asked, chat)
	t.feedback = command == "/feedback" || waiting && command == "" && q.now().Sub(asked) <= feedbackTime
	if t.feedback {
		q.albums[chat] = m.Album
		if text == "" && m.Voice == nil {
			q.asked[chat] = q.now()
		}
	}
	switch {
	case t.feedback: // a screenshot of the app is neither a purchase nor something for the Media tab
	case command == "/aisle":
		lane = aisleLane
	case (len(m.Photo) > 0 || m.Video != nil) && command != "/memory":
		if q.photos[chat].join(m) {
			return nil
		}
		t.photos = &photos{messages: []telegram.Message{m}}
	case command != "" && command != "/fridge" && command != "/cook": // these two can be about the photos before them
		lane = noLane
	}
	if lane == chat {
		q.photos[chat] = t.photos
	}
	done := make(chan struct{})
	t.done = sync.OnceFunc(func() { close(done) })
	t.ready = q.lanes[lane]
	if t.ready == nil || lane == noLane {
		open := make(chan struct{})
		close(open)
		t.ready = open
	}
	q.lanes[lane] = done
	return t
}

func isCommand(text string) bool {
	command, _ := splitCommand(text)
	return command != ""
}

// photos are messages with photos or videos that arrived together.
type photos struct {
	mu       sync.Mutex
	messages []telegram.Message
	closed   bool
}

func (p *photos) join(m telegram.Message) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.messages = append(p.messages, m)
	}
	return !p.closed
}

// settle waits until no photo has joined for a moment. After that, none can join.
func (p *photos) settle(ctx context.Context) {
	for seen := 0; ; {
		pause(ctx, photoPause)
		p.mu.Lock()
		p.closed = len(p.messages) == seen || ctx.Err() != nil
		seen = len(p.messages)
		p.mu.Unlock()
		if p.closed {
			return
		}
	}
}
