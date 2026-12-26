package handler

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
)

const maxFeedbackRecording = 4 << 20 // bytes of a request; one minute of 16 bit sound at 16 kHz has 2.6 MB in base64

type feedbackInput struct {
	Body struct {
		Text string `json:"text" minLength:"1" maxLength:"5000" example:"The timer is too small to read from the stove"`
		Page string `json:"page,omitempty" maxLength:"100" doc:"Address of the screen where somebody typed this. Only the screens know it: leave it out in a chat" example:"#cook/12"`
	}
}

type recordingInput struct {
	Body struct {
		Audio []byte `json:"audio" doc:"WAV recording, base64 encoded"`
	}
}

type transcriptOutput struct {
	Body struct {
		Text string `json:"text"`
	}
}

func registerFeedback(api huma.API, svc *service.Feedback) {
	tags := []string{"Feedback"}

	register(api, huma.Operation{
		OperationID: "store-feedback", Method: http.MethodPost, Path: "/api/feedback", Tags: tags,
		Summary:       "Store feedback about this app itself, word for word, when somebody asks for that. It is only collected: nothing gets fixed or answered",
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *feedbackInput) (*struct{}, error) {
		return nil, svc.Store(ctx, domain.Feedback{Text: in.Body.Text, Source: domain.FeedbackApp, Page: in.Body.Page})
	})

	register(api, huma.Operation{
		OperationID: "transcribe-feedback", Method: http.MethodPost, Path: "/api/feedback/transcript", Tags: tags,
		Summary: "Write down what a recording says, without storing it", MaxBodyBytes: maxFeedbackRecording,
		Errors: []int{http.StatusServiceUnavailable},
	}, func(ctx context.Context, in *recordingInput) (*transcriptOutput, error) {
		out := &transcriptOutput{}
		var err error
		out.Body.Text, err = svc.TranscribeWAV(ctx, in.Body.Audio)
		return out, err
	})
}
