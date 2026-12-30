package exam

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// What became of a case.
const (
	passed    = "passed"
	notPassed = "failed"
	notJudged = "not judged" // because of a limit or a model that is overloaded. It says nothing about the assistant
)

// Exam is a run with its results, as it is stored.
type Exam struct {
	Began   string   `json:"began"`
	Version string   `json:"version"` // of the app
	Model   string   `json:"model"`
	Cases   string   `json:"cases,omitempty"` // part of their names, when not all of them run
	Repeat  int      `json:"repeat"`
	Results []Result `json:"results"`
}

// Result is what became of one case, with everything that is needed to understand it.
type Result struct {
	Case    string   `json:"case"`
	Run     int      `json:"run"`
	Outcome string   `json:"outcome"`
	Wrong   []string `json:"wrong,omitempty"`
	Talk    []Said   `json:"talk"`
}

// Said is one sentence, and what came of it.
type Said struct {
	Say       string     `json:"say"`
	Reply     string     `json:"reply"`
	Changes   []string   `json:"changes"` // in the app, since the case began
	Questions []Question `json:"questions"`
}

// cost is what something has needed.
type cost struct {
	requests, errors, tokens int
	seconds                  float64
}

func (c cost) plus(o cost) cost {
	return cost{c.requests + o.requests, c.errors + o.errors, c.tokens + o.tokens, c.seconds + o.seconds}
}

func (c cost) String() string {
	return fmt.Sprintf("%d requests (%d of them failed), %d thousand tokens, %.0f seconds of answers", c.requests, c.errors, c.tokens/1000, c.seconds)
}

func (r Result) cost() cost {
	var sum cost
	for _, said := range r.Talk {
		for _, q := range said.Questions {
			sum = sum.plus(cost{q.Requests, q.Errors, q.In + q.Thoughts + q.Out, q.Seconds})
		}
	}
	return sum
}

func (e *Exam) cost() cost {
	var sum cost
	for _, r := range e.Results {
		sum = sum.plus(r.cost())
	}
	return sum
}

func (r Result) line() string {
	return strings.TrimSpace(fmt.Sprintf("%s: %s. %s", r.Case, r.Outcome, strings.Join(r.Wrong, "; ")))
}

func load(file string) (*Exam, error) {
	raw, err := os.ReadFile(file) //nolint:gosec // the person who runs the exam has chosen it
	if err != nil {
		return nil, err
	}
	var e Exam
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil, fmt.Errorf("%s has no results of an exam: %w", file, err)
	}
	return &e, nil
}

// add stores a result instead of an earlier one that nobody could judge.
func (e *Exam) add(result Result) {
	e.Results = slices.DeleteFunc(e.Results, func(r Result) bool { return r.Case == result.Case && r.Run == result.Run })
	e.Results = append(e.Results, result)
}

