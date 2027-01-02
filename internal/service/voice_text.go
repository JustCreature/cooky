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

	"No timer is running.":         "Es läuft kein Timer.",
	"No timer was removed lately.": "In letzter Zeit wurde kein Timer entfernt.",
	"There is no timer %s.":        "Es gibt keinen Timer %s.",
	"%s is back, %s.":              "%s ist wieder da, %s.",
	"Prepared: %s, which counts up. Say start when you need it.": "Vorbereitet: %s, die Uhr zählt hoch. Sag Start, wenn du sie brauchst.",
	"By how many minutes?":       "Um wie viele Minuten?",
	"Started: %s, %s.":           "Gestartet: %s, %s.",
	"Paused: %s, %s.":            "Pausiert: %s, %s.",
	"%s is already running, %s.": "%s läuft schon, %s.",
	"%s keeps running.":          "%s läuft weiter.",
	"%s needs no timer.":         "%s braucht keinen Timer.",
	"%s has not started yet.":    "%s läuft noch nicht.",
	"%s is done.":                "%s ist fertig.",

	"The same as %s.":         "Das Gleiche wie %s.",
	"There was no %s in it.":  "%s war nicht dabei.",
	"%s is not in the diary.": "%s steht nicht im Tagebuch.",
	"There was no %s on that day, and the last time was %s. Shall I take that?": "%s gab es an dem Tag nicht, zuletzt %s. Soll ich das nehmen?",
	"The last time, it was %s.":      "Letztes Mal waren es %s.",
	"The last time, it was %s each.": "Letztes Mal waren es je %s.",
	"Logged %s: %s.":                 "Eingetragen %s: %s.",
	"Changed %s: %s.":                "Geändert %s: %s.",
	"Already in the diary %s: %s.":   "Steht schon im Tagebuch %s: %s.",
	"Removed %s: %s.":                "Entfernt %s: %s.",
	"for breakfast":                  "zum Frühstück",
	"for lunch":                      "zum Mittagessen",
	"for dinner":                     "zum Abendessen",
	"as a snack":                     "als Snack",
	"from breakfast":                 "vom Frühstück",
	"from lunch":                     "vom Mittagessen",
	"from dinner":                    "vom Abendessen",
	"from the snacks":                "von den Snacks",
	"breakfast":                      "Frühstück",
	"lunch":                          "Mittagessen",
	"dinner":                         "Abendessen",
	"snack":                          "Snack",
	" yesterday":                     " gestern",
	" on %s":                         " am %s",
	" and ":                          " und ",
	", and ":                         " und ",
	" or ":                           " oder ",
	"for %s":                         "für %s",
	"%s each for %s":                 "je %s für %s",
	"for %s, %.0f kcal each":         "für %s, je %.0f kcal",
	"%s each for %s, %.0f kcal each": "je %s für %s, je %.0f kcal",
	", instead of %s":                ", statt %s",
	"with %s of %s":                  "mit %s %s",
	"without %s":                     "ohne %s",
	"The fridge says now: %s.":       "Im Kühlschrank jetzt: %s.",
	"The rest did not work: %s.":     "Der Rest hat nicht geklappt: %s.",
	"It is not planned any more.":    "Es ist nicht mehr geplant.",
	"That is without %s, because nobody knows the calories.":                          "Das ist ohne %s, weil niemand die Kalorien kennt.",
	"That is without %s, because nobody knows what one piece weighs.":                 "Das ist ohne %s, weil niemand weiß, was ein Stück wiegt.",
	"That day has not come yet, so nothing is in the diary.":                          "Der Tag kommt erst noch, deshalb steht nichts im Tagebuch.",
	"Who has eaten it, and how much?":                                                 "Wer hat davon gegessen, und wie viel?",
	"It is back in the fridge.":                                                       "Es ist wieder im Kühlschrank.",
	"%s is called %s now.":                                                            "%s heißt jetzt %s.",
	"Sent to %s: %s":                                                                  "An %s geschickt: %s",
	"Telegram is not connected, so I cannot write to anybody.":                        "Telegram ist nicht verbunden, also kann ich niemandem schreiben.",
	"How much was all of the %s, in grams?":                                           "Wie viel Gramm waren es insgesamt von %s?",
	"%s: 100 g have %s kcal, in all recipes.":                                         "%s: 100 g haben %s kcal, in allen Rezepten.",
	"%s is not in the fridge, so its calories are estimated: 100 g have %s kcal.":     "%s ist nicht im Kühlschrank, also sind die Kalorien geschätzt: 100 g haben %s kcal.",
	"%s instead of %s":                                                                "%s statt %s",
	"How much of %s did %s have?":                                                     "Wie viel %s hatten %s?",
	"Which one do you mean: %s?":                                                      "Was meinst du: %s?",
	"How many grams does one piece of %s weigh?":                                      "Wie viel Gramm wiegt ein Stück %s?",
	"How much is in one package of %s?":                                               "Wie viel ist in einer Packung %s?",
	"How many grams of %s was that?":                                                  "Wie viel Gramm %s waren das?",
	"What part of all of %s did %s have, in percent?":                                 "Wie viel Prozent von %s hatten %s?",
	"How much of %s was in all of %s?":                                                "Wie viel %s war insgesamt in %s?",
	"The diary has no %s for %s.":                                                     "Im Tagebuch steht kein %s für %s.",
	"%s is still in the diary with %s. Shall I remove that as well?":                  "%s steht noch mit %s im Tagebuch. Soll ich das auch entfernen?",
	"There is no %s in %s.":                                                           "In %[2]s ist kein %[1]s.",
	"only the %s in it":                                                               "nur %s darin",
	"I cannot find %s in the fridge.":                                                 "Ich finde %s nicht im Kühlschrank.",
	"Everything that the app knows about %s would be gone. Shall I really delete it?": "Alles, was die App über %s weiß, wäre weg. Soll ich es wirklich löschen?",
	"Deleted: %s.":               "Gelöscht: %s.",
	"New in the fridge: %s, %s.": "Neu im Kühlschrank: %s, %s.",
	"that is the new name":       "das ist der neue Name",
	"now %s":                     "jetzt %s",
	"have":                       "vorhanden",
	"one piece has %s":           "ein Stück hat %s",
	"one package has %s":         "eine Packung hat %s",

	"100 %s have %s kcal, %s g protein, %s g fat and %s g carbs": "100 %s haben %s kcal, %s g Eiweiß, %s g Fett und %s g Kohlenhydrate",
	"Already on the shopping list: %s.":                          "Steht schon auf der Einkaufsliste: %s.",
	"%s is not on the shopping list.":                            "%s steht nicht auf der Einkaufsliste.",
	"Off the shopping list: %s.":                                 "Von der Einkaufsliste entfernt: %s.",
	"What was checked off is gone from the list.":                "Was abgehakt war, ist von der Liste weg.",
	"What goes into %s?":                                         "Was kommt in %s?",
	"The recipe %s is saved, with %s.":                           "Das Rezept %s ist gespeichert, mit %s.",
	"All of it has %.0f kcal.":                                   "Alles zusammen hat %.0f kcal.",

	"%s is locked, so nothing has changed. Only you can open its lock, on the screen.": "%s ist gesperrt, deshalb hat sich nichts geändert. Nur ihr könnt das Schloss öffnen, auf dem Bildschirm.",
	"The recipe %s would be gone. Shall I really delete it?":                           "Das Rezept %s wäre weg. Soll ich es wirklich löschen?",
	"The last change of %s is taken back.":                                             "Die letzte Änderung von %s ist zurückgenommen.",
	"The change of %s is there again.":                                                 "Die Änderung von %s ist wieder da.",
	"Changed in %s: %s.":                                                               "Geändert in %s: %s.",
	"%s is a favourite now.":                                                           "%s ist jetzt ein Favorit.",
	"%s is no favourite any more.":                                                     "%s ist kein Favorit mehr.",
	"the title is %s now":                                                              "der Titel ist jetzt %s",
	"%d servings":                                                                      "%d Portionen",
	"%s is new":                                                                        "%s ist neu",
	"without step %d":                                                                  "ohne Schritt %d",
	"step %d is different":                                                             "Schritt %d ist anders",
	"the step %s is new":                                                               "der Schritt %s ist neu",
	"%s is not planned any more.":                                                      "%s ist nicht mehr geplant.",
	"%s is planned. Everything for it is at home.":                                     "%s ist geplant. Alles dafür ist da.",
	"%s is planned. On the shopping list: %s.":                                         "%s ist geplant. Auf der Einkaufsliste: %s.",
	"The timers of %s and what you have used would be gone. Shall I really stop it?": "Die Timer von %s und was ihr verwendet habt wären weg. Soll ich es wirklich abbrechen?",
	"Stopped: %s.":            "Abgebrochen: %s.",
	"%s is finished.":         "%s ist fertig gekocht.",
	"It is also saved as %s.": "Es ist auch als %s gespeichert.",
	"Who has eaten how much of it, and at which meal?":           "Wer hat wie viel davon gegessen, und zu welcher Mahlzeit?",
	"%s is on the stove. Is it finished?":                        "%s steht auf dem Herd. Ist es fertig?",
	"Let us cook %s.":                                            "Wir kochen %s.",
	"How much of %s is in it?":                                   "Wie viel %s ist darin?",
	"This time %s is %s. The recipe stays as it is.":             "Diesmal ist %s %s. Das Rezept bleibt, wie es ist.",
	"Was that breakfast, lunch, dinner or a snack?":              "War das Frühstück, Mittagessen, Abendessen oder ein Snack?",
	"Tell me what you do and add, and I write it down.":          "Sagt mir, was ihr macht und dazugebt, und ich schreibe es auf.",
	"You go on with %s.":                                         "Es geht weiter mit %s.",
	"The recipe of %s will be on the screen in a minute.":        "Das Rezept von %s ist in einer Minute auf dem Bildschirm.",
	"%s is one dish now, with everything of %s.":                 "%s ist jetzt ein Gericht, mit allem von %s.",
	"%s is paused, and you can always go on with it.":            "%s ist pausiert, und ihr könnt jederzeit weitermachen.",
	"%s is a dish of its own now, next to %s.":                   "%s ist jetzt ein eigenes Gericht, neben %s.",
	"Something went wrong with the rest, please say that again.": "Bei dem Rest ist etwas schiefgegangen, sagt das bitte noch einmal.",
	"There is no task %s.":                                       "Es gibt keine Aufgabe %s.",
	"Off the tasks: %s.":                                         "Keine Aufgabe mehr: %s.",
	"Stored, thank you.":                                         "Gespeichert, danke.",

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
