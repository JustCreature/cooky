package domain

import (
	"encoding/json"
	"strings"
)

// Endpoint describes something the app can do, for its assistant.
type Endpoint struct {
	Method  string
	Path    string // with placeholders, such as /api/recipes/{id}
	Summary string
	Input   string         // query and body, in short
	Schema  map[string]any // of the body of an action, as Gemini wants it
	Confirm string         // when to ask the person before: Always, or when a field of the body has this value
	Area    string         // of the app
}

// Action returns the name of the action, or nothing for any other endpoint.
func (e Endpoint) Action() string {
	if name, found := strings.CutPrefix(e.Path, ActionPath); found {
		return name
	}
	return ""
}

// Always is for endpoints that destroy something with every call.
const Always = "always"

// NeedsYes reports whether a person has to agree to a call first.
func (e Endpoint) NeedsYes(body string) bool {
	if e.Confirm == "" || e.Confirm == Always {
		return e.Confirm == Always
	}
	var fields map[string]any
	_ = json.Unmarshal([]byte(body), &fields) // the endpoint refuses what is no JSON
	for _, value := range fields {
		if value == e.Confirm {
			return true
		}
	}
	return false
}

// String is one line of the list that the assistant gets.
func (e Endpoint) String() string {
	line := e.Method + " " + e.Path + ": " + e.Summary + "."
	if e.Input != "" {
		line += " " + e.Input
	}
	return line
}

// Matches reports whether a call with real values goes to this endpoint.
func (e Endpoint) Matches(method, address string) bool {
	path, _, _ := strings.Cut(address, "?")
	want, got := strings.Split(e.Path, "/"), strings.Split(path, "/")
	if method != e.Method || len(want) != len(got) {
		return false
	}
	for i, part := range want {
		if strings.HasPrefix(part, "{") {
			if strings.Trim(got[i], ".") == "" || strings.ContainsAny(got[i], "{}%\\#") {
				return false
			}
		} else if part != got[i] {
			return false
		}
	}
	return true
}