// save writes everything at once, so that an interruption never leaves half a file.
func (e *Exam) save(file string) error {
	raw, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(file+".new", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(file+".new", file)
}

// row is a case with all of its runs.
type row struct {
	name           string
	passed, judged int
	wrong          []string
	runs           int
	cost           cost
}

func (r row) share() float64 { return float64(r.passed) / float64(max(1, r.judged)) }

func (r row) outcome() string {
	why := strings.Join(slices.Compact(r.wrong), "; ")
	switch {
	case r.judged == 0:
		return notJudged + ": " + why
	case r.passed == r.judged:
		return passed
	case r.runs == 1:
		return "FAILED: " + why
	}
	return fmt.Sprintf("%d of %d: %s", r.passed, r.judged, why)
}

func (e *Exam) rows() []row {
	var rows []row
	for _, r := range e.Results {
		at := slices.IndexFunc(rows, func(o row) bool { return o.name == r.Case })
		if at < 0 {
			at, rows = len(rows), append(rows, row{name: r.Case})
		}
		o := &rows[at]
		o.runs, o.cost, o.wrong = o.runs+1, o.cost.plus(r.cost()), append(o.wrong, r.Wrong...)
		if r.Outcome != notJudged {
			o.judged++
		}
		if r.Outcome == passed {
			o.passed++
		}
	}
	return rows
}

// score is the share of the cases that passed. One that passed two of three times counts two thirds.
func score(rows []row) (share float64, judged int) {
	for _, r := range rows {
		if r.judged > 0 {
			share, judged = share+r.share(), judged+1
		}
	}
	return share / float64(max(1, judged)), judged
}

const (
	nameWidth = 52
	lineWidth = 110 // for what was wrong. The file has all of it
)

// report prints a table with all results.
func (e *Exam) report(out io.Writer, all []Case) error {
	order := func(name string) int { return slices.IndexFunc(all, func(c Case) bool { return c.Name == name }) }
	rows := e.rows()
	slices.SortStableFunc(rows, func(a, b row) int { return cmp.Compare(order(a.name), order(b.name)) })
	var table strings.Builder
	fmt.Fprintf(&table, "\n%-*s %9s %9s %8s  %s\n", nameWidth, "Case", "Requests", "Tokens", "Seconds", "Result")
	for _, r := range rows {
		fmt.Fprintf(&table, "%s %9d %8dk %8.1f  %s\n", padded(r.name), r.cost.requests, r.cost.tokens/1000, r.cost.seconds, shortened(r.outcome()))
	}
	share, judged := score(rows)
	fmt.Fprintf(&table, "\nScore: %.1f of 100, with %s, version %s. %d cases, %d of them not judged", 100*share, e.Model, e.Version, len(rows), len(rows)-judged)
	if left := len(e.missing(all)); left > 0 {
		fmt.Fprintf(&table, ", %d still to run", left)
	}
	fmt.Fprintf(&table, "\nSum: %s\n", e.cost())
	_, err := io.WriteString(out, table.String())
	return err
}

func padded(name string) string {
	return name + strings.Repeat(" ", max(0, nameWidth-utf8.RuneCountInString(name)))
}

func shortened(text string) string {
	if letters := []rune(strings.ReplaceAll(text, "\n", " ")); len(letters) > lineWidth {
		return string(letters[:lineWidth]) + "…"
	}
	return text
}

// compare prints what is better and worse than in an earlier exam. It only counts the cases that both have judged.
func (e *Exam) compare(out io.Writer, before *Exam, file string) error {
	var now, then []row
	var text strings.Builder
	earlier := before.rows()
	fmt.Fprintf(&text, "\nCompared with %s (%s, version %s):\n", file, before.Model, before.Version)
	for _, r := range e.rows() {
		at := slices.IndexFunc(earlier, func(o row) bool { return o.name == r.name })
		if at < 0 || r.judged == 0 || earlier[at].judged == 0 {
			continue
		}
		o := earlier[at]
		now, then = append(now, r), append(then, o)
		switch {
		case r.share() > o.share():
			fmt.Fprintf(&text, "  better  %s %s\n", padded(r.name), shortened("before: "+o.outcome()))
		case r.share() < o.share():
			fmt.Fprintf(&text, "  worse   %s %s\n", padded(r.name), shortened("now: "+r.outcome()))
		}
	}
	was, _ := score(then)
	is, both := score(now)
	fmt.Fprintf(&text, "Score of the %d cases that both have: %.1f, and before %.1f\n", both, 100*is, 100*was)
	each := func(rows []row) string {
		var sum cost
		runs := 0
		for _, r := range rows {
			sum, runs = sum.plus(r.cost), runs+r.runs
		}
		n := float64(max(1, runs))
		return fmt.Sprintf("%.1f requests, %.0f thousand tokens and %.1f seconds", float64(sum.requests)/n, float64(sum.tokens)/n/1000, sum.seconds/n)
	}
	fmt.Fprintf(&text, "Each case needed %s, and before %s\n", each(now), each(then))
	_, err := io.WriteString(out, text.String())
	return err
}
