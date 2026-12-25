package domain

// Memory is something the household wants to remember.
type Memory struct {
	ID        int64  `json:"id"`
	Text      string `json:"text"`
	EventDate string `json:"event_date,omitempty" format:"date" doc:"When it happened"`
	Photo     string `json:"photo,omitempty" doc:"Name of an uploaded picture"`
}

// DailyMemory is the memory of one day, told as a short story.
type DailyMemory struct {
	Memory
	Story string `json:"story"`
}
