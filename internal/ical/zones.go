package ical

import (
	"cmp"
	"log/slog"
	"time"
)

// Outlook and Exchange write the names that Windows uses. These are the common ones in Europe and North America.
var windowsZones = map[string]string{
	"GMT Standard Time":              "Europe/London",
	"W. Europe Standard Time":        "Europe/Berlin",
	"Central Europe Standard Time":   "Europe/Budapest",
	"Romance Standard Time":          "Europe/Paris",
	"Central European Standard Time": "Europe/Warsaw",
	"E. Europe Standard Time":        "Europe/Chisinau",
	"FLE Standard Time":              "Europe/Helsinki",
	"GTB Standard Time":              "Europe/Bucharest",
	"Russian Standard Time":          "Europe/Moscow",
	"Eastern Standard Time":          "America/New_York",
	"Central Standard Time":          "America/Chicago",
	"Mountain Standard Time":         "America/Denver",
	"Pacific Standard Time":          "America/Los_Angeles",
}

// zoneNames finds the time zones that one calendar names.
type zoneNames struct {
	home  *time.Location // for times without a zone, or with an unknown one
	known map[string]*time.Location
}

func (z zoneNames) find(name string) *time.Location {
	if name == "" {
		return z.home
	}
	if zone, ok := z.known[name]; ok {
		return zone
	}
	zone, err := time.LoadLocation(cmp.Or(windowsZones[name], name))
	if err != nil {
		slog.Warn("calendar time zone is unknown, the times of its events may be wrong", "name", name)
		zone = z.home
	}
	z.known[name] = zone // the warning comes once and not for every event
	return zone
}
