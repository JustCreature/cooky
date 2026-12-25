package service

import (
	"context"
	"time"
)

// detachedLimit ends work that nobody is waiting for any more. Two models may each watch a video for three minutes.
const detachedLimit = 7 * time.Minute

// detach returns a context for work that must finish although the caller has disconnected.
// It still ends when the server stops, so that the database can close, and after detachedLimit.
func detach(ctx context.Context, stopping <-chan struct{}) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), detachedLimit)
	go func() {
		select {
		case <-stopping:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}
