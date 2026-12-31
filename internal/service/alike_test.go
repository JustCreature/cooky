package service

import "testing"

// Two people report the same breakfast, one after the other. Only what somebody really repeats is skipped.
func TestAlike(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"Estimate the calories for the burger recipe.", "Yes, estimate calories for the burger recipe, please", true},
		{"Alex had 100 g of skyr for lunch", "Alex had 100 g of the skyr for lunch", true},
		{"Kannst du bitte Butter auf die Liste setzen", "Butter auf die Liste setzen, kannst du?", true},
		{"Alex had two eggs for breakfast today", "Kim had two eggs for breakfast today", false},
		{"I had two eggs for breakfast today", "We had two eggs for breakfast today", false},
		{"Alex had two eggs for breakfast today", "Alex had three eggs for breakfast today", false},
		{"Alex had 2 eggs for breakfast today", "Alex had 2 more eggs for breakfast today", false},
		{"Add butter to the shopping list, please", "Add bread to the shopping list, please", false},
		{"There was cheese in the salad today", "There was no cheese in the salad today", false},
	} {
		if alike(c.a, c.b) != c.want || alike(c.b, c.a) != c.want {
			t.Errorf("alike(%q, %q) is not %t", c.a, c.b, c.want)
		}
	}
}
