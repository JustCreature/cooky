package service

import (
	"fmt"
	"strings"
)

// language of the fixed replies: German, or English for every other kitchen.
type language string

const (
	english language = "en"
	german  language = "de"
)

func replyLanguage(kitchen string) language {
	if kitchen == string(german) {
		return german
	}
	return english
}

var inGerman = map[string]string{
	"Noted.":                            "Notiert.",
	"Noted for %s.":                     "Notiert für %s.",
	"Sorry, I did not understand that.": "Das habe ich leider nicht verstanden.",
	"Added to the tasks: %s":            "Auf der Aufgabenliste: %s",
	"What should I remember? For example, say: Remind me to water the basil.": "Woran soll ich denken? Sag zum Beispiel: Erinnere mich daran, das Basilikum zu gießen.",

	"I found nothing to change on the shopping list.": "Ich habe auf der Einkaufsliste nichts zu ändern gefunden.",
	"On the shopping list: %s.":                       "Auf der Einkaufsliste: %s.",
	"Bought: %s.":                                     "Gekauft: %s.",
	"Fridge: %s.":                                     "Kühlschrank: %s.",
	"low":                                             "fast leer",
	"out":                                             "leer",

	"Started: %s. It counts until you stop it.":     "Gestartet: %s. Die Uhr läuft, bis du sie stoppst.",
	"Stopped: %s, %s.":                              "Gestoppt: %s, %s.",
	"Prepared: %s, %s. Say start when you need it.": "Vorbereitet: %s, %s. Sag Start, wenn du ihn brauchst.",
	"I will tell you when %s has %s.":               "Ich sage Bescheid: %s, %s.",
	"How much time should be left then?":            "Wie viel Zeit soll dann noch übrig sein?",
	"After how much time should I tell you?":        "Nach wie viel Zeit soll ich Bescheid sagen?",
	"%s has already counted %s.":                    "%s hat schon %s gezählt.",
	"%s has less time than that: %s.":               "%s hat weniger Zeit: %s.",
	"%s is paused, %s.":                             "%s ist pausiert, %s.",
	"Which one: %s?":                                "Welcher: %s?",
	"How long should the timer run?":                "Wie lange soll der Timer laufen?",
	"%s counts up, so it has no end.":               "%s zählt hoch und hat kein Ende.",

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

// timeLeft says how long a timer still runs.
func (l language) timeLeft(seconds int) string {
	if seconds <= 0 {
		return l.say("time is up")
	}
	return l.say("%s left", l.duration(seconds))
}

// duration leaves out the seconds when there are many minutes.
func (l language) duration(seconds int) string {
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
	case rest > 1 && minutes < 10, seconds == 0:
		parts = append(parts, l.say("%d seconds", rest))
	}
	return strings.Join(parts, " ")
}
