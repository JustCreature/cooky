package gemini

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"google.golang.org/genai"

	"github.com/JustCreature/cooky/internal/domain"
)

// Sound is 16 bit, mono, and little-endian in both directions.
const (
	heardRate = "audio/pcm;rate=16000"
	// SpokenBytes is the size of one second of what the model says.
	SpokenBytes = 2 * 24_000
)

const (
	connectTime = 5 * time.Second
	vocabulary  = "vocabulary" // what a model can refuse, like a level of thinking
)

// Tool is something that the model can do while it talks.
type Tool struct {
	Name, Description string
	Input             map[string]any // JSON schema
}

// Call is what the model wants a tool to do.
type Call struct {
	ID, Name string
	Input    map[string]any
}

// Moment is something that happens in a conversation. Several things can happen at once.
type Moment struct {
	Sound       []byte
	Heard, Said string // the next words of the person and of the model
	Interrupted bool   // the person talks: what the model has said, but nobody has heard yet, is void
	Finished    bool   // the model has said everything for now
	Calls       []Call
}

// Talk is an open conversation by voice.
type Talk struct {
	Model   string
	session *genai.Session
	writing sync.Mutex // the connection allows only one writer
	speaks  bool       // the model has begun to say something
	silent  bool       // what it says is only a note that it does not want to say anything
}

