package domain

import "math"

const (
	inPieces   = "pcs"
	inPackages = "pack"

	sameSize   = 0.01 // sizes that differ less than this part are the same, because of rounding
	aboutSame  = 0.35 // when only a guess of what a piece weighs compares them
	leastPiece = 0.1  // grams
)

// SettlePackage makes the size of a package, the pieces in it and the weight of one agree: two of them give the third. When all three are there and
// contradict each other, what is different from before counts, because somebody has just typed it, and otherwise the size and the pieces, which are
// printed on a package. Before is nil for something new.
func (d *ProductDraft) SettlePackage(before *ProductDraft) {
	if before == nil {
		before = d
	}
	size, pieces, weight := !equal(d.Package, before.Package), !equal(d.Pieces, before.Pieces), !equal(d.GramsPerPiece, before.GramsPerPiece)
	if d.DefaultUnit == inPieces { // what a package holds is the number of its pieces
		if d.Pieces != nil && (d.Package == nil || pieces && !size) {
			d.Package = d.Pieces
		}
		d.Pieces = d.Package
		return
	}
	switch {
	case d.Package != nil && d.Pieces != nil && d.GramsPerPiece != nil && near(*d.Pieces**d.GramsPerPiece, *d.Package, sameSize):
	case d.Package != nil && d.Pieces != nil && (d.GramsPerPiece == nil || !weight || size && pieces):
		d.GramsPerPiece = quotient(*d.Package, *d.Pieces)
	case d.GramsPerPiece == nil:
	case d.Package != nil && (d.Pieces == nil || !pieces):
		d.Pieces = quotient(*d.Package, *d.GramsPerPiece)
	case d.Pieces != nil:
		d.Package = new(hundredths(*d.Pieces * *d.GramsPerPiece))
	}
}

// StopCounting forgets the pieces when somebody has emptied their number, or the weight of one: with the size of the package, one of them would only
// bring the other one back.
func (d *ProductDraft) StopCounting(before ProductDraft) {
	if d.DefaultUnit == inPieces || !equal(d.Package, before.Package) {
		return
	}
	pieces, weight := !equal(d.Pieces, before.Pieces), !equal(d.GramsPerPiece, before.GramsPerPiece)
	if pieces && !weight && d.Pieces == nil || weight && !pieces && d.GramsPerPiece == nil {
		d.Pieces, d.GramsPerPiece = nil, nil
	}
}

// LearnPackage takes over what is newly known about the package. What was known about one of the same size stays, because a person may have
// corrected it, unless a person has typed the new values as well.
func (d *ProductDraft) LearnPackage(from ProductDraft, typed bool) {
	before := *d
	if from.GramsPerPiece != nil && (typed || d.GramsPerPiece == nil && from.Pieces != nil) {
		d.GramsPerPiece = from.GramsPerPiece
	}
	size, tolerance := from.packageIn(*d)
	switch {
	case size != nil && (typed || d.Package == nil || !near(*d.Package, *size, tolerance)):
		d.Package, d.Pieces = size, from.Pieces
		if from.Pieces != nil && from.DefaultUnit != inPieces { // there, it is often a guess
			d.GramsPerPiece = from.GramsPerPiece
		}
	case from.Pieces != nil && (typed || d.Pieces == nil):
		d.Pieces = from.Pieces
	}
	d.SettlePackage(&before)
}

// packageIn is the size of the package in the unit of the same product as somebody else knows it, and how exact that is.
func (d ProductDraft) packageIn(other ProductDraft) (size *float64, tolerance float64) {
	switch {
	case other.DefaultUnit == inPieces && d.Pieces != nil:
		return d.Pieces, sameSize
	case d.Package == nil || (d.DefaultUnit == inPieces) == (other.DefaultUnit == inPieces):
		return d.Package, sameSize
	}
	grams, ok := d.Grams(*d.Package, d.DefaultUnit)
	if !ok {
		return nil, 0
	}
	if amount, ok := other.InUnit(grams, "g"); ok && amount > 0 {
		return &amount, aboutSame
	}
	return nil, 0
}

// Portion describes an amount of a product for the diary, such as "150 g" or "2 pcs (120 g)", and says how many grams that is. It returns
// false when the product does not know this unit.
func (d ProductDraft) Portion(amount float64, unit string) (text string, grams float64, ok bool) {
	grams, ok = d.Grams(amount, unit)
	text = plain(amount) + " " + unit
	if ok && (unit == inPieces || unit == inPackages) {
		text += " (" + FormatAmount(grams, d.weighedIn()) + ")"
	}
	return text, grams, ok
}

// weighedIn is the unit for an amount of grams.
func (d ProductDraft) weighedIn() string {
	if d.DefaultUnit == "ml" {
		return "ml"
	}
	return "g"
}

func equal(a, b *float64) bool { return a == b || a != nil && b != nil && *a == *b }

func near(a, b, tolerance float64) bool { return math.Abs(a-b) <= tolerance*max(a, b) }

// quotient is nil when it makes no sense, such as 1000 pieces in a package of 5 g.
func quotient(a, b float64) *float64 {
	if q := hundredths(a / b); q >= leastPiece && q <= MaxAmount {
		return &q
	}
	return nil
}
