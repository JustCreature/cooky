package service

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestDetach(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stopping := make(chan struct{})
		caller, disconnect := context.WithCancel(t.Context())
		work, cancel := detach(caller, stopping)
		defer cancel()

		disconnect()
		time.Sleep(detachedLimit - time.Second)
		if work.Err() != nil {
			t.Errorf("work ended with the caller: %v", work.Err())
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if work.Err() != context.DeadlineExceeded {
			t.Errorf("after the limit: %v, want a timeout", work.Err())
		}

		work, cancel = detach(caller, stopping)
		defer cancel()
		close(stopping)
		synctest.Wait()
		if work.Err() != context.Canceled {
			t.Errorf("after the server stopped: %v, want canceled", work.Err())
		}
	})
}
