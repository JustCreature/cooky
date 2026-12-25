package domain

// Store is a supermarket with its aisles in walking order.
type Store struct {
	ID     int64   `json:"id"`
	Name   string  `json:"name"`
	Aisles []Aisle `json:"aisles" nullable:"false"`
}

// Aisle is one stop on the way through a store.
type Aisle struct {
	ID    int64  `json:"id"`
	Name  string `json:"name" example:"Pasta & Rice"`
	Goods string `json:"goods,omitempty" doc:"What Gemini saw there"`
	Photo string `json:"photo,omitempty" doc:"Name of an uploaded picture"`
}

// Route is the open part of the shopping list in walking order.
type Route struct {
	Stops  []Stop         `json:"stops" nullable:"false"`
	Others []ShoppingItem `json:"others" nullable:"false" doc:"Items without a known place"`
	Busy   bool           `json:"busy" doc:"Gemini could not place new items just now"`
}

// Stop is an aisle where something has to be picked up.
type Stop struct {
	Aisle string         `json:"aisle"`
	Items []ShoppingItem `json:"items" nullable:"false"`
}
