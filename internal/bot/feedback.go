package bot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/telegram"
)

// feedbackTime is how long after /feedback the next message of the chat still is the feedback.
const feedbackTime = 10 * time.Minute

const (
	askForFeedback    = "What does not work well, or what is missing? Your next message is the feedback, as text or as a voice message."
	thanksForFeedback = "📝 Stored, thank you."
)

// storeFeedback keeps what somebody wrote or said about the app.
func (b *Bot) storeFeedback(ctx context.Context, m telegram.Message, text string) (string, error) {
	if m.Voice != nil {
		var err error
		if text, err = b.transcribe(ctx, *m.Voice); err != nil {
			return "", fmt.Errorf("%w. Please send /feedback and your message again", err)
		}
	}
	if err := b.feedback.Store(ctx, domain.Feedback{Text: text, Source: domain.FeedbackTelegram, Sender: m.From.FirstName}); err != nil {
		return "", err
	}
	if m.Voice != nil { // so that people see what was understood
		return thanksForFeedback + "\n“" + text + "”", nil
	}
	return thanksForFeedback, nil
}

func (b *Bot) transcribe(ctx context.Context, voice telegram.Voice) (string, error) {
	file, err := b.telegram.Download(ctx, voice.File)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	recording, err := io.ReadAll(file)
	if err != nil {
		return "", errors.Join(domain.ErrUnavailable, err)
	}
	mime := voice.MIME
	if mime == "" {
		mime = "audio/ogg" // what Telegram records
	}
	return b.feedback.Transcribe(ctx, recording, mime)
}
