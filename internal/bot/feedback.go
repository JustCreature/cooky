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

// feedbackTime is how long after /feedback the bot waits for the words. The next message of the chat has them, unless it is
// another command.
const feedbackTime = 10 * time.Minute

const (
	askForFeedback    = "What does not work well, or what is missing? Your next message is the feedback, as text or as a voice message."
	askForWords       = "I can keep only words. Please describe it in your next message, as text or as a voice message."
	thanksForFeedback = "📝 Stored, thank you."
)

// storeFeedback keeps what somebody wrote or said about the app, also below a screenshot.
func (b *Bot) storeFeedback(ctx context.Context, m telegram.Message) (string, error) {
	_, text := splitCommand(m.Caption + m.Text) // a message has only one of them
	switch {
	case m.Voice != nil:
		var err error
		if text, err = b.transcribe(ctx, *m.Voice); err != nil {
			return "", fmt.Errorf("%w. Please send /feedback and your message again", err)
		}
	case text == "" && len(m.Photo) == 0 && m.Video == nil:
		return askForFeedback, nil
	case text == "":
		return askForWords, nil
	}
	if err := b.feedback.Store(ctx, domain.Feedback{Text: text, Source: domain.FeedbackTelegram, Sender: m.From.FirstName}); err != nil {
		return "", err
	}
	switch {
	case m.Voice != nil: // so that people see what was understood
		return thanksForFeedback + "\n“" + text + "”", nil
	case len(m.Photo) > 0:
		return thanksForFeedback + " I keep only the words, not the picture.", nil
	case m.Video != nil:
		return thanksForFeedback + " I keep only the words, not the video.", nil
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
