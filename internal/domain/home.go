package domain

import "time"

// HomeItem types.
const (
	ItemTask     = "task"
	ItemCalendar = "calendar"
)

// HomeItem is a kitchen task or a calendar event.
type HomeItem struct {
	ID          int64      `json:"id"`
	Type        string     `json:"type" enum:"task,calendar"`
	Title       string     `json:"title"`
	DueAt       *time.Time `json:"due_at,omitempty" doc:"Always set for calendar events"`
	IsCompleted bool       `json:"is_completed"`
	AllDay      bool       `json:"all_day,omitempty"`
	EndsAt      *time.Time `json:"ends_at,omitempty" doc:"Only for an event that began before today and ends today"`
	ReadOnly    bool       `json:"read_only,omitempty" doc:"From a calendar that is managed elsewhere; the id is 0"`
}

// Weather is the current local weather.
type Weather struct {
	TemperatureC float64 `json:"temperature_c"`
	Condition    string  `json:"condition" example:"Cloudy"`
}

// Image is an encoded picture.
type Image struct {
	ContentType string
	Data        []byte
	Stale       bool // an older picture stands in for the current one
}
