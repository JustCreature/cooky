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

// How sure we are of the values of a package, in percent.
const (
	sureBoth    = 98 // the nutrition table on a photo and the database agree
	sureLabel   = 95 // only the table
	sureFacts   = 85 // only the database, which volunteers fill
	sureDiffers = 80 // the table, but the database says something else
	sureWrong   = 60 // the nutrients do not add up to the energy, so one of the numbers is wrong

	clearLabel = 80 // how sure somebody has to be that they have read a table well
)

// FactsOrigin rates an entry of Open Food Facts. Volunteers type the values, and a mistake usually shows,
// because the nutrients then do not add up to the energy.
func FactsOrigin(d ProductDraft) Origin {
	if !d.addsUp() {
		return From(SourceFacts, sureWrong)
	}
	return From(SourceFacts, sureFacts)
}

// LabelOrigin rates the values of a nutrition table, which somebody has read with this confidence. Facts are what the database says about the same
// package, or nil. The photo is better than the database, but when they differ, we are less sure.
func LabelOrigin(d ProductDraft, confidence int, facts *ProductDraft) Origin {
	switch {
	case !d.addsUp():
		confidence = min(confidence, sureWrong)
	case confidence < clearLabel:
	case facts == nil:
		confidence = sureLabel
	case d.Agrees(*facts):
		confidence = sureBoth
	default:
		confidence = sureDiffers
	}
	return From(SourceLabel, confidence)
}

// addsUp reports whether the nutrients explain the energy.
func (d ProductDraft) addsUp() bool {
	expected := 4*d.Protein + 4*d.Carbs + 9*d.Fat
	if d.Fiber != nil {
		expected += 2 * *d.Fiber
	}
	return math.Abs(d.Kcal-expected) <= max(15, d.Kcal*0.2) // fibre and alcohol explain small differences
}

// Agrees reports whether two sources say the same about a product, up to 10% apart. Tiny values are rounded.
func (d ProductDraft) Agrees(other ProductDraft) bool {
	same := func(a, b, tiny float64) bool { return math.Abs(a-b) <= max(tiny, max(a, b)*0.1) }
	return same(d.Kcal, other.Kcal, 5) && same(d.Protein, other.Protein, 0.5) && same(d.Fat, other.Fat, 0.5) && same(d.Carbs, other.Carbs, 0.5)
}

// SameValues reports whether the nutrition of two drafts is equal.
func (d ProductDraft) SameValues(other ProductDraft) bool {
	return d.Kcal == other.Kcal && d.Protein == other.Protein && d.Fat == other.Fat && d.Carbs == other.Carbs
}

// Clear reports whether somebody has read these values well.
func (o Origin) Clear() bool { return o.Confidence != nil && *o.Confidence >= clearLabel }

// Confirmed reports whether a nutrition table and the database said the same.
func (o Origin) Confirmed() bool {
	return o.Source == SourceLabel && o.Confidence != nil && *o.Confidence >= sureBoth
}

// Rank orders where values come from: what a person has typed, a nutrition table that was read well, the database, and what is only likely.
func (o Origin) Rank() int {
	switch {
	case o.Source == SourceManual:
		return 4
	case o.Source == SourceLabel && o.Clear():
		return 3
	case o.Source == SourceFacts && o.Confidence != nil && *o.Confidence > sureWrong:
		return 2
	case o.Source == SourceShopping || o.Source == "":
		return 0
	}
	return 1
}

// Complete reports whether another photo of the package has nothing to add. Nobody counts pieces of something that is measured in ml.
func (p Product) Complete() bool {
	return p.Barcode != "" && p.Package != nil && (p.Pieces != nil || p.DefaultUnit == "ml") && p.Rank() >= 3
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
