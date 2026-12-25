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

// Intent kinds.
const (
	IntentRecipe = "recipe"
	IntentTask   = "task"
	IntentOther  = "other"
)

// Intent is what someone wants from a chat message.
type Intent struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}
