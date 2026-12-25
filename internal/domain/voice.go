package domain

// VoiceReply is the answer to something that was said in the kitchen.
type VoiceReply struct {
	Heard    string `json:"heard" doc:"What was understood"`
	Text     string `json:"text" doc:"To be read aloud"`
	Language string `json:"language" example:"en" doc:"Language of the text"`
}
