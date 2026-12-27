package domain

import "strings"

// BothPeople have posted the same photo.
const BothPeople = "both"

// Memory is something the household wants to remember.
type Memory struct {
	ID          int64  `json:"id"`
	Text        string `json:"text"`
	EventDate   string `json:"event_date,omitempty" format:"date" doc:"When it happened"`
	Photo       string `json:"photo,omitempty" doc:"Name of an uploaded picture"`
	Person      string `json:"-"` // one of People, BothPeople, or empty when nobody knows
	From        string `json:"from,omitempty" example:"Alex" doc:"The name of the person who wrote it or whose photo it is, when that is known"`
	Description string `json:"description,omitempty" example:"Notes from our trips" doc:"What the file that it comes from says about its texts"`
}

// Joined is a memory together with what another copy of its photo says. A photo is taken before somebody posts it, so the earlier date is
// closer to what happened.
func (m Memory) Joined(o Memory) Memory {
	if o.Text != "" && !strings.Contains(m.Text, o.Text) {
		m.Text = o.Text + "\n" + m.Text
	}
	if m.EventDate == "" || o.EventDate != "" && o.EventDate < m.EventDate {
		m.EventDate = o.EventDate
	}
	switch {
	case m.Person == "":
		m.Person = o.Person
	case o.Person != "" && o.Person != m.Person:
		m.Person = BothPeople
	}
	return m
}

// MemoryPhoto is what the photo of a memory looks like. Without an id, somebody has deleted the memory.
type MemoryPhoto struct {
	MemoryID    int64
	Fingerprint []byte
}

// DailyMemory is the memory of one day, told as a short story.
type DailyMemory struct {
	Memory
	Story string `json:"story"`
}
