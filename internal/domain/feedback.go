package domain

import "time"

// Where feedback comes from.
const (
	FeedbackApp      = "app"
	FeedbackTelegram = "telegram"
)

// Feedback is what somebody says about the app itself, such as a problem or an idea.
type Feedback struct {
	ID          int64      `json:"id"`
	Text        string     `json:"text"`
	Source      string     `json:"source" enum:"app,telegram"`
	Sender      string     `json:"sender,omitempty" doc:"First name, if known"`
	Page        string     `json:"page,omitempty" example:"#cook/12" doc:"What the screen showed"`
	At          time.Time  `json:"created_at"`
	AddressedAt *time.Time `json:"addressed_at,omitempty" doc:"Missing as long as nobody has done anything about it"`
	PullRequest string     `json:"pr_url,omitempty" doc:"What has addressed it"`
}
