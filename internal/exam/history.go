package exam

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
)

// The history has one line for each complete exam, and is part of the repo. So everybody sees whether the assistant is getting better, and since
// when. The answers themselves are in the folder of the results, which stays on the computer.
const historyHead = `# History of the exams

` + "`make exam`" + ` adds a line for each complete exam. A score only says something next to another one of the same model: models answer
differently every time, and new cases make an exam harder. "Not passed" names the cases, and what somebody noted about the run is in the last column.

| When | Version | Model | Score | Passed | Longer talks | Requests | Not passed | Note |
|---|---|---|---|---|---|---|---|---|
`

const longer = "long:" // how the names of talks with several sentences begin

// complete says whether every case has run and was judged.
func (e *Exam) complete(all []Case) bool {
	return e.Cases == "" && len(e.missing(all)) == 0
}

// historyLine sums up an exam. Without a note, it takes the one that the line had before.
func (e *Exam) historyLine(note string) string {
	rows := e.rows()
	share, judged := score(rows)
	var whole, talks, talksPassed int
	var not []string
	for _, r := range rows {
		good := r.judged > 0 && r.passed == r.judged
		if good {
			whole++
		} else {
			not = append(not, r.name)
		}
		if strings.HasPrefix(r.name, longer) {
			talks++
			if good {
				talksPassed++
			}
		}
	}
	always := fmt.Sprintf("%d of %d", whole, judged)
	if e.Repeat > 1 { // so nobody wonders about the requests, and about a score that is higher than the share of the cases that always pass
		always += fmt.Sprintf(" in all %d runs", e.Repeat)
	}
	cells := []string{
		e.when(), e.Version, e.Model, fmt.Sprintf("%.1f", 100*share), always, fmt.Sprintf("%d of %d", talksPassed, talks),
		fmt.Sprint(e.cost().requests), strings.Join(not, "; "), note,
	}
	for i, cell := range cells {
		cells[i] = strings.NewReplacer("|", "/", "\n", " ").Replace(cell)
	}
	return "| " + strings.Join(cells, " | ") + " |"
}

// when is the minute in which the exam began, such as "2026-12-31 09:04".
func (e *Exam) when() string {
	return strings.Replace(e.Began[:min(len(e.Began), len("2006-01-02T15:04"))], "T", " ", 1)
}

// remember writes an exam into the history. One that is already there, because it went on later, gets its new result.
func (e *Exam) remember(file, note string) error {
	raw, err := os.ReadFile(file) //nolint:gosec // the person who runs the exam has chosen it
	if errors.Is(err, fs.ErrNotExist) {
		raw, err = []byte(historyHead), nil
	}
	if err != nil {
		return err
	}
	head, table, found := strings.Cut(string(raw), "|---|\n")
	if !found {
		return fmt.Errorf("%s has no table for the exams", file)
	}
	same := func(line string) bool {
		cells := strings.Split(line, " | ")
		return len(cells) > 2 && strings.TrimPrefix(cells[0], "| ") == e.when() && cells[2] == e.Model
	}
	lines := slices.DeleteFunc(strings.Split(table, "\n"), func(line string) bool { return line == "" })
	for _, line := range lines {
		if cells := strings.Split(line, " | "); same(line) {
			note = cmp.Or(note, strings.TrimSuffix(cells[len(cells)-1], " |"))
		}
	}
	lines = append(slices.DeleteFunc(lines, same), e.historyLine(note))
	slices.Sort(lines) // each one begins with the time
	text := head + "|---|\n" + strings.Join(lines, "\n") + "\n"
	return os.WriteFile(file, []byte(text), 0o644) //nolint:gosec // it is part of the public repo
}
