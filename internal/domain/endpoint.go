package domain

import "strings"

// Endpoint describes something the app can do, for its assistant.
type Endpoint struct {
	Method  string
	Path    string // with placeholders, such as /api/recipes/{id}
	Summary string
	Input   string // query and body, in short
	Confirm bool   // ask the person before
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
