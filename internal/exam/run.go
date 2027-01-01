// Package exam measures how well the assistant does what people want. It runs the real app with a made-up kitchen and the real Gemini, says
// sentences like those that people say, and looks at what the app shows afterwards. The cases are in cases.go, which also says how to
// add one. This is no test: it costs requests, models answer differently every time, and the result is a score to compare with another one.
package exam

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Options say what to run.
type Options struct {
	Model   string // the only one that the app may ask. Empty for the usual one
	Key     string
	Google  string // address
	Version string // of the app
	Cases   string // part of the names. Empty for all
	Repeat  int
	Limits  Limits
	Folder  string // for the results
	Resume  string // results of a run that has stopped
	Compare string // results to compare with
	History string // the file with a line for each complete exam. Empty for none
	Note    string // for that line, such as what has changed
	Out     io.Writer
}

const (
	usualModel    = "gemini-3.5-flash-lite" // with a free key, it has the most requests a day
	usualRequests = 4                       // for a sentence
	usualTokens   = 90_000                  // for a sentence, with about 25,000 for each question to the assistant
	mostLost      = 3                       // cases in a row that nobody could judge. Then the rest has no chance, either
)

// job is a case that has to run, for the first or another time.
type job struct {
	Case
	run int
}

// Run holds an exam, and writes the results down after every case.
func Run(ctx context.Context, o Options) error {
	return run(ctx, o, cases, newGoogle(o.Google, o.Key, o.Limits))
}

func run(ctx context.Context, o Options, all []Case, g *google) error {
	exam, file, err := o.exam()
	if err != nil {
		return err
	}
	jobs := exam.missing(all)
	if len(jobs) == 0 && len(exam.Results) == 0 {
		return fmt.Errorf("no case has %q in its name", o.Cases)
	}
	var stopped error
	if len(jobs) > 0 { // otherwise only the results are wanted
		if o.Key == "" {
			return errors.New("the exam needs a key for Gemini in GEMINI_API_KEY")
		}
		g.model = exam.Model
		if stopped, err = exam.hold(ctx, g, jobs, file, o.Out); err != nil {
			return err
		}
		if stopped != nil && len(exam.Results) == 0 {
			return fmt.Errorf("the exam has stopped before the first case: %w", stopped)
		}
	}
	if err := exam.report(o.Out, all); err != nil {
		return err
	}
	if o.Compare != "" {
		before, err := load(o.Compare)
		if err != nil {
			return err
		}
		if err := exam.compare(o.Out, before, o.Compare); err != nil {
			return err
		}
	}
	_, _ = fmt.Fprintf(o.Out, "\nDetails: %s\n", file)
	if o.History != "" && exam.complete(all) && (len(jobs) > 0 || o.Note != "") { // whoever only compares changes nothing
		if err := exam.remember(o.History, o.Note); err != nil {
			return fmt.Errorf("write the history: %w", err)
		}
		_, _ = fmt.Fprintf(o.Out, "Added to %s. Commit it with the change that it is about.\n", o.History)
	}
	if stopped != nil {
		return fmt.Errorf("the exam has stopped: %w. What is missing can follow later: make exam RESUME=%s", stopped, file)
	}
	return nil
}

// exam begins a new exam or continues an old one.
func (o Options) exam() (*Exam, string, error) {
	if o.Resume != "" {
		exam, err := load(o.Resume)
		if err != nil {
			return nil, "", err
		}
		if o.Model != "" && o.Model != exam.Model {
			return nil, "", fmt.Errorf("%s is about %s, and not about %s", o.Resume, exam.Model, o.Model)
		}
		if exam.Version != o.Version {
			_, _ = fmt.Fprintf(o.Out, "Careful: this exam began with version %s of the app, and now it is %s.\n", exam.Version, o.Version)
		}
		exam.Repeat = max(exam.Repeat, o.Repeat)
		return exam, o.Resume, nil
	}
	began := time.Now()
	model := cmp.Or(o.Model, usualModel)
	exam := &Exam{Began: began.Format(time.RFC3339), Version: o.Version, Model: model, Cases: o.Cases, Repeat: max(1, o.Repeat)}
	return exam, filepath.Join(o.Folder, began.Format("2006-01-02-150405")+"-"+model+".json"), nil
}

