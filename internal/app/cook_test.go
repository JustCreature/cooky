package app_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

var ramen = map[string]any{
	"title": "Spicy Miso Ramen", "servings": 2, "est_total_sec": 1500,
	"steps": []map[string]any{
		{"title": "Prep aromatics", "text": "Mince garlic and ginger.", "est_timer_sec": 0},
		{"title": "Simmer broth", "text": "Add stock and miso.", "est_timer_sec": 720},
		{"title": "Cook noodles", "text": "Boil until al dente.", "est_timer_sec": 180},
	},
	"ingredients": []map[string]any{
		{"name": "Ramen noodles", "amount": 200, "unit": "g", "store_category": "pantry"},
		{"name": "Eggs", "amount": 2, "unit": "pcs", "store_category": "protein"},
	},
}

type active struct {
	Session *domain.Session
	Now     time.Time
}

func (k kitchen) active(t *testing.T) active {
	t.Helper()
	return call[active](t, k, http.MethodGet, "/api/cooking/active", nil)
}

func (k kitchen) timer(t *testing.T, step int, action string, delta int) {
	t.Helper()
	id := k.active(t).Session.Timers[step-1].ID
	call[any](t, k, http.MethodPost, fmt.Sprintf("/api/cooking/timers/%d", id), map[string]any{"action": action, "delta_sec": delta})
}

func (k kitchen) cook(t *testing.T, recipe domain.Recipe) {
	t.Helper()
	call[any](t, k, http.MethodPost, "/api/cooking/start", map[string]any{"recipe_id": recipe.ID})
}

func TestRecipeLibrary(t *testing.T) {
	k := start(t)
	created := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	path := fmt.Sprintf("/api/recipes/%d", created.ID)
	call[any](t, k, http.MethodPatch, path, map[string]any{"is_favorite": true})

	got := call[domain.Recipe](t, k, http.MethodGet, path, nil)
	if got.Title != "Spicy Miso Ramen" || !got.IsFavorite || got.Status != "planned" || got.SourceType != "manual" {
		t.Errorf("recipe = %+v", got.RecipeSummary)
	}
	if len(got.Steps) != 3 || got.Steps[1].StepNum != 2 || got.Steps[1].EstTimerSec != 720 {
		t.Errorf("steps = %+v", got.Steps)
	}
	if len(got.Ingredients) != 2 || got.Ingredients[1].Unit != "pcs" {
		t.Errorf("ingredients = %+v", got.Ingredients)
	}

	call[any](t, k, http.MethodDelete, path, nil)
	if list := call[[]domain.RecipeSummary](t, k, http.MethodGet, "/api/recipes", nil); len(list) != 0 {
		t.Errorf("list after delete = %+v", list)
	}
	if code, _ := k.send(t, http.MethodGet, path, nil); code != 404 {
		t.Errorf("deleted recipe = %d, want 404", code)
	}
}

func TestCookingSessionFromStartToFinish(t *testing.T) {
	k := start(t)
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	if k.active(t).Session != nil {
		t.Fatal("a session exists before cooking starts")
	}
	k.cook(t, recipe)
	k.timer(t, 1, "done", 0)
	k.timer(t, 2, "start", 0)
	k.clock.Advance(5 * time.Minute)

	got := k.active(t)
	broth := got.Session.Timers[1]
	if left := broth.EndsAt.Sub(got.Now); left != 7*time.Minute {
		t.Errorf("time left = %s, want 7m", left)
	}
	k.timer(t, 2, "adjust", 60)
	k.clock.Advance(10 * time.Minute) // two minutes over the adjusted 13
	k.timer(t, 2, "done", 0)
	k.timer(t, 3, "start", 0)
	k.clock.Advance(3 * time.Minute)
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed"})

	if k.active(t).Session != nil {
		t.Error("session is still active")
	}
	cooked := call[domain.Recipe](t, k, http.MethodGet, fmt.Sprintf("/api/recipes/%d", recipe.ID), nil)
	if cooked.Status != "cooked" || cooked.LastActualSec == nil || *cooked.LastActualSec != 18*60 {
		t.Errorf("recipe after cooking = %+v", cooked.RecipeSummary)
	}
	var saved []string
	rows, err := k.conn.QueryContext(t.Context(), "SELECT status || ' ' || coalesce(actual_sec, '-') FROM session_timers ORDER BY step_num")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var row string
		if err := rows.Scan(&row); err != nil {
			t.Fatal(err)
		}
		saved = append(saved, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(saved, ", "); got != "done -, done 900, done 180" {
		t.Errorf("saved durations = %q", got)
	}
}

func TestOnlyOneSessionAtATime(t *testing.T) {
	k := start(t)
	first := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	second := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	k.cook(t, first)
	k.timer(t, 2, "start", 0)
	k.cook(t, first) // tapping Start twice must not restart the timers
	if k.active(t).Session.Timers[1].Status != "running" {
		t.Error("starting the same recipe again reset its timers")
	}
	if code, body := k.send(t, http.MethodPost, "/api/cooking/start", map[string]any{"recipe_id": second.ID}); code != 409 {
		t.Errorf("second session = %d %s, want 409", code, body)
	}
	if code, _ := k.send(t, http.MethodDelete, fmt.Sprintf("/api/recipes/%d", first.ID), nil); code != 409 {
		t.Errorf("deleting the active recipe = %d, want 409", code)
	}

	timer := fmt.Sprintf("/api/cooking/timers/%d", k.active(t).Session.Timers[1].ID)
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "abandoned"})
	if got := call[domain.Recipe](t, k, http.MethodGet, fmt.Sprintf("/api/recipes/%d", first.ID), nil); got.Status != "planned" {
		t.Errorf("abandoned recipe is %q, want planned", got.Status)
	}
	if code, _ := k.send(t, http.MethodPost, timer, map[string]any{"action": "start"}); code != 404 {
		t.Errorf("timer of a closed session = %d, want 404", code)
	}
	if code, _ := k.send(t, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed"}); code != 404 {
		t.Errorf("finishing twice = %d, want 404", code)
	}
}

