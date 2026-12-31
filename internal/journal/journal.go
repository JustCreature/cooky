// Package journal writes down what people ask for, what becomes of it, and what they change by hand, so that we can find out later why something went
// wrong. Every day has a file with one JSON object per line. They stay on this computer.
//
// The journal travels in the context, together with the ids of the conversation and the request, like the span of a tracing library. So everybody can
// write what they know, and it is clear what belongs together. Without a journal in the context, nothing happens. An error only gets into the log:
// the kitchen works without a journal.
package journal

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/JustCreature/cooky/internal/images"
)

// Kinds of events.
const (
	Started     = "conversation started"
	Ended       = "conversation ended"
	Heard       = "heard" // the real words of the people
	Said        = "said"  // by the voice model, aloud
	Interrupted = "interrupted"
	Judged      = "judged" // who was meant
	Call        = "call"   // of the voice model, which has understood something
	Repeated    = "repeated call"
	Reminded    = "reminded" // of a result that nobody has heard, or of something that the model has promised
	Message     = "message"  // in the chat
	Understood  = "understood"
	Used        = "app" // the assistant calls an endpoint
	Reply       = "reply"
	Asked       = "gemini"
	Seen        = "photo"
	Facts       = "open food facts"
	Stored      = "stored" // a product that was on a photo
	Changed     = "by hand"
	Feedback    = "feedback"
)

// Kitchen is the place of everything that does not come from a chat.
const Kitchen = "kitchen"

const (
	photoDir    = "photos"
	longestSide = 1600 // pixels of a photo, so that small print stays readable
	mostText    = 4000 // characters of an answer
	often       = time.Hour
)

// Journal is where the events go.
type Journal struct {
	Dir     string
	Zone    *time.Location // decides when a new day starts
	Now     func() time.Time
	Days    int      // how long the files are kept
	Private bool     // keep also the words of talk that was not meant for the assistant
	Secrets []string // what must never get into a file, not even in the text of an error

	mu         sync.Mutex
	asked      map[string][2]Subject // the last one of each place, and the one before
	complained time.Time
	closed     bool
}

// Subject is what feedback can be about: a request, the conversation that it belongs to, or a conversation in which nothing was asked of the app.
type Subject struct{ Conversation, Request string }

// thread is what the events of a context have in common.
type thread struct {
	journal                      *Journal
	conversation, request, place string
}

type key struct{}

// Into lets everything that happens in a context write into the journal.
func (j *Journal) Into(ctx context.Context) context.Context {
	if j == nil || of(ctx).journal != nil {
		return ctx
	}
	return context.WithValue(ctx, key{}, thread{journal: j})
}

func of(ctx context.Context) thread {
	t, _ := ctx.Value(key{}).(thread)
	return t
}

// WithConversation gives a conversation its id. The requests in it get their own.
func WithConversation(ctx context.Context) context.Context {
	return context.WithValue(ctx, key{}, thread{journal: of(ctx).journal, conversation: newID()})
}

// WithRequest gives a request its id, unless it has one already. The place is a chat, or Kitchen.
func WithRequest(ctx context.Context, place string) context.Context {
	t := of(ctx)
	if t.request != "" {
		return ctx
	}
	t.request, t.place = newID(), place
	return context.WithValue(ctx, key{}, t)
}

func newID() string {
	id := make([]byte, 4)
	_, _ = rand.Read(id) // never fails
	return hex.EncodeToString(id)
}

// Remember makes the request of this context, or the conversation when it is not about a request, the last one of its place, so that feedback can be
// about it. A conversation goes on after its requests, so it does not replace one of its own.
func Remember(ctx context.Context) {
	t := of(ctx)
	if t.journal == nil {
		return
	}
	if t.conversation != "" {
		t.place = Kitchen
	}
	t.journal.mu.Lock()
	defer t.journal.mu.Unlock()
	if t.journal.asked == nil {
		t.journal.asked = map[string][2]Subject{}
	}
	last, now := t.journal.asked[t.place][0], Subject{t.conversation, t.request}
	if last != now && (now.Request != "" || last.Conversation != now.Conversation) {
		t.journal.asked[t.place] = [2]Subject{now, last}
	}
}

// Last returns what was asked or said last at this place. When feedback is a request itself, it is about the one before.
func Last(ctx context.Context) Subject {
	t := of(ctx)
	if t.journal == nil {
		return Subject{}
	}
	t.journal.mu.Lock()
	defer t.journal.mu.Unlock()
	asked := t.journal.asked[t.place]
	if asked[0].Request == t.request {
		return asked[1]
	}
	return asked[0]
}

// Write adds an event with its fields, which are names and values like those of slog. Empty ones are left out. An event with the
// field "private" is talk that was not meant for the assistant, and its words are in "text".
func Write(ctx context.Context, kind string, fields ...any) {
	t := of(ctx)
	if t.journal == nil {
		return
	}
	now := t.journal.Now().In(t.journal.Zone)
	event := slog.NewRecord(now.Truncate(time.Millisecond), slog.LevelInfo, kind, 0)
	event.Add("conversation", t.conversation, "request", t.request)
	event.Add(fields...)
	var line bytes.Buffer
	err := slog.NewJSONHandler(&line, &slog.HandlerOptions{ReplaceAttr: tidy}).Handle(ctx, event)
	if err == nil {
		err = t.journal.add(now.Format(time.DateOnly), line.Bytes())
	}
	t.journal.complain(ctx, err)
}

