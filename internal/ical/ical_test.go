package ical

import (
	"strings"
	"testing"
	"time"
)

const export = `BEGIN:VCALENDAR
VERSION:2.0
BEGIN:VEVENT
UID:single
DTSTART:20261225T170000Z
DTEND:20261225T190000Z
SUMMARY:Dinner\, drinks and a very long title that Google fol
 ds
BEGIN:VALARM
SUMMARY:not the title
END:VALARM
END:VEVENT
BEGIN:VEVENT
UID:weekly
DTSTART;TZID=Europe/Berlin:20260703T080000
DTEND;TZID=Europe/Berlin:20260703T090000
RRULE:FREQ=WEEKLY;BYDAY=FR
EXDATE;TZID=Europe/Berlin:20261218T080000
SUMMARY:Yoga
END:VEVENT
BEGIN:VEVENT
UID:weekly
RECURRENCE-ID;TZID=Europe/Berlin:20270101T080000
DTSTART;TZID=Europe/Berlin:20270102T100000
DTEND;TZID=Europe/Berlin:20270102T110000
SUMMARY:Yoga (moved)
END:VEVENT
BEGIN:VEVENT
UID:holiday
DTSTART;VALUE=DATE:20261224
DTEND;VALUE=DATE:20261227
SUMMARY:Christmas
END:VEVENT
BEGIN:VEVENT
UID:birthday
DTSTART;VALUE=DATE:19901225
RRULE:FREQ=YEARLY
SUMMARY:Birthday
END:VEVENT
BEGIN:VEVENT
UID:rent
DTSTART;VALUE=DATE:20260110
RRULE:FREQ=MONTHLY;BYDAY=2TU;UNTIL=20261231
SUMMARY:Rent
END:VEVENT
BEGIN:VEVENT
UID:gone
DTSTART:20261225T100000Z
STATUS:CANCELLED
SUMMARY:Cancelled
END:VEVENT
BEGIN:VEVENT
UID:broken
DTSTART:tomorrow
SUMMARY:Broken
END:VEVENT
END:VCALENDAR
`

func TestBetween(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	calendar, err := Parse(strings.ReplaceAll(export, "\n", "\r\n"), berlin)
	if err != nil {
		t.Fatal(err)
	}
	for day, want := range map[string]string{
		"2026-12-25": "00:00 Christmas (all day), 00:00 Birthday (all day), 08:00 Yoga, 18:00 Dinner, drinks and a very long title that Google folds",
		"2026-12-26": "00:00 Christmas (all day)",
		"2026-12-27": "",           // the end of an all-day event is not part of it
		"2026-12-18": "",           // skipped once
		"2026-07-10": "08:00 Yoga", // still at eight in summer time
		"2027-01-01": "",           // moved to the next day
		"2027-01-02": "10:00 Yoga (moved)",
		"2026-12-08": "00:00 Rent (all day)",
		"2027-01-12": "", // the rule has ended
	} {
		from, err := time.ParseInLocation(time.DateOnly, day, berlin)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range calendar.Between(from, from.AddDate(0, 0, 1)) {
			line := e.Start.In(berlin).Format("15:04 ") + e.Title
			if e.AllDay {
				line = "00:00 " + e.Title + " (all day)"
			}
			got = append(got, line)
		}
		if strings.Join(got, ", ") != want {
			t.Errorf("%s = %q, want %q", day, strings.Join(got, ", "), want)
		}
	}
	if _, err := Parse("<html>Sign in</html>", berlin); err == nil {
		t.Error("a web page is not a calendar")
	}
}
