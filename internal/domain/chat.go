package domain

// Chat roles.
const (
	ChatUser      = "user"
	ChatAssistant = "assistant"
)

// ChatMessage is one message in a conversation with the cooking assistant.
type ChatMessage struct {
	Role string `json:"role" enum:"user,assistant"`
	Text string `json:"text" minLength:"1" maxLength:"8000"`
}
