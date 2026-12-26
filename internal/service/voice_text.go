package service

import (
	"fmt"
	"regexp"
	"strings"
)

// language of the fixed replies: German, or English for everyone else.
type language string

const (
	english language = "en"
	german  language = "de"
)

func replyLanguage(speaker string) language {
	speaker = strings.ToLower(speaker)
	if strings.HasPrefix(speaker, string(german)) || speaker == "german" { // also "de-AT" and "Deutsch"
		return german
	}
	return english
}

var languageCode = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// spokenIn returns a code that browsers understand. Gemini sometimes says "German" instead of "de".
func spokenIn(speaker string) string {
	if languageCode.MatchString(speaker) {
		return speaker
	}
	return string(replyLanguage(speaker))
}

var inGerman = map[string]string{
	"Sorry, I did not understand that.": "Das habe ich leider nicht verstanden.",
	"Added to the tasks: %s":            "Auf der Aufgabenliste: %s",
	"What should I remember? For example, say: Remind me to water the basil.": "Woran soll ich denken? Sag zum Beispiel: Erinnere mich daran, das Basilikum zu gießen.",

	"I found nothing to change on the shopping list.": "Ich habe auf der Einkaufsliste nichts zu ändern gefunden.",
	"On the shopping list: %s.":                       "Auf der Einkaufsliste: %s.",
	"Bought: %s.":                                     "Gekauft: %s.",
	"Fridge: %s.":                                     "Kühlschrank: %s.",
	"low":                                             "fast leer",
	"out":                                             "leer",

	"Nothing is cooking right now.":            "Gerade wird nichts gekocht.",
	"All steps are done. Enjoy your meal!":     "Alle Schritte sind fertig. Guten Appetit!",
	"That was the last step. Enjoy your meal!": "Das war der letzte Schritt. Guten Appetit!",
	"Step %d: %s. %s":                          "Schritt %d: %s. %s",

	"No timer is running.":       "Es läuft kein Timer.",
	"By how many minutes?":       "Um wie viele Minuten?",
	"Started: %s, %s.":           "Gestartet: %s, %s.",
	"Paused: %s, %s.":            "Pausiert: %s, %s.",
	"%s is already running, %s.": "%s läuft schon, %s.",
	"%s keeps running.":          "%s läuft weiter.",
	"%s needs no timer.":         "%s braucht keinen Timer.",
	"%s has not started yet.":    "%s läuft noch nicht.",
	"%s is done.":                "%s ist fertig.",

	"time is up": "die Zeit ist um",
	"%s left":    "noch %s",
	"1 minute":   "1 Minute",
	"%d minutes": "%d Minuten",
	"1 second":   "1 Sekunde",
	"%d seconds": "%d Sekunden",
}

// say is fmt.Sprintf in the language of the reply.
func (l language) say(format string, args ...any) string {
	if translated := inGerman[format]; l == german && translated != "" {
		format = translated
	}
	return fmt.Sprintf(format, args...)
}

// timeLeft says how long a timer still runs, without the seconds when there are many minutes.
func (l language) timeLeft(seconds int) string {
	if seconds <= 0 {
		return l.say("time is up")
	}
	minutes, rest := seconds/60, seconds%60
	var parts []string
	switch {
	case minutes == 1:
		parts = append(parts, l.say("1 minute"))
	case minutes > 1:
		parts = append(parts, l.say("%d minutes", minutes))
	}
	switch {
	case rest == 1 && minutes < 10:
		parts = append(parts, l.say("1 second"))
	case rest > 1 && minutes < 10:
		parts = append(parts, l.say("%d seconds", rest))
	}
	return l.say("%s left", strings.Join(parts, " "))
}
