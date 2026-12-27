package domain

// VoiceReply is the answer to something that was said in the kitchen.
type VoiceReply struct {
	Heard    string `json:"heard" doc:"What was understood"`
	Text     string `json:"text" doc:"To be read aloud"`
	Language string `json:"language" example:"en" doc:"Language of the text"`
}

// What happens in a conversation by voice.
const (
	VoiceReady       = "ready"       // Gemini listens
	VoiceHeard       = "heard"       // the next words of the person
	VoiceSaid        = "said"        // the next words of the answer
	VoiceInterrupted = "interrupted" // the person talks: stop playing
	VoiceFinished    = "finished"    // the answer is complete
	VoiceEnd         = "end"         // nobody has anything to say any more
	VoiceAnswered    = "answered"    // Gemini cannot talk, and this is the answer to read aloud
	VoiceUnavailable = "unavailable" // Gemini cannot talk, so record a sentence and send it to /api/voice
)

// VoiceEvent is what the screen gets during a conversation, besides the sound.
type VoiceEvent struct {
	Type     string `json:"type" enum:"ready,heard,said,interrupted,finished,end,answered,unavailable"`
	Text     string `json:"text,omitempty"`
	Language string `json:"language,omitempty" example:"en"`
}
