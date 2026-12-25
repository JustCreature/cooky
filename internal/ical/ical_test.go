package ical

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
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

const outlook = `BEGIN:VCALENDAR
BEGIN:VEVENT
UID:call
DTSTART;TZID="Eastern Standard Time":20261225T120000
DURATION:PT1H30M
SUMMARY:Call
END:VEVENT
BEGIN:VEVENT
UID:trip
DURATION:P3D
DTSTART;VALUE=DATE:20261224
SUMMARY:Trip
END:VEVENT
BEGIN:VEVENT
UID:clocks
DTSTART;TZID=W. Europe Standard Time:20270327T120000
DURATION:P1D
SUMMARY:Clocks change
END:VEVENT
BEGIN:VEVENT
UID:course
DTSTART:20260601T080000Z
DURATION:P1W
SUMMARY:Course
END:VEVENT
BEGIN:VEVENT
UID:unknown
DTSTART;TZID=Customized Time Zone:20261225T100000
SUMMARY:Unknown zone
END:VEVENT
BEGIN:VEVENT
UID:odd
DTSTART:20261225T080000Z
DURATION:soon
SUMMARY:Odd
END:VEVENT
END:VCALENDAR
`

func TestOutlookEvents(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	calendar, err := Parse(outlook, berlin)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range calendar {
		got = append(got, e.Title+" "+e.Start.In(berlin).Format("Jan 2 15:04")+" - "+e.End.In(berlin).Format("Jan 2 15:04"))
	}
	want := []string{
		"Call Dec 25 18:00 - Dec 25 19:30",
		"Trip Dec 24 00:00 - Dec 27 00:00",
		"Clocks change Mar 27 12:00 - Mar 28 12:00",
		"Course Jun 1 10:00 - Jun 8 10:00",
		"Unknown zone Dec 25 10:00 - Dec 25 10:00",
	}
	if !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
	for name, zone := range windowsZones {
		if _, err := time.LoadLocation(zone); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestFetch(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, export)
		if r.URL.Path == "/huge.ics" {
			_, _ = w.Write(make([]byte, maxSize))
		}
	}))
	defer srv.Close()
	client := Client{HTTP: srv.Client(), Zone: time.UTC}
	address := strings.Replace(srv.URL, "https://", "webcal://", 1)
	if calendar, err := client.Fetch(t.Context(), address+"/basic.ics"); err != nil || len(calendar) != 7 {
		t.Errorf("%d events, err %v; want 7", len(calendar), err)
	}
	if calendar, err := client.Fetch(t.Context(), address+"/huge.ics"); err == nil {
		t.Errorf("half of a calendar was accepted, with %d events", len(calendar))
	}
}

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
