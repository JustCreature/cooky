package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/service"
)

type timersOutput struct {
	Body struct {
		Timers []domain.KitchenTimer `json:"timers" nullable:"false"`
		Now    time.Time             `json:"now" doc:"Time of the server, because the clock of a screen can be wrong"`
	}
}

type startTimerInput struct {
	Body struct {
		Name    string `json:"name,omitempty" maxLength:"24" doc:"Short, such as Eggs"`
		Seconds int    `json:"seconds,omitempty" minimum:"1" maximum:"86400" doc:"How long a countdown runs. Without it, the timer is a stopwatch"`
		Waits   bool   `json:"waits,omitempty" doc:"Only prepare the countdown. It starts when somebody says so"`
		Warn    int    `json:"warn_seconds,omitempty" minimum:"0" maximum:"86400" doc:"Tell the household when this much is left, and again when it is over. Of a stopwatch: when it has counted this much"`
	}
}

type changeTimerInput struct {
	ID   int64 `path:"id"`
	Body domain.TimerChange
}

type kitchenTimerOutput struct {
	Body domain.KitchenTimer
}

func registerTimers(api huma.API, svc *service.Timers) {
	tags := []string{"Timers"}

	register(api, huma.Operation{
		OperationID: "list-timers", Method: http.MethodGet, Path: "/api/timers", Tags: tags,
		Summary: "Countdowns and stopwatches that do not belong to the recipe on the stove",
	}, func(ctx context.Context, _ *struct{}) (*timersOutput, error) {
		out := &timersOutput{}
		var err error
		out.Body.Timers, out.Body.Now, err = svc.List(ctx)
		return out, err
	})

	register(api, huma.Operation{
		OperationID: "start-timer", Method: http.MethodPost, Path: "/api/timers", Tags: tags,
		Summary: "Start or prepare a countdown, also as a reminder in some minutes, or start a stopwatch that counts up until somebody stops it", DefaultStatus: http.StatusCreated,
		Errors: []int{http.StatusConflict},
	}, func(ctx context.Context, in *startTimerInput) (*kitchenTimerOutput, error) {
		timer, err := svc.Start(ctx, in.Body.Name, time.Duration(in.Body.Seconds)*time.Second, in.Body.Waits, in.Body.Warn)
		return &kitchenTimerOutput{Body: timer}, err
	})

	register(api, huma.Operation{
		OperationID: "change-timer", Method: http.MethodPatch, Path: "/api/timers/{id}", Tags: tags,
		Summary: "Pause or start a timer, rename it, extend a countdown, or tell the household when some of its time is left or has passed", Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *changeTimerInput) (*kitchenTimerOutput, error) {
		timer, err := svc.Change(ctx, in.ID, in.Body)
		return &kitchenTimerOutput{Body: timer}, err
	})

	register(api, huma.Operation{
		OperationID: "remove-timer", Method: http.MethodDelete, Path: "/api/timers/{id}", Tags: tags,
		Summary: "Remove a timer: somebody has noticed that it is over, or cancels it", Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *idInput) (*struct{}, error) {
		return nil, svc.Remove(ctx, in.ID)
	})
}
