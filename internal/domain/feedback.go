package domain

import "time"

// Where feedback comes from.
const (
	FeedbackApp      = "app"
	FeedbackTelegram = "telegram"
)

// Feedback is what somebody says about the app itself, such as a problem or an idea.
type Feedback struct {
	Text   string
	Source string
	Sender string // first name, if known
	Page   string // what the screen showed, such as "#cook/12"
	At     time.Time
}
