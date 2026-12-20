package retention

import (
	"context"
	"errors"
	"testing"
	"time"
)

// notify records a call on ch without ever blocking the job under test.
func notify(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func TestRunPurgesAtStartThenOnEveryTick(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := make(chan struct{}, 10)
	done := make(chan struct{})
	go func() {
		Run(ctx, time.Millisecond, func(context.Context) (int64, error) {
			notify(calls)
			return 1, nil
		})
		close(done)
	}()
	for range 3 {
		select {
		case <-calls:
		case <-time.After(5 * time.Second):
			t.Fatal("purge was not called")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}

func TestRunStartsWithAPurge(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	called := make(chan struct{}, 1)
	go Run(ctx, time.Hour, func(context.Context) (int64, error) {
		notify(called)
		return 0, nil
	})
	select {
	case <-called:
	case <-time.After(5 * time.Second):
		t.Fatal("no purge at start: the first one waited for a tick")
	}
}

func TestRunKeepsGoingAfterAFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := make(chan struct{}, 10)
	go Run(ctx, time.Millisecond, func(context.Context) (int64, error) {
		notify(calls)
		return 0, errors.New("database down")
	})
	for range 2 {
		select {
		case <-calls:
		case <-time.After(5 * time.Second):
			t.Fatal("a failed purge stopped the job")
		}
	}
}
