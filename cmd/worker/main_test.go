package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"url_shorter/internal/service"

	"github.com/stretchr/testify/require"
)

// fakeService counts runs. Any other service call panics.
type fakeService struct {
	service.LinkService
	runs atomic.Int32
	err  error
}

func (s *fakeService) ExpireActiveLinks(context.Context) error {
	s.runs.Add(1)
	return s.err
}

func TestRunWorker(t *testing.T) {
	tests := []struct {
		name     string
		duration time.Duration
		interval time.Duration // expected time between runs
		err      error
	}{
		{"uses the configured interval", time.Minute, time.Minute, nil},
		{"zero uses the default", 0, defaultIntervalDuration, nil},
		{"negative uses the default", -time.Minute, defaultIntervalDuration, nil},
		{"keeps running after an error", time.Minute, time.Minute, errors.New("boom")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { // uses a fake clock
				ctx, cancel := context.WithCancel(t.Context())
				serv := &fakeService{err: tt.err}
				done := make(chan struct{})
				go func() {
					defer close(done)
					runWorker(ctx, tt.duration, serv)
				}()

				time.Sleep(tt.interval - time.Nanosecond)
				synctest.Wait()
				require.EqualValues(t, 0, serv.runs.Load(), "must wait one interval before the first run")

				time.Sleep(2*tt.interval + time.Nanosecond)
				synctest.Wait()
				require.EqualValues(t, 3, serv.runs.Load())

				cancel()
				synctest.Wait()
				select {
				case <-done:
				default:
					// A leaked worker would keep the fake clock running forever.
					panic("worker did not stop when the context was canceled")
				}
				require.EqualValues(t, 3, serv.runs.Load())
			})
		})
	}
}
