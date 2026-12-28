package domain

// Settings are what the household has chosen for the whole app.
type Settings struct {
	Language string `json:"language" enum:"en,de,ru,uk,es,fr,it,pl,tr" doc:"Of the kitchen: recipes and goods are in this language, and the assistant answers in it, whatever language people use"`
}

var languages = map[string]string{
	"en": "English", "de": "German", "ru": "Russian", "uk": "Ukrainian", "es": "Spanish", "fr": "French", "it": "Italian", "pl": "Polish", "tr": "Turkish",
}

// LanguageName is the language in English.
func (s Settings) LanguageName() string {
	if name := languages[s.Language]; name != "" {
		return name
	}
	return languages["en"]
}
