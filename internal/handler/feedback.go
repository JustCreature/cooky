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

type listFeedbackInput struct {
	Open bool `query:"open" doc:"Only what nobody has addressed"`
}

type feedbackOutput struct {
	Body []domain.Feedback `nullable:"false"`
}

type addressFeedbackInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Addressed   bool   `json:"addressed" doc:"false opens it again and forgets the pull request"`
		PullRequest string `json:"pr_url,omitempty" pattern:"^https://github\\.com/[A-Za-z0-9._-]+/[A-Za-z0-9._-]+/pull/[0-9]+$" maxLength:"200" example:"https://github.com/JustCreature/cooky/pull/36" doc:"What has addressed it"`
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
		OperationID: "list-feedback", Method: http.MethodGet, Path: "/api/feedback", Tags: tags,
		Summary: "What people have said about this app itself, the newest first, and what has become of it",
	}, func(ctx context.Context, in *listFeedbackInput) (*feedbackOutput, error) {
		list, err := svc.List(ctx, in.Open)
		return &feedbackOutput{Body: list}, err
	})

	register(api, huma.Operation{
		OperationID: "address-feedback", Method: http.MethodPatch, Path: "/api/feedback/{id}", Tags: tags,
		Summary:       "Mark feedback as addressed, with the pull request that did it, or as open again. Only when somebody asks for that",
		DefaultStatus: http.StatusNoContent, Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *addressFeedbackInput) (*struct{}, error) {
		return nil, svc.Address(ctx, in.ID, in.Body.Addressed, in.Body.PullRequest)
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
