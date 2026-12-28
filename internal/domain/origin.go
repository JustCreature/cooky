package domain

import "math"

// Sources of nutrition values.
const (
	SourceManual   = "manual"
	SourceShopping = "shopping" // bought from the shopping list, nutrition not known yet
	SourceFacts    = "off"      // Open Food Facts
	SourceLabel    = "label"    // Gemini read the nutrition table on a photo
	SourceEstimate = "estimate" // Gemini's typical values for this food
	SourceMixed    = "mixed"    // a dish or a day with several sources
)

// Origin says where nutrition values come from and how reliable they are.
type Origin struct {
	Source     string `json:"source" enum:"manual,shopping,off,label,estimate,mixed"`
	Confidence *int   `json:"confidence,omitempty" minimum:"0" maximum:"100" doc:"How reliable the nutrition is, in percent. Missing when nobody knows"`
}

// From returns an origin. The confidence is cut to 0 to 100.
func From(source string, confidence int) Origin {
	confidence = min(max(confidence, 0), 100)
	return Origin{Source: source, Confidence: &confidence}
}

// Settled fills in what the source alone decides: people know what they type, and a product that was only
// bought has no nutrition to be sure of.
func (o Origin) Settled() Origin {
	switch o.Source {
	case SourceManual, "":
		return From(SourceManual, 100)
	case SourceShopping:
		return Origin{Source: SourceShopping}
	}
	return o
}

// FactsOrigin rates an entry of Open Food Facts. Volunteers type the values, and a mistake usually shows,
// because the nutrients then do not add up to the energy.
func FactsOrigin(d ProductDraft) Origin {
	expected := 4*d.Protein + 4*d.Carbs + 9*d.Fat
	if d.Fiber != nil {
		expected += 2 * *d.Fiber
	}
	if math.Abs(d.Kcal-expected) > max(15, d.Kcal*0.2) { // fibre and alcohol explain small differences
		return From(SourceFacts, 60)
	}
	return From(SourceFacts, 95)
}

// Blend combines the origins of the parts of a dish or a day. Parts count by their calories, so the oil
// matters and the salt does not. When nothing has calories, as with water and tea, all parts count the same.
type Blend struct{ heavy, light tally }

type tally struct {
	weight, sure float64
	source       string
	unknown      bool
}

// Add adds a part.
func (b *Blend) Add(kcal float64, o Origin) {
	if kcal > 0 {
		b.heavy.add(kcal, o)
	} else {
		b.light.add(1, o)
	}
}

func (t *tally) add(weight float64, o Origin) {
	switch t.source {
	case "", o.Source:
		t.source = o.Source
	default:
		t.source = SourceMixed
	}
	if o.Confidence == nil {
		t.unknown = true
		return
	}
	t.weight += weight
	t.sure += weight * float64(*o.Confidence)
}

// Origin returns the result. The confidence is unknown as soon as it is unknown for one part.
func (b *Blend) Origin() Origin {
	t := b.heavy
	if t.source == "" {
		t = b.light
	}
	switch {
	case t.source == "":
		return Origin{Source: SourceManual}
	case t.unknown:
		return Origin{Source: t.source}
	}
	return From(t.source, int(math.Round(t.sure/t.weight)))
}
