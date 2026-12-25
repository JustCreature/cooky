package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/JustCreature/cooky/internal/events"
)

const heartbeat = 20 * time.Second

func registerStream(api huma.API, hub *events.Hub) {
	register(api, huma.Operation{
		OperationID: "stream-events", Method: http.MethodGet, Path: "/api/events", Tags: []string{"System"},
		Summary: "Live updates (Server-Sent Events)",
		Description: "Each message is JSON like {\"type\":\"tasks\"} and means: refetch that data. " +
			"The first message is always \"connected\".",
		Responses: map[string]*huma.Response{"200": {
			Description: "An endless event stream",
			Content:     map[string]*huma.MediaType{"text/event-stream": {Schema: &huma.Schema{Type: huma.TypeString}}},
		}},
	}, func(context.Context, *struct{}) (*huma.StreamResponse, error) {
		return &huma.StreamResponse{Body: func(ctx huma.Context) {
			r, w := humago.Unwrap(ctx)
			stream(w, r, hub)
		}}, nil
	})
}

// stream says "connected" first, so a client that reconnects knows it has to refetch.
func stream(w http.ResponseWriter, r *http.Request, hub *events.Hub) {
	feed, unsubscribe := hub.Subscribe()
	defer unsubscribe()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	rc := http.NewResponseController(w)
	send := func(line string) bool {
		if _, err := fmt.Fprint(w, line+"\n\n"); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !send(`data: {"type":"connected"}`) {
		return
	}

	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if !send(": ping") {
				return
			}
		case event, open := <-feed:
			if !open {
				return
			}
			body, err := json.Marshal(event)
			if err != nil || !send("data: "+string(body)) {
				return
			}
		}
	}
}
