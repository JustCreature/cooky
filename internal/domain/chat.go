package domain

import "time"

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

// SaidMessage is a stored message.
type SaidMessage struct {
	ChatMessage
	At time.Time
}

// Intent kinds.
const (
	IntentRecipe   = "recipe"
	IntentTask     = "task"
	IntentShopping = "shopping" // something was bought, is needed or ran out
	IntentList     = "list"     // what is on the shopping list?
	IntentIdeas    = "ideas"    // which of our recipes fit?
	IntentPlan     = "plan"     // to cook a recipe, or not
	IntentOther    = "other"

	// IntentGroceries is only possible when someone has sent photos: they show what was bought.
	IntentGroceries = "groceries"
)

// Intent is what someone wants from a chat message.
type Intent struct {
	Kind string `json:"kind"`
	Text string `json:"text"`

	// For IntentIdeas.
	MaxMinutes int  `json:"max_minutes"` // 0 means no limit
	FromFridge bool `json:"from_fridge"`
}

// ShoppingUpdate says what a chat message changed.
type ShoppingUpdate struct {
	Bought, Added, Stock []string
	Left                 []string // on the list after the change
}
