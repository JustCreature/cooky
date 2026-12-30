package gemini

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"google.golang.org/genai"
	"google.golang.org/genai/interactions/models/apierrors"
	"google.golang.org/genai/interactions/models/decisions"
	"google.golang.org/genai/interactions/models/operations"
	"google.golang.org/genai/interactions/retry"
)

// Judge answers questions that have a fixed set of answers. Decision models do that faster and better than the others, and measure
// how sure they are. When they do not answer, the small models get the same questions and say in words how sure they are.
type Judge struct{ decide, write *Client }

// NewJudge returns a Judge. The models of the first client must be decision models.
func NewJudge(decide, write *Client) *Judge { return &Judge{decide, write} }

// Choice is a question together with its possible answers.
type Choice struct {
	Question string
	Options  map[string]string // from the ID of an answer, in ASCII letters and digits, to its meaning
}

// Pick is the answer to a Choice.
type Pick struct {
	Option     string
	Confidence float64 // from 0 to 1
}

// Choose answers all questions, which have IDs like the options. The situation is what all of them are about. Every pick is one
// of the options, and a question can stay without one.
func (j *Judge) Choose(ctx context.Context, situation string, questions map[string]Choice) (map[string]Pick, error) {
	picks, err := first(ctx, j.decide, "Choose "+strings.Join(slices.Sorted(maps.Keys(questions)), ", "), func(ctx context.Context, model string, _ *tokens) (map[string]Pick, error) {
		return j.decide.decide(ctx, model, situation, questions)
	})
	if err != nil && !hopeless(err) && ctx.Err() == nil {
		picks, err = j.ask(ctx, situation, questions)
	}
	return picks, err
}

func (c *Client) decide(ctx context.Context, model, situation string, questions map[string]Choice) (map[string]Pick, error) {
	body := decisions.CreateDecisionRequest{
		Model: model, Input: decisions.NewInput(situation), Questions: map[string]decisions.Question{},
	}
	for id, q := range questions {
		body.Questions[id] = decisions.NewQuestion(decisions.ChoiceQuestion{
			Instructions: decisions.NewChoiceQuestionInstructions(q.Question), Criteria: q.Options,
		})
	}
	// The next model is a better second try than the same one.
	res, err := c.shared.api.Decisions.Create(ctx, operations.CreateDecisionRequest{Body: body}, operations.WithRetries(retry.Config{Strategy: "none"}))
	if err != nil {
		return nil, likeOthers(err)
	}
	picks := map[string]Pick{}
	for id, a := range res.CreateDecisionResponse.GetAnswers() {
		if _, known := questions[id].Options[a.ChoiceAnswer.GetChoice()]; known {
			picks[id] = Pick{a.ChoiceAnswer.GetChoice(), a.ChoiceAnswer.GetConfidence()}
		}
	}
	if len(picks) < len(questions) { // another model can do better
		return nil, errEmpty
	}
	slog.InfoContext(ctx, "gemini decided", "model", model, "questions", len(questions))
	return picks, nil
}

// likeOthers turns an error of the Decisions API into the one that all other endpoints have.
func likeOthers(err error) error {
	var api *apierrors.APIError
	if !errors.As(err, &api) {
		return err
	}
	var body struct {
		Error genai.APIError `json:"error"`
	}
	_ = json.Unmarshal([]byte(api.Body), &body) // the status is enough
	body.Error.Code = cmp.Or(body.Error.Code, api.StatusCode)
	return body.Error
}

const askRules = `Answer every question with the ID of the option that fits best, and say how sure you are:
- "certain": nothing speaks for another option.
- "likely": this one fits best, but another one is possible.
- "guess": you cannot tell.`

// sureness is what the words of a model that writes text are worth. Only "certain" is enough to ignore what somebody has said, or to take two
// products for the same one.
var sureness = map[string]float64{"certain": 0.9, "likely": 0.5, "guess": 0.2}

// ask lets models that write text choose the answers.
func (j *Judge) ask(ctx context.Context, situation string, questions map[string]Choice) (map[string]Pick, error) {
	var text strings.Builder
	text.WriteString(situation + "\n")
	ids, properties := slices.Sorted(maps.Keys(questions)), map[string]any{}
	for _, id := range ids {
		q := questions[id]
		options := slices.Sorted(maps.Keys(q.Options))
		fmt.Fprintf(&text, "\n%s: %s\n", id, q.Question)
		for _, option := range options {
			fmt.Fprintf(&text, "- %s: %s\n", option, q.Options[option])
		}
		properties[id] = map[string]any{"type": "object", "required": []string{"option", "sure"}, "properties": map[string]any{
			"option": map[string]any{"type": "string", "enum": options},
			"sure":   map[string]any{"type": "string", "enum": slices.Sorted(maps.Keys(sureness))},
		}}
	}
	var chosen map[string]struct{ Option, Sure string }
	schema := map[string]any{"type": "object", "properties": properties, "required": ids}
	if err := j.write.JSON(ctx, askRules, text.String(), schema, &chosen); err != nil {
		return nil, err
	}
	picks := map[string]Pick{}
	for id, c := range chosen {
		if _, known := questions[id].Options[c.Option]; known {
			picks[id] = Pick{c.Option, sureness[c.Sure]}
		}
	}
	return picks, nil
}
