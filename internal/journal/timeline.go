package journal

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	clockTime = "15:04"
	mostShown = 300 // characters of a value. The file has all of it
)

// event is a line of a file, with its fields in the order in which they were written.
type event struct {
	at                          time.Time
	kind, conversation, request string
	fields                      []field
}

type field struct {
	name  string
	value json.RawMessage
}

// Print writes the events of a day as a timeline for people: the steps of a request are below it. Without a day it is today. From and to are times
// like "18:30", and can be empty.
func (j *Journal) Print(out io.Writer, day, from, to string) error {
	date := j.Now().In(j.Zone)
	var err error
	if day != "" {
		if date, err = time.ParseInLocation(time.DateOnly, day, j.Zone); err != nil {
			return fmt.Errorf("the day must look like 2026-12-30, not %q", day)
		}
	}
	for _, clock := range []string{from, to} {
		if _, err := time.Parse(clockTime, clock); clock != "" && err != nil {
			return fmt.Errorf("a time must look like 18:30, not %q", clock)
		}
	}
	day = date.Format(time.DateOnly)
	raw, err := os.ReadFile(filepath.Join(j.Dir, day+".jsonl")) //nolint:gosec // the day was checked above
	if errors.Is(err, fs.ErrNotExist) {
		_, err = fmt.Fprintf(out, "Nothing was written down on %s.\n", day)
		return err
	}
	if err != nil {
		return err
	}
	var all []event
	for line := range bytes.Lines(raw) {
		if e, err := read(line); err == nil { // the last line can be half written
			all = append(all, e)
		}
	}
	var text strings.Builder
	fmt.Fprintln(&text, date.Format("Monday, 2006-01-02"))
	for _, group := range together(all, func(e event) string { return e.conversation + e.lone() }) {
		group = group.headed()
		if !group.between(from, to, j.Zone) {
			continue
		}
		text.WriteString("\n")
		if group[0].conversation == "" {
			group.print(&text, j.Zone, 0)
			continue
		}
		for i, request := range together(group, func(e event) string { return e.request }) {
			request.headed().print(&text, j.Zone, min(i, 1))
		}
	}
	_, err = io.WriteString(out, text.String())
	return err
}

// lone is the request, for events without a conversation.
func (e event) lone() string {
	if e.conversation != "" {
		return ""
	}
	return e.request
}

func read(line []byte) (event, error) {
	var e event
	in := json.NewDecoder(bytes.NewReader(line))
	if _, err := in.Token(); err != nil {
		return e, err
	}
	for in.More() {
		name, err := in.Token()
		if err != nil {
			return e, err
		}
		f := field{name: fmt.Sprint(name)}
		if err := in.Decode(&f.value); err != nil {
			return e, err
		}
		switch f.name {
		case "time":
			err = json.Unmarshal(f.value, &e.at)
		case "kind":
			err = json.Unmarshal(f.value, &e.kind)
		case "conversation":
			err = json.Unmarshal(f.value, &e.conversation)
		case "request":
			err = json.Unmarshal(f.value, &e.request)
		default:
			e.fields = append(e.fields, f)
		}
		if err != nil {
			return e, err
		}
	}
	return e, nil
}

// events that belong together.
type events []event

// together puts events with the same key where the first of them is. Those without a key stay alone.
func together(all []event, key func(event) string) []events {
	var groups []events
	places := map[string]int{}
	for _, e := range all {
		k := key(e)
		if at, known := places[k]; known && k != "" {
			groups[at] = append(groups[at], e)
			continue
		}
		places[k] = len(groups)
		groups = append(groups, events{e})
	}
	return groups
}

// between reports whether something of the group happened in this time.
func (g events) between(from, to string, zone *time.Location) bool {
	return slices.ContainsFunc(g, func(e event) bool {
		clock := e.at.In(zone).Format(clockTime)
		return clock >= from && (to == "" || clock <= to)
	})
}

// headed puts first what says what the group is about. That is written down when it is complete, so some steps can be before it.
func (g events) headed() events {
	at := slices.IndexFunc(g, func(e event) bool { return e.kind == Started || e.kind == Changed })
	if at <= 0 {
		return g
	}
	return slices.Concat(events{g[at]}, g[:at], g[at+1:])
}

// print writes a request with its steps.
func (g events) print(out *strings.Builder, zone *time.Location, depth int) {
	for i, e := range g {
		if i == 1 && e.request != "" {
			depth++
		}
		fmt.Fprintf(out, "%s  %s%s", e.at.In(zone).Format(time.TimeOnly), strings.Repeat("  ", depth), e)
		if i == 0 && e.request != "" {
			fmt.Fprintf(out, " request=%s", e.request) // feedback refers to it
		}
		out.WriteString("\n")
	}
}

func (e event) String() string {
	parts := []string{e.kind}
	for _, f := range e.fields {
		parts = append(parts, f.String())
	}
	return strings.Join(parts, " ")
}

func (f field) String() string {
	var text string
	if json.Unmarshal(f.value, &text) != nil {
		text = string(f.value)
	}
	if utf8.RuneCountInString(text) > mostShown {
		text = string([]rune(text)[:mostShown]) + "…"
	}
	text = strings.ReplaceAll(strings.TrimSpace(text), "\n", " / ")
	switch {
	case f.name == "text":
		return "“" + text + "”"
	case f.name == "method", f.name == "path", f.name == "operation", f.name == "call":
		return text
	case f.name == "ms":
		var ms float64
		_ = json.Unmarshal(f.value, &ms)
		return fmt.Sprintf("(%.1f s)", ms/1000)
	case text == "true":
		return strings.ReplaceAll(f.name, "_", " ")
	}
	return f.name + "=" + text
}
