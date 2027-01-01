package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/journal"
	"github.com/JustCreature/cooky/internal/repo"
)

const (
	maxFeedback = 5000 // characters; a Telegram message has at most 4096

	transcriptRules = `Write down what is said in a recording, word for word and in the language of the speaker, with punctuation.
Never translate, shorten, answer or correct it. "text" is empty when nobody says anything.`
)

// TopicFeedback is published when there is new feedback, or when somebody has addressed some.
const TopicFeedback = "feedback"

// Feedback collects what people say about the app, and what has become of it. Nothing else happens with it here.
type Feedback struct {
	repo   *repo.Feedback
	hub    *events.Hub
	speech *gemini.Client
	quick  *gemini.Client
	now    func() time.Time
}

// NewFeedback returns a Feedback service. The speech client writes down recordings. When it cannot, the quick one tries it.
func NewFeedback(r *repo.Feedback, speech, quick *gemini.Client, hub *events.Hub, now func() time.Time) *Feedback {
	return &Feedback{repo: r, hub: hub, speech: speech, quick: quick, now: now}
}

// Store keeps feedback exactly as it was said.
func (s *Feedback) Store(ctx context.Context, f domain.Feedback) error {
	f.Text = strings.TrimSpace(f.Text)
	if f.Text == "" || len([]rune(f.Text)) > maxFeedback {
		return fmt.Errorf("%w: feedback needs a text of up to %d characters", domain.ErrInvalid, maxFeedback)
	}
	f.At = s.now()
	err := s.changed(s.repo.Add(ctx, f))
	if err == nil {
		about := journal.Last(ctx)
		journal.Write(ctx, journal.Feedback, "text", f.Text, "source", f.Source, "page", f.Page, "about_request", about.Request, "about_conversation", about.Conversation)
	}
	return err
}

// List returns the feedback, the newest first: all of it, or only what nobody has addressed.
func (s *Feedback) List(ctx context.Context, open bool) ([]domain.Feedback, error) {
	list, err := s.repo.List(ctx)
	if open {
		list = slices.DeleteFunc(list, func(f domain.Feedback) bool { return f.AddressedAt != nil })
	}
	return list, err
}

// Address marks feedback as done, best with the pull request that did it, or as open again.
func (s *Feedback) Address(ctx context.Context, id int64, done bool, pullRequest string) error {
	if !done {
		return s.changed(s.repo.Address(ctx, id, nil, ""))
	}
	now := s.now().UTC()
	return s.changed(s.repo.Address(ctx, id, &now, pullRequest))
}

func (s *Feedback) changed(err error) error {
	if err == nil {
		s.hub.Publish(TopicFeedback)
	}
	return err
}

// Transcribe writes down what a recording says. It stores nothing.
func (s *Feedback) Transcribe(ctx context.Context, recording []byte, mime string) (string, error) {
	if words, err := s.speech.Transcribe(ctx, gemini.Attachment{MIME: mime, Data: recording}); err == nil && strings.TrimSpace(words) != "" {
		return strings.TrimSpace(words), nil
	}
	var heard struct {
		Text string `json:"text"`
	}
	schema := object(map[string]any{"text": text()}, "text")
	if err := s.quick.JSON(ctx, transcriptRules, "The recording:", schema, &heard, gemini.Attachment{MIME: mime, Data: recording}); err != nil {
		return "", err
	}
	if heard.Text = strings.TrimSpace(heard.Text); heard.Text == "" {
		return "", fmt.Errorf("%w: I heard nothing, please try again", domain.ErrInvalid)
	}
	return heard.Text, nil
}

// TranscribeWAV is Transcribe for the format in which browsers send recordings.
func (s *Feedback) TranscribeWAV(ctx context.Context, recording []byte) (string, error) {
	if !isWAV(recording) {
		return "", fmt.Errorf("%w: the recording must be a WAV file", domain.ErrInvalid)
	}
	return s.Transcribe(ctx, recording, "audio/wav")
}
