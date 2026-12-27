package domain

// Music is what the kitchen shows about Spotify.
type Music struct {
	Configured bool    `json:"configured" doc:"The server has a Spotify client id"`
	Connected  bool    `json:"connected" doc:"Someone signed in to Spotify"`
	Playing    bool    `json:"playing"`
	Title      string  `json:"title,omitempty" doc:"Missing when nothing is loaded"`
	Artist     string  `json:"artist,omitempty"`
	Artwork    string  `json:"artwork,omitempty" format:"uri"`
	Speaker    Speaker `json:"speaker"`
	Problem    string  `json:"problem,omitempty" doc:"Why Spotify refuses the account that is connected"`

	Accounts []MusicAccount `json:"accounts" nullable:"false" doc:"Everyone who has signed in to Spotify here"`
}

// MusicAccount is the Spotify account of a person.
type MusicAccount struct {
	ID      string `json:"id"`
	Name    string `json:"name" example:"Alex"`
	Active  bool   `json:"active" doc:"This account plays now. At most one does"`
	Expired bool   `json:"expired" doc:"The person has to sign in again, which Spotify wants after six months"`
}

// Speaker is a device that Spotify can play on.
type Speaker struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty" doc:"Missing when no speaker is active"`
	Type      string `json:"type,omitempty" example:"TV"`
	Active    bool   `json:"active"`
	Volume    int    `json:"volume"`
	HasVolume bool   `json:"has_volume" doc:"The volume can be changed from here"`
}