// atOnce sends requests at the same time and returns their status codes in the same order.
func atOnce(requests ...func() int) []int {
	codes := make([]int, len(requests))
	var wg sync.WaitGroup
	for i, send := range requests {
		wg.Go(func() { codes[i] = send() })
	}
	wg.Wait()
	return codes
}

// The races below need luck to go wrong, so every test tries a few times.
const attempts = 20

func TestStartingAtTheSameTime(t *testing.T) {
	k := start(t)
	first := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	second := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	cook := func(recipe domain.Recipe) func() int {
		return func() int {
			code, _ := k.send(t, http.MethodPost, "/api/cooking/start", map[string]any{"recipe_id": recipe.ID})
			return code
		}
	}
	for range attempts {
		if codes := atOnce(cook(first), cook(first), cook(first)); !slices.Equal(codes, []int{204, 204, 204}) {
			t.Fatalf("starting the same recipe = %v, want 204 for all", codes)
		}
		call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "abandoned"})

		codes := atOnce(cook(first), cook(second))
		if slices.Sort(codes); !slices.Equal(codes, []int{204, 409}) {
			t.Fatalf("starting two recipes = %v, want one 204 and one 409", codes)
		}
		call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "abandoned"})
	}
}

func TestDeletingARecipeWhileItStarts(t *testing.T) {
	k := start(t)
	for range attempts {
		recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
		codes := atOnce(func() int {
			code, _ := k.send(t, http.MethodPost, "/api/cooking/start", map[string]any{"recipe_id": recipe.ID})
			return code
		}, func() int {
			code, _ := k.send(t, http.MethodDelete, fmt.Sprintf("/api/recipes/%d", recipe.ID), nil)
			return code
		})
		switch {
		case slices.Equal(codes, []int{204, 409}):
			call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "abandoned"})
		case !slices.Equal(codes, []int{404, 204}):
			t.Fatalf("start and delete = %v, want only one to succeed", codes)
		}
	}
}

func TestFinishKeepsAnAdjustmentMadeAtTheSameTime(t *testing.T) {
	k := start(t)
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	for range attempts {
		k.cook(t, recipe)
		k.timer(t, 2, "start", 0)
		id := k.active(t).Session.Timers[1].ID
		codes := atOnce(func() int {
			code, _ := k.send(t, http.MethodPost, fmt.Sprintf("/api/cooking/timers/%d", id), map[string]any{"action": "adjust", "delta_sec": 60})
			return code
		}, func() int {
			code, _ := k.send(t, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed"})
			return code
		})
		var saved int
		if err := k.conn.QueryRowContext(t.Context(), "SELECT adjust_sec FROM session_timers WHERE id = ?", id).Scan(&saved); err != nil {
			t.Fatal(err)
		}
		if codes[1] != 204 || (codes[0] == 204) != (saved == 60) {
			t.Fatalf("adjust and finish = %v, but the saved adjustment is %d", codes, saved)
		}
	}
}
