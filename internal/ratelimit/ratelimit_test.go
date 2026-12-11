package ratelimit

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestTokenBucketAndPause(t *testing.T) {
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	var sleeps []time.Duration
	l := New(2, 10*time.Second)
	l.SetClock(func() time.Time { return now }, func(ctx context.Context, d time.Duration) error {
		sleeps = append(sleeps, d)
		now = now.Add(d)
		return nil
	})
	ctx := context.Background()
	if err := l.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if err := l.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sleeps) != 0 {
		t.Fatalf("burst used sleeps: %v", sleeps)
	}
	if err := l.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sleeps) != 1 || sleeps[0] != 5*time.Second {
		t.Fatalf("third request sleeps = %v, want [5s]", sleeps)
	}
	if err := l.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sleeps) != 2 || sleeps[1] != 5*time.Second {
		t.Fatalf("next refill sleeps = %v, want [5s 5s]", sleeps)
	}

	paused := New(2, 10*time.Second)
	paused.SetClock(func() time.Time { return now }, func(ctx context.Context, d time.Duration) error {
		sleeps = append(sleeps, d)
		now = now.Add(d)
		return nil
	})
	sleeps = nil
	paused.Pause(3 * time.Second)
	if err := paused.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sleeps) != 1 || sleeps[0] != 3*time.Second {
		t.Fatalf("pause sleep = %v, want [3s]", sleeps)
	}
	if !paused.PausedUntil().Equal(now) {
		t.Fatalf("paused until %v, want %v", paused.PausedUntil(), now)
	}
}

func TestPauseDoesNotShorten(t *testing.T) {
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	l := New(1, time.Minute)
	l.SetClock(func() time.Time { return now }, nil)
	l.Pause(10 * time.Second)
	until := l.PausedUntil()
	l.Pause(time.Second)
	if !l.PausedUntil().Equal(until) {
		t.Fatalf("short pause shortened %v to %v", until, l.PausedUntil())
	}
}

func TestWaitCanceled(t *testing.T) {
	l := New(1, time.Hour)
	l.Pause(time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := l.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait = %v, want context.Canceled", err)
	}
}

func TestUnlimitedStillPauses(t *testing.T) {
	l := New(0, time.Minute)
	if err := l.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	l.Pause(time.Nanosecond)
	if l.PausedUntil().IsZero() {
		t.Fatal("pause did not register")
	}
}