// missing are the cases that nobody has judged yet. All of them come once before the first one comes again, so a run that stops has a bit of everything.
func (e *Exam) missing(all []Case) []job {
	var jobs []job
	for run := 1; run <= e.Repeat; run++ {
		for _, c := range all {
			done := slices.ContainsFunc(e.Results, func(r Result) bool { return r.Case == c.Name && r.Run == run && r.Outcome != notJudged })
			if !done && strings.Contains(strings.ToLower(c.Name), strings.ToLower(e.Cases)) {
				jobs = append(jobs, job{c, run})
			}
		}
	}
	return jobs
}

// hold runs cases one after another. The first error says why the exam has stopped, which leaves the results as they are. The second one is about the exam itself.
func (e *Exam) hold(ctx context.Context, g *google, jobs []job, file string, out io.Writer) (stopped, err error) {
	servers, stop := context.WithCancel(context.WithoutCancel(ctx)) // they end after the app
	defer stop()
	gemini, err := serve(servers, g)
	if err != nil {
		return nil, err
	}
	elsewhere, err := serve(servers, http.HandlerFunc(theInternet))
	if err != nil {
		return nil, err
	}
	folder, err := os.MkdirTemp("", "cooky-exam-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(folder) }()
	kitchen := filepath.Join(folder, "kitchen")
	if err := furnish(ctx, kitchen, elsewhere); err != nil {
		return nil, fmt.Errorf("furnish the kitchen: %w", err)
	}
	lost := 0
	for i, j := range jobs {
		if g.left() < usualRequests*len(j.Talk) {
			return fmt.Errorf("too few requests are left for the next case (REQUESTS=%d)", g.limits.Requests), nil
		}
		dir := filepath.Join(folder, fmt.Sprint(i))
		if err := os.Mkdir(dir, 0o700); err != nil {
			return nil, err
		}
		result, err := j.hold(ctx, g, kitchen, dir, gemini, elsewhere)
		_ = os.RemoveAll(dir)
		if ctx.Err() != nil {
			return errors.New("somebody has interrupted it"), nil
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", j.Name, err)
		}
		e.add(result)
		if err := e.save(file); err != nil {
			return nil, err
		}
		_, _ = fmt.Fprintf(out, "%3d/%d  %s\n", i+1, len(jobs), result.line())
		if err := g.ended(); err != nil {
			return err, nil
		}
		if lost++; result.Outcome != notJudged {
			lost = 0
		}
		if lost == mostLost {
			return fmt.Errorf("nobody could judge the last %d cases: %s", lost, result.line()), nil
		}
	}
	return nil, nil
}

// hold runs one case in its own kitchen. An error means that the case itself is wrong.
func (j job) hold(ctx context.Context, g *google, kitchen, dir, gemini, elsewhere string) (Result, error) {
	result := Result{Case: j.Name, Run: j.run, Outcome: passed}
	k, err := copyOf(ctx, kitchen, dir, gemini, elsewhere, g.model)
	if err != nil {
		return result, err
	}
	defer k.close()
	if j.Before != nil {
		j.Before(k)
	}
	before, err := k.look()
	if err != nil {
		return result, err
	}
	reply, now := "", before
	for _, turn := range j.Talk {
		if turn.IfAsked && !strings.Contains(reply, "?") {
			continue
		}
		if err := g.room(ctx, usualRequests, usualTokens); err != nil {
			return result, err
		}
		var refused error
		if turn.Write {
			reply, refused = k.write(turn.Say, turn.Photos)
		} else {
			reply, refused = k.say(turn.Say)
		}
		questions, failed := g.take()
		if now, err = k.look(); err != nil {
			return result, err
		}
		if refused != nil {
			reply = refused.Error()
		}
		result.Talk = append(result.Talk, Said{turn.text(), reply, before.allChanges(now), questions})
		switch {
		case failed != nil:
			result.Outcome, result.Wrong = notJudged, []string{failed.Error()}
			return result, nil
		case refused != nil:
			result.Wrong = []string{reply}
		case turn.Asks:
			if result.Wrong = (Want{}).judge(before, now, reply); !strings.Contains(reply, "?") {
				result.Wrong = append(result.Wrong, "it did not ask")
			}
		}
		if len(result.Wrong) > 0 { // the other sentences would only cost requests
			result.Outcome = notPassed
			return result, nil
		}
	}
	if result.Wrong = j.Want.judge(before, now, reply); len(result.Wrong) > 0 {
		result.Outcome = notPassed
	}
	return result, nil
}
