package domain

// mostPer100 is how many grams of protein, fat, carbs and fiber 100 g can contain on a label, which has rounded numbers.
const mostPer100 = 101

// GivenMacros are values that somebody states: a person, a nutrition table or a model. Unlike Macros, they can leave the fiber out.
type GivenMacros struct {
	Kcal    float64  `json:"kcal" minimum:"0" maximum:"20000"`
	Protein float64  `json:"protein" minimum:"0" maximum:"2000"`
	Fat     float64  `json:"fat" minimum:"0" maximum:"2000"`
	Carbs   float64  `json:"carbs" minimum:"0" maximum:"2000" doc:"Without the fiber, as on European labels"`
	Fiber   *float64 `json:"fiber,omitempty" minimum:"0" maximum:"1000" doc:"Leave it out when nobody knows it. 0 means that there is none"`
}

// Macros are the values as an amount that can be added up. The source says whether the fiber is only an estimate.
func (g GivenMacros) Macros(source string) Macros {
	return Macros{Kcal: g.Kcal, Protein: g.Protein, Fat: g.Fat, Carbs: g.Carbs}.withFiber(g.Fiber, source)
}

// Times multiplies the values.
func (g GivenMacros) Times(factor float64) GivenMacros {
	g.Kcal, g.Protein, g.Fat, g.Carbs = g.Kcal*factor, g.Protein*factor, g.Fat*factor, g.Carbs*factor
	if g.Fiber != nil {
		g.Fiber = new(*g.Fiber * factor)
	}
	return g
}

// Given are the values of an entry as somebody would send them. The fiber is missing when it is not known for all of it.
func (m Macros) Given() GivenMacros {
	g := GivenMacros{Kcal: m.Kcal, Protein: m.Protein, Fat: m.Fat, Carbs: m.Carbs}
	if m.FiberUnknown == 0 {
		g.Fiber = &m.Fiber
	}
	return g
}

// agree makes an estimate fit together. A model mixes amounts sometimes: the calories of two pieces, and the fat of 100 g. Then the calories are right, because
// people see them, and the others follow in proportion.
func (g GivenMacros) agree() GivenMacros {
	energy := 4*g.Protein + 9*g.Fat + 4*g.Carbs
	switch {
	case g.Kcal == 0:
		g.Kcal = energy
	case energy > 1.4*g.Kcal+20:
		kcal := g.Kcal
		g = g.Times(kcal / energy)
		g.Kcal = kcal
	}
	return g
}

func (m Macros) withFiber(fiber *float64, source string) Macros {
	m.Fiber, m.FiberEstimated, m.FiberUnknown = 0, 0, 0
	switch {
	case fiber == nil:
		m.FiberUnknown = m.Kcal
	case source == SourceEstimate:
		m.Fiber, m.FiberEstimated = *fiber, *fiber
	default:
		m.Fiber = *fiber
	}
	return m
}

// Corrected are the values that a person has typed. What they do not say about the fiber stays as it was.
func (m Macros) Corrected(g GivenMacros) Macros {
	typed := g.Macros(SourceManual)
	if g.Fiber != nil {
		return typed
	}
	typed.Fiber, typed.FiberEstimated = m.Fiber, m.FiberEstimated
	if m.Kcal > 0 {
		typed.FiberUnknown = typed.Kcal * m.FiberUnknown / m.Kcal
	}
	return typed
}

// fiberRank says how good a source of fiber is. What is on a package goes before the database, both before an estimate, and what a
// person has typed before everything.
func (d ProductDraft) fiberRank() int {
	if d.Fiber == nil {
		return 0
	}
	switch d.FiberSource {
	case SourceEstimate:
		return 1
	case SourceFacts:
		return 2
	case SourceLabel:
		return 3
	default:
		return 4
	}
}

// LearnFiber takes the fiber of another draft of the same product when that knows it better.
func (d *ProductDraft) LearnFiber(from ProductDraft) {
	if from.fiberRank() > d.fiberRank() {
		d.Fiber, d.FiberSource = from.Fiber, from.FiberSource
	}
}

// SettleFiber makes the source fit the value: without a source, somebody has typed it, and nothing has no source. An estimate is not more than what
// the other values leave room for, because these are better known.
func (d *ProductDraft) SettleFiber() {
	switch {
	case d.Fiber == nil:
		d.FiberSource = ""
	case d.FiberSource == "":
		d.FiberSource = SourceManual
	case d.FiberSource == SourceEstimate:
		fiber := min(*d.Fiber, hundredths(max(0, mostPer100-d.Protein-d.Fat-d.Carbs)))
		d.Fiber = &fiber
	}
}

// Overfull reports whether the values are impossible. Often the carbs include the fiber then, as on American labels.
func (d ProductDraft) Overfull() bool {
	sum := d.Protein + d.Fat + d.Carbs
	if d.Fiber != nil && d.FiberSource != SourceEstimate {
		sum += *d.Fiber
	}
	return sum > mostPer100
}
