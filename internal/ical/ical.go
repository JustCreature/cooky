// Package ical reads calendars in the iCalendar format, which Google Calendar and most others export.
package ical

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/teambition/rrule-go"
)

const maxSize = 20 << 20

// Client downloads calendars.
type Client struct {
	HTTP *http.Client
	Zone *time.Location // for times without a time zone
}

// Fetch downloads and reads a calendar. Errors never contain the address, because it is secret.
func (c *Client) Fetch(ctx context.Context, address string) (Calendar, error) {
	if rest, ok := strings.CutPrefix(address, "webcal://"); ok { // how browsers link to calendars
		address = "https://" + rest
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("calendar: the address is not valid")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		var withURL *url.Error
		if errors.As(err, &withURL) {
			err = withURL.Err
		}
		return nil, fmt.Errorf("calendar: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("calendar: %s", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxSize+1))
	if err != nil {
		return nil, fmt.Errorf("calendar: %w", err)
	}
	if len(data) > maxSize {
		return nil, fmt.Errorf("calendar: larger than %d MB", maxSize>>20)
	}
	return Parse(string(data), c.Zone)
}

// Event is one appointment.
type Event struct {
	Title  string
	Start  time.Time
	End    time.Time
	AllDay bool
}

// Calendar is a list of events, some of which repeat.
type Calendar []entry

type entry struct {
	Event
	uid       string
	repeats   *rrule.Set
	replaces  time.Time // this entry stands in for one date of a repeating event
	cancelled bool
}

// property is a line like "DTSTART;TZID=Europe/Berlin:20261225T180000".
type property struct {
	name, value string
	params      map[string]string
}

// Parse reads the events of a calendar. Events that make no sense are skipped.
func Parse(data string, zone *time.Location) (Calendar, error) {
	zones := zoneNames{home: zone, known: map[string]*time.Location{}}
	if !strings.HasPrefix(strings.TrimPrefix(data, "\ufeff"), "BEGIN:VCALENDAR") {
		return nil, errors.New("calendar: this is not an iCalendar file")
	}
	data = strings.ReplaceAll(data, "\r\n", "\n")
	data = strings.NewReplacer("\n ", "", "\n\t", "").Replace(data) // long lines continue after a space
	var calendar Calendar
	var event []property
	var inside []string
	for line := range strings.SplitSeq(data, "\n") {
		p := parseLine(line)
		switch p.name {
		case "BEGIN":
			inside = append(inside, p.value)
			if p.value == "VEVENT" {
				event = nil
			}
		case "END":
			if p.value == "VEVENT" {
				if e, err := newEntry(event, zones); err != nil {
					slog.Warn("calendar event skipped", "err", err)
				} else {
					calendar = append(calendar, e)
				}
			}
			inside = inside[:max(0, len(inside)-1)]
		default:
			if len(inside) > 0 && inside[len(inside)-1] == "VEVENT" { // not the alarms inside of an event
				event = append(event, p)
			}
		}
	}
	return calendar, nil
}

func parseLine(line string) property {
	quoted := false
	end := strings.IndexFunc(line, func(r rune) bool {
		if r == '"' {
			quoted = !quoted
		}
		return r == ':' && !quoted
	})
	if end < 0 {
		return property{}
	}
	parts := strings.Split(line[:end], ";")
	p := property{name: strings.ToUpper(parts[0]), value: line[end+1:], params: map[string]string{}}
	for _, param := range parts[1:] {
		key, value, _ := strings.Cut(param, "=")
		p.params[strings.ToUpper(key)] = strings.Trim(value, `"`)
	}
	return p
}

func newEntry(properties []property, zones zoneNames) (entry, error) {
	var e entry
	var rule, duration string
	var skipped []time.Time
	var err error
	keep := func(p property) (t time.Time) {
		var problem error
		if t, problem = parseTime(p, p.value, zones); problem != nil {
			err = problem
		}
		return t
	}
	for _, p := range properties {
		switch p.name {
		case "UID":
			e.uid = p.value
		case "SUMMARY":
			e.Title = strings.TrimSpace(strings.NewReplacer(`\n`, " ", `\N`, " ", `\,`, ",", `\;`, ";", `\\`, `\`).Replace(p.value))
		case "STATUS":
			e.cancelled = p.value == "CANCELLED"
		case "DTSTART":
			e.Start, e.AllDay = keep(p), len(p.value) == len("20261225")
		case "DTEND":
			e.End = keep(p)
		case "DURATION":
			duration = p.value
		case "RECURRENCE-ID":
			e.replaces = keep(p)
		case "RRULE":
			rule = p.value
		case "EXDATE":
			for value := range strings.SplitSeq(p.value, ",") {
				t, problem := parseTime(p, value, zones)
				if problem != nil {
					return e, problem
				}
				skipped = append(skipped, t)
			}
		}
	}
	if err != nil {
		return e, err
	}
	if e.Start.IsZero() {
		return e, errors.New("no start")
	}
	if e.Title == "" {
		e.Title = "Busy"
	}
	if e.End.IsZero() && duration != "" {
		if e.End, err = addDuration(e.Start, duration); err != nil {
			return e, err
		}
	}
	if e.End.IsZero() || e.End.Before(e.Start) {
		e.End = e.Start
		if e.AllDay {
			e.End = e.Start.AddDate(0, 0, 1)
		}
	}
	if rule == "" {
		return e, nil
	}
	options, err := rrule.StrToROptionInLocation(rule, e.Start.Location())
	if err != nil {
		return e, fmt.Errorf("repeat rule: %w", err)
	}
	options.Dtstart = e.Start
	r, err := rrule.NewRRule(*options)
	if err != nil {
		return e, fmt.Errorf("repeat rule: %w", err)
	}
	e.repeats = &rrule.Set{}
	e.repeats.RRule(r)
	for _, t := range skipped {
		e.repeats.ExDate(t)
	}
	return e, nil
}

// Weeks, days, hours, minutes and seconds, like "P2W" or "P1DT2H30M".
var durationFormat = regexp.MustCompile(`^\+?P(?:(\d{1,6})W)?(?:(\d{1,6})D)?(?:T(?:(\d{1,6})H)?(?:(\d{1,6})M)?(?:(\d{1,6})S)?)?$`)

// addDuration counts days in the calendar, because a day with a clock change does not have 24 hours.
func addDuration(start time.Time, value string) (time.Time, error) {
	parts := durationFormat.FindStringSubmatch(value)
	if parts == nil {
		return start, fmt.Errorf("duration %q", value)
	}
	var n [5]int
	for i := range n {
		n[i], _ = strconv.Atoi(parts[i+1]) // a missing part is 0
	}
	clock := time.Duration(n[2])*time.Hour + time.Duration(n[3])*time.Minute + time.Duration(n[4])*time.Second
	return start.AddDate(0, 0, 7*n[0]+n[1]).Add(clock), nil
}

func parseTime(p property, value string, zones zoneNames) (time.Time, error) {
	zone := zones.find(p.params["TZID"])
	switch {
	case len(value) == len("20261225"):
		return time.ParseInLocation("20060102", value, zone)
	case strings.HasSuffix(value, "Z"):
		return time.Parse("20060102T150405Z", value)
	}
	return time.ParseInLocation("20060102T150405", value, zone)
}

// Between returns everything that happens in [from, to), in order.
func (c Calendar) Between(from, to time.Time) []Event {
	type date struct {
		uid  string
		unix int64
	}
	replaced := map[date]bool{}
	for _, e := range c {
		if !e.replaces.IsZero() {
			replaced[date{e.uid, e.replaces.Unix()}] = true
		}
	}
	var found []Event
	add := func(e Event) {
		if e.Start.Before(to) && (e.End.After(from) || !e.Start.Before(from)) {
			found = append(found, e)
		}
	}
	for _, e := range c {
		switch {
		case e.cancelled:
		case e.repeats == nil:
			add(e.Event)
		default:
			length := e.End.Sub(e.Start)
			// One day more, because a day with a clock change is longer.
			for _, start := range e.repeats.Between(from.Add(-length).AddDate(0, 0, -1), to, true) {
				if !replaced[date{e.uid, start.Unix()}] {
					add(Event{Title: e.Title, Start: start, End: start.Add(length), AllDay: e.AllDay})
				}
			}
		}
	}
	slices.SortStableFunc(found, func(a, b Event) int { return a.Start.Compare(b.Start) })
	return found
}
