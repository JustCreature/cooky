package handler

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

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
}
