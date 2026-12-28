package repo

import "github.com/JustCreature/cooky/internal/domain"

// macroColumns are the same in all tables that keep what was eaten or cooked.
const macroColumns = "kcal, protein, fat, carbs, fiber, fiber_estimated, fiber_unknown_kcal"

func macroFields(m *domain.Macros) []any {
	return []any{&m.Kcal, &m.Protein, &m.Fat, &m.Carbs, &m.Fiber, &m.FiberEstimated, &m.FiberUnknown}
}

func macroValues(m domain.Macros) []any {
	return []any{m.Kcal, m.Protein, m.Fat, m.Carbs, m.Fiber, m.FiberEstimated, m.FiberUnknown}
}

// all puts the arguments of a query together. Lists become part of it.
func all(args ...any) []any {
	var flat []any
	for _, a := range args {
		if list, ok := a.([]any); ok {
			flat = append(flat, list...)
		} else {
			flat = append(flat, a)
		}
	}
	return flat
}
