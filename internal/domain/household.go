package domain

import (
	"fmt"
	"math"
	"strings"
)

// People are the two people of the household. Only their names say who they are.
var People = []string{"person1", "person2"}

// What a person wants to reach every day.
const (
	GoalCalories = "calories"
	GoalMacros   = "macros"
)

// Profile is one person of the household with their daily goals.
type Profile struct {
	Person      string `json:"person" enum:"person1,person2"`
	DisplayName string `json:"display_name" doc:"Person 1 or Person 2 as long as has_name is false"`
	HasName     bool   `json:"has_name"`
	Goals       Goals  `json:"goals"`
}

// Named returns a profile with its name, or with a number when nobody has entered one.
func (p Profile) Named(name string) Profile {
	p.DisplayName, p.HasName = name, name != ""
	if !p.HasName {
		p.DisplayName = "Person " + strings.TrimPrefix(p.Person, "person")
	}
	return p
}

// Goals are for one day: either calories, or grams, from which the calories follow. Both together would contradict each other.
type Goals struct {
	By      string  `json:"by" enum:"calories,macros" doc:"calories: only kcal is a goal. macros: the grams are the goal, and the app calculates kcal from them"`
	Kcal    float64 `json:"kcal" minimum:"0" maximum:"20000" doc:"Send 0 when by is macros"`
	Protein float64 `json:"protein,omitempty" minimum:"0" maximum:"1000" doc:"In grams, only when by is macros"`
	Fat     float64 `json:"fat,omitempty" minimum:"0" maximum:"1000" doc:"In grams, only when by is macros"`
	Carbs   float64 `json:"carbs,omitempty" minimum:"0" maximum:"1000" doc:"In grams, only when by is macros"`
}

// Settled leaves only one kind of goal.
func (g Goals) Settled() (Goals, error) {
	if g.By == GoalMacros {
		g.Kcal = math.Round(4*g.Protein + 4*g.Carbs + 9*g.Fat)
	} else {
		g.Protein, g.Fat, g.Carbs = 0, 0, 0
	}
	if g.Kcal < 1 {
		return g, fmt.Errorf("%w: a goal must be more than nothing", ErrInvalid)
	}
	return g, nil
}