func tidy(_ []string, a slog.Attr) slog.Attr {
	switch a.Key {
	case slog.LevelKey:
		return slog.Attr{}
	case slog.MessageKey:
		a.Key = "kind"
	}
	if v := a.Value; v.Equal(slog.StringValue("")) || v.Equal(slog.BoolValue(false)) || v.Kind() == slog.KindAny && v.Any() == nil {
		return slog.Attr{}
	}
	return a
}

// JSON is a field with JSON in it, such as the body of a request. An answer that is too long becomes a text without its end.
func JSON[T ~string | ~[]byte](raw T) any {
	switch text := []rune(string(raw)); {
	case len(text) == 0:
		return nil
	case len(text) > mostText:
		return string(text[:mostText]) + "…"
	case json.Valid([]byte(raw)):
		return json.RawMessage(raw)
	}
	return string(raw)
}

func (j *Journal) add(day string, line []byte) error {
	for _, secret := range j.Secrets {
		if secret != "" {
			line = bytes.ReplaceAll(line, []byte(secret), []byte("(secret)"))
		}
	}
	if !j.Private {
		line = withoutWords(line)
	}
	return j.alone(func() error {
		file, err := os.OpenFile(filepath.Join(j.Dir, day+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // our own name
		if err != nil {
			return err
		}
		_, err = file.Write(line)
		return errors.Join(err, file.Close())
	})
}

// withoutWords leaves only that there was private talk, and how long it was. Other events stay as they are.
func withoutWords(line []byte) []byte {
	var event struct {
		Time         string `json:"time"`
		Kind         string `json:"kind"`
		Conversation string `json:"conversation,omitempty"`
		Private      bool   `json:"private"`
		Length       int    `json:"length"`
		Text         string `json:"text,omitempty"`
	}
	if err := json.Unmarshal(line, &event); err != nil {
		return nil // nobody knows what is in it
	}
	if !event.Private {
		return line
	}
	event.Length, event.Text = max(event.Length, utf8.RuneCountInString(event.Text)), ""
	short, err := json.Marshal(event)
	if err != nil {
		return nil
	}
	return append(short, '\n')
}

// alone changes files while nobody else does. "cooky journal forget-private" is another program and runs next to the app.
func (j *Journal) alone(change func() error) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return nil
	}
	if err := os.MkdirAll(j.Dir, 0o700); err != nil {
		return err
	}
	dir, err := os.Open(j.Dir)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()                                    // and the lock is gone
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil { //nolint:gosec // a small number
		return err
	}
	return change()
}

// complain logs an error, but not for every event.
func (j *Journal) complain(ctx context.Context, err error) {
	if err == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if now := time.Now(); now.Sub(j.complained) > often {
		j.complained = now
		slog.WarnContext(ctx, "the journal cannot be written", "err", err)
	}
}

// Close ends the journal. Work that still goes on writes nothing any more.
func (j *Journal) Close() {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.closed = true
}

// Photo keeps a small copy of a photo and returns its name. The same photo is stored once a day. For anything else, such as a video or
// a recording, the name is empty and nothing is stored.
func Photo(ctx context.Context, data []byte) string {
	j := of(ctx).journal
	if j == nil {
		return ""
	}
	content := sha256.Sum256(data)
	day := j.Now().In(j.Zone).Format(time.DateOnly)
	name := day + "/" + hex.EncodeToString(content[:8]) + ".jpg"
	path := filepath.Join(j.Dir, photoDir, name)
	if _, err := os.Stat(path); err == nil {
		return name
	}
	photo, err := images.DecodePhoto(data)
	if err != nil {
		return ""
	}
	small, err := images.JPEG(photo, longestSide)
	if err == nil {
		err = j.alone(func() error {
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return err
			}
			return os.WriteFile(path, small, 0o600)
		})
	}
	if err != nil {
		j.complain(ctx, err)
		return ""
	}
	return name
}

// Run deletes what is too old, at the start and then once a day until ctx ends.
func (j *Journal) Run(ctx context.Context) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		j.complain(ctx, j.clean())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (j *Journal) clean() error {
	oldest := j.Now().In(j.Zone).AddDate(0, 0, -j.Days).Format(time.DateOnly)
	return j.alone(func() error {
		var failed []error
		for _, dir := range []string{j.Dir, filepath.Join(j.Dir, photoDir)} {
			entries, err := os.ReadDir(dir)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				failed = append(failed, err)
			}
			for _, e := range entries {
				day := e.Name()[:min(len(e.Name()), len(time.DateOnly))]
				if _, err := time.Parse(time.DateOnly, day); err == nil && day < oldest {
					failed = append(failed, os.RemoveAll(filepath.Join(dir, e.Name())))
				}
			}
		}
		return errors.Join(failed...)
	})
}

// ForgetPrivate deletes the words of all private talk and returns how many events had some. The app can go on meanwhile.
func (j *Journal) ForgetPrivate() (int, error) {
	days, err := filepath.Glob(filepath.Join(j.Dir, "*.jsonl"))
	if err != nil || len(days) == 0 {
		return 0, err
	}
	forgotten := 0
	for _, day := range days {
		err := j.alone(func() error {
			before, err := os.ReadFile(day) //nolint:gosec // one of our files
			if err != nil {
				return err
			}
			var after bytes.Buffer
			changed := 0
			for line := range bytes.Lines(before) {
				short := withoutWords(line)
				if !bytes.Equal(short, line) {
					changed++
				}
				after.Write(short)
			}
			if changed == 0 {
				return nil
			}
			forgotten += changed
			return replace(day, after.Bytes())
		})
		if err != nil {
			return forgotten, err
		}
	}
	return forgotten, nil
}

// replace writes a file anew. After a crash, the old one is still complete.
func replace(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.new") // only we can read it
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }() // it is still there when something fails
	_, err = file.Write(data)
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
