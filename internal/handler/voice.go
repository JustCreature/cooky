package handler

import (
	"context"
	"log/slog"
	"net/http"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/gorilla/websocket"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
)

const maxRecording = 1 << 20 // bytes of a request; 15 seconds of 16 bit sound at 16 kHz are 640 kB in base64

type voiceInput struct {
	Body struct {
		Text  string `json:"text,omitempty" maxLength:"1000" example:"stop the timer"`
		Audio []byte `json:"audio,omitempty" doc:"WAV recording, base64 encoded; used when there is no text"`
	}
}

type voiceOutput struct {
	Body domain.VoiceReply
}

func registerVoice(api huma.API, svc *service.Voice) {
	register(api, huma.Operation{
		OperationID: "say", Method: http.MethodPost, Path: "/api/voice", Tags: []string{"Voice"},
		Summary:     "Do what someone said, and answer",
		Description: "Controls timers and steps, updates the shopping list and tasks, and answers questions. Simple timer commands work without Gemini.",
		Errors:      []int{http.StatusServiceUnavailable}, MaxBodyBytes: maxRecording,
	}, func(ctx context.Context, in *voiceInput) (*voiceOutput, error) {
		reply, err := svc.Say(ctx, in.Body.Text, in.Body.Audio)
		return &voiceOutput{Body: reply}, err
	})

	register(api, huma.Operation{
		OperationID: "converse", Method: http.MethodGet, Path: "/api/voice/live", Tags: []string{"Voice"},
		Summary: "Talk with the kitchen (WebSocket)",
		Description: "Binary messages are sound, 16 bit mono PCM: 16 kHz from the microphone, all the time, and 24 kHz to the speaker. " +
			"Any text message to the server means that somebody is talking right now, so the conversation goes on. " +
			"Text messages from the server are JSON like {\"type\":\"said\",\"text\":\"Two minutes\"}. The types are ready, heard, said, interrupted, " +
			"finished, end, and unavailable (Gemini cannot talk, so record a sentence for POST /api/voice instead).",
		Responses: map[string]*huma.Response{"101": {
			Description: "A conversation that lasts until nobody says anything",
			Content:     map[string]*huma.MediaType{"application/json": {Schema: api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[domain.VoiceEvent](), true, "")}},
		}},
	}, func(_ context.Context, in *struct {
		Always bool   `query:"always" doc:"The microphone is always on, so Gemini only answers when it is meant"`
		Page   string `query:"page" maxLength:"100" doc:"What the screen shows, for the journal" example:"#cook/12"`
	},
	) (*huma.StreamResponse, error) {
		return &huma.StreamResponse{Body: func(ctx huma.Context) {
			r, w := humago.Unwrap(ctx)
			converse(w, r, svc, in.Always, in.Page)
		}}, nil
	})
}

// upgrader refuses other websites: they are not stopped by the protection against changes, because this is a GET request.
var upgrader = websocket.Upgrader{ReadBufferSize: 4096, WriteBufferSize: 16384}

const (
	maxSound  = 64 << 10 // bytes of a message; two seconds
	sendTime  = 10 * time.Second
	soundTime = 100 // messages from the microphone that wait for the connection to Gemini, about four seconds
)

func converse(w http.ResponseWriter, r *http.Request, svc *service.Voice, always bool, page string) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return // the client has got the error
	}
	defer func() { _ = conn.Close() }()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	microphone := make(chan []byte, soundTime)
	go func() {
		defer close(microphone)
		conn.SetReadLimit(maxSound)
		for {
			kind, sound, err := conn.ReadMessage()
			if err != nil {
				cancel()
				return
			}
			if kind != websocket.BinaryMessage {
				sound = nil // somebody is talking
			}
			select {
			case microphone <- sound:
			case <-ctx.Done():
				return
			}
		}
	}()
	if err := svc.Converse(ctx, always, page, microphone, screen{conn}); err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "conversation failed", "err", err)
	}
	_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
}

// screen sends to the browser.
type screen struct{ conn *websocket.Conn }

func (s screen) Play(sound []byte) error {
	_ = s.conn.SetWriteDeadline(time.Now().Add(sendTime))
	return s.conn.WriteMessage(websocket.BinaryMessage, sound)
}

func (s screen) Show(event domain.VoiceEvent) error {
	_ = s.conn.SetWriteDeadline(time.Now().Add(sendTime))
	return s.conn.WriteJSON(event)
}