// Talk starts a conversation with the first model that has time. It needs models of the Live API. The names are words that people here say and
// that a model does not expect: without them, it writes "citronella incense" for the "Zitronenkuchen" of somebody with an accent.
func (c *Client) Talk(ctx context.Context, instructions string, tools []Tool, names []string) (*Talk, error) {
	if c.shared.live == nil {
		return nil, fmt.Errorf("%w: GEMINI_API_KEY is not set", domain.ErrUnavailable)
	}
	functions := make([]*genai.FunctionDeclaration, len(tools))
	for i, t := range tools {
		functions[i] = &genai.FunctionDeclaration{Name: t.Name, Description: t.Description, ParametersJsonSchema: t.Input}
	}
	cfg := &genai.LiveConnectConfig{
		ResponseModalities:       []genai.Modality{genai.ModalityAudio},
		SystemInstruction:        genai.NewContentFromText(instructions, genai.RoleUser),
		Tools:                    []*genai.Tool{{FunctionDeclarations: functions}},
		InputAudioTranscription:  &genai.AudioTranscriptionConfig{CustomVocabulary: names},
		OutputAudioTranscription: &genai.AudioTranscriptionConfig{},
	}
	plain := *cfg
	plain.InputAudioTranscription = &genai.AudioTranscriptionConfig{}
	for _, t := range c.turns() {
		setup := cfg
		if c.shared.refuses(t.model, vocabulary) {
			setup = &plain
		}
		session, err := c.connect(ctx, t.model, setup)
		if invalid(err) && setup == cfg { // some models do not take names, or not so many
			slog.WarnContext(ctx, "gemini model is asked again without the names", "model", t.model, "names", len(names), "err", err)
			if session, err = c.connect(ctx, t.model, &plain); err == nil {
				c.shared.refuse(t.model, vocabulary)
			}
		}
		if err == nil {
			c.shared.answered(t.model, 0, c.task.Patience) // connecting shows that it works again
			slog.InfoContext(ctx, "gemini talks", "model", t.model)
			return &Talk{Model: t.model, session: session}, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		slog.WarnContext(ctx, "gemini model does not talk", "model", t.model, "err", err)
		c.shared.tooSlow(t.model, forever) // it does not say when it has quota again
	}
	return nil, fmt.Errorf("%w: Gemini cannot talk right now", domain.ErrUnavailable)
}

// invalid reports whether a model has understood the beginning of a conversation and does not support something in it.
func invalid(err error) bool {
	var closed *websocket.CloseError
	return errors.As(err, &closed) && closed.Code == websocket.CloseInvalidFramePayloadData
}

func (c *Client) connect(ctx context.Context, model string, cfg *genai.LiveConnectConfig) (session *genai.Session, err error) {
	question{task: c.task.Name, purpose: "Start to talk", model: model}.note(ctx, func(*tokens) (any, error) {
		session, err = c.dial(ctx, model, cfg)
		return nil, err
	})
	return session, err
}

// dial gives up after a while, which the SDK does not.
func (c *Client) dial(ctx context.Context, model string, cfg *genai.LiveConnectConfig) (*genai.Session, error) {
	ctx, cancel := context.WithTimeout(ctx, connectTime)
	defer cancel()
	type result struct {
		session *genai.Session
		err     error
	}
	done := make(chan result, 1)
	go func() {
		session, err := c.shared.live.Live.Connect(ctx, model, cfg)
		done <- result{session, err}
	}()
	select {
	case r := <-done:
		return r.session, r.err
	case <-ctx.Done():
		go func() {
			if late := <-done; late.err == nil {
				_ = late.session.Close()
			}
		}()
		return nil, ctx.Err()
	}
}

// Hear passes on what the microphone hears, with 16,000 samples per second. The model notices itself when somebody starts and stops
// talking, so silence belongs to it.
func (t *Talk) Hear(sound []byte) error {
	t.writing.Lock()
	defer t.writing.Unlock()
	return t.session.SendRealtimeInput(genai.LiveRealtimeInput{Audio: &genai.Blob{MIMEType: heardRate, Data: sound}})
}

// Answer returns the result of a call. The model says it as soon as nobody is talking, or keeps it to itself.
func (t *Talk) Answer(call Call, result string, aloud bool) error {
	when := genai.FunctionResponseSchedulingWhenIdle
	if !aloud {
		when = genai.FunctionResponseSchedulingSilent
	}
	t.writing.Lock()
	defer t.writing.Unlock()
	return t.session.SendToolResponse(genai.LiveToolResponseInput{FunctionResponses: []*genai.FunctionResponse{
		{ID: call.ID, Name: call.Name, Response: map[string]any{"result": result}, Scheduling: when},
	}})
}

// Remind gives the model a result that it has not said anything about, because somebody was talking when it came.
func (t *Talk) Remind(result string) error {
	t.writing.Lock()
	defer t.writing.Unlock()
	return t.session.SendRealtimeInput(genai.LiveRealtimeInput{Text: "(From the app, not from a person:) They have not heard this result yet, so say it now, in their language: " + result})
}

// Urge asks the model for a call that it has promised and then forgotten.
func (t *Talk) Urge(words string) error {
	t.writing.Lock()
	defer t.writing.Unlock()
	return t.session.SendRealtimeInput(genai.LiveRealtimeInput{Text: "(From the app, not from a person:) You have said that you do something, or that it is not possible, but you have not called kitchen, so nothing has happened. Call it now for what they have said, also a moment before. When there is nothing to do, tell them that it is not done: " + words})
}

// Next waits for the next moment.
func (t *Talk) Next() (Moment, error) {
	message, err := t.session.Receive()
	if err != nil {
		return Moment{}, err
	}
	var m Moment
	if message.ToolCall != nil {
		for _, f := range message.ToolCall.FunctionCalls {
			m.Calls = append(m.Calls, Call{f.ID, f.Name, f.Args})
		}
	}
	content := message.ServerContent
	if content == nil {
		return m, nil
	}
	m.Interrupted, m.Finished = content.Interrupted, content.TurnComplete
	if content.InputTranscription != nil {
		m.Heard = content.InputTranscription.Text
	}
	if content.OutputTranscription != nil {
		m.Said = content.OutputTranscription.Text
	}
	if content.ModelTurn != nil {
		for _, part := range content.ModelTurn.Parts {
			if part.InlineData != nil {
				m.Sound = append(m.Sound, part.InlineData.Data...)
			}
		}
	}
	t.hush(&m)
	return m, nil
}

// hush makes silence out of a note like "<no speech>", which some models say with a short noise when they are not meant.
func (t *Talk) hush(m *Moment) {
	if m.Said != "" && !t.speaks {
		words := strings.Trim(m.Said, " \n\u200b")
		t.speaks, t.silent = words != "", strings.HasPrefix(words, "<")
	}
	if t.silent {
		m.Said, m.Sound = "", nil
	}
	if m.Finished || m.Interrupted {
		t.speaks, t.silent = false, false
	}
}

// Close ends the conversation.
func (t *Talk) Close() { _ = t.session.Close() }
