package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCronPanicResetsRunning(t *testing.T) {
	scheduler, err := createCronTaskScheduler("UTC")
	if err != nil {
		t.Fatal(err)
	}
	defer scheduler.Close()
	var now atomic.Int64
	now.Store(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixNano())
	if err = scheduler.UseClock(func() time.Time { return time.Unix(0, now.Load()) }); err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("cron panic")
	if err = scheduler.Cron("panic", "* * * * *", func(context.Context) error { panic(sentinel) }); err != nil {
		t.Fatal(err)
	}
	now.Add(int64(time.Minute))
	func() {
		defer func() {
			if recover() != sentinel {
				t.Fatal("panic did not propagate")
			}
		}()
		_ = scheduler.Run(context.Background())
		t.Fatal("panic missing")
	}()
	if scheduler.Snapshot()[0].Running {
		t.Fatal("panic retained running state")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := scheduler.Run(ctx); err != context.DeadlineExceeded {
		t.Fatal("panic retained active loop state", err)
	}
}
func TestCronClosePreservesIndependentFailure(t *testing.T) {
	for _, fails := range []bool{false, true} {
		t.Run(map[bool]string{false: "normal", true: "error"}[fails], func(t *testing.T) {
			scheduler, err := createCronTaskScheduler("UTC")
			if err != nil {
				t.Fatal(err)
			}
			defer scheduler.Close()
			var now atomic.Int64
			now.Store(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixNano())
			if err = scheduler.UseClock(func() time.Time { return time.Unix(0, now.Load()) }); err != nil {
				t.Fatal(err)
			}
			boom := errors.New("independent failure")
			if err = scheduler.Cron("close", "* * * * *", func(context.Context) error {
				scheduler.Close()
				if fails {
					return boom
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			now.Add(int64(time.Minute))
			err = scheduler.Run(context.Background())
			if fails && !errors.Is(err, boom) || !fails && err != nil {
				t.Fatal("close changed callback error", err)
			}
			if scheduler.Snapshot()[0].Running {
				t.Fatal("close retained running state")
			}
		})
	}
}
func TestCronConcurrentSweepsDoNotOverlap(t *testing.T) {
	scheduler, err := createCronTaskScheduler("UTC")
	if err != nil {
		t.Fatal(err)
	}
	defer scheduler.Close()
	var now atomic.Int64
	now.Store(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixNano())
	if err = scheduler.UseClock(func() time.Time { return time.Unix(0, now.Load()) }); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int64
	if err = scheduler.Cron("single", "* * * * *", func(context.Context) error { calls.Add(1); close(entered); <-release; return nil }); err != nil {
		t.Fatal(err)
	}
	now.Add(int64(time.Minute))
	done := make(chan error, 1)
	go func() {
		count, err := scheduler.RunDue(context.Background())
		if err == nil && count != 1 {
			err = errors.New("wrong completed count")
		}
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("callback not entered")
	}
	if !scheduler.Snapshot()[0].Running {
		t.Fatal("active state not visible")
	}
	var wait sync.WaitGroup
	for i := 0; i < 16; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			count, err := scheduler.RunDue(context.Background())
			if err != nil || count != 0 {
				t.Errorf("overlapping sweep: %d %v", count, err)
			}
		}()
	}
	wait.Wait()
	close(release)
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || scheduler.Snapshot()[0].Running {
		t.Fatal("overlap or stale active state", calls.Load())
	}
}
func TestCronRunCancellationAndSingleLoop(t *testing.T) {
	scheduler, err := createCronTaskScheduler("UTC")
	if err != nil {
		t.Fatal(err)
	}
	defer scheduler.Close()
	entered := make(chan struct{})
	var clockCalls atomic.Int64
	if err = scheduler.UseClock(func() time.Time {
		if clockCalls.Add(1) == 2 {
			close(entered)
		}
		return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	}); err != nil {
		t.Fatal(err)
	}
	if err = scheduler.Cron("future", "* * * * *", func(context.Context) error { t.Error("future callback executed"); return nil }); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- scheduler.Run(ctx) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("run not started")
	}
	if err = scheduler.Run(context.Background()); err == nil {
		t.Fatal("second loop accepted")
	}
	cancel()
	select {
	case err = <-done:
		if err != context.Canceled {
			t.Fatal("caller cancellation changed", err)
		}
	case <-time.After(time.Second):
		t.Fatal("idle loop did not stop")
	}
}

func TestCronRegistryBoundAndClockYears(t *testing.T) {
	for _, year := range []int{1969, 9995} {
		scheduler, err := createCronTaskScheduler("UTC")
		if err != nil {
			t.Fatal(err)
		}
		if err = scheduler.UseClock(func() time.Time { return time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC) }); err != nil {
			t.Fatal(err)
		}
		if err = scheduler.Cron("year", "* * * * *", func(context.Context) error { return nil }); err == nil {
			t.Fatal("unsupported clock year accepted", year)
		}
		if len(scheduler.Snapshot()) != 0 {
			t.Fatal("invalid clock consumed a registration")
		}
		scheduler.Close()
	}
	scheduler, err := createCronTaskScheduler("UTC")
	if err != nil {
		t.Fatal(err)
	}
	defer scheduler.Close()
	if err = scheduler.UseClock(func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10000; i++ {
		if err = scheduler.Cron(fmt.Sprintf("task%d", i), "* * * * *", func(context.Context) error { return nil }); err != nil {
			t.Fatal("early registry limit", i, err)
		}
	}
	if err = scheduler.Cron("overflow", "* * * * *", func(context.Context) error { return nil }); err == nil {
		t.Fatal("registry limit not enforced")
	}
	if len(scheduler.Snapshot()) != 10000 {
		t.Fatal("registry limit changed registrations")
	}
}

func TestCronRealTimerReachesCalendarOccurrence(t *testing.T) {
	scheduler, err := createCronTaskScheduler("UTC")
	if err != nil {
		t.Fatal(err)
	}
	defer scheduler.Close()
	logical := time.Date(2026, 1, 1, 0, 0, 59, 950000000, time.UTC)
	var started atomic.Pointer[time.Time]
	if err = scheduler.UseClock(func() time.Time {
		if start := started.Load(); start != nil {
			return logical.Add(time.Since(*start))
		}
		return logical
	}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int64
	if err = scheduler.Cron("timer", "* * * * *", func(context.Context) error { calls.Add(1); scheduler.Close(); return nil }); err != nil {
		t.Fatal(err)
	}
	// Freeze calendar time during registration, then drive it with a real timer.
	start := time.Now()
	started.Store(&start)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err = scheduler.Run(ctx); err != nil {
		t.Fatal("calendar timer did not wake", err)
	}
	if calls.Load() != 1 || scheduler.Snapshot()[0].Running {
		t.Fatal("timer duplicated delivery or retained state", calls.Load())
	}
}

func TestCronCloseCancelsAnActiveCallback(t *testing.T) {
	scheduler, err := createCronTaskScheduler("UTC")
	if err != nil {
		t.Fatal(err)
	}
	defer scheduler.Close()
	var now atomic.Int64
	now.Store(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixNano())
	if err = scheduler.UseClock(func() time.Time { return time.Unix(0, now.Load()) }); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	if err = scheduler.Cron("active", "* * * * *", func(ctx context.Context) error { close(entered); <-ctx.Done(); return ctx.Err() }); err != nil {
		t.Fatal(err)
	}
	now.Add(int64(time.Minute))
	done := make(chan error, 1)
	go func() { done <- scheduler.Run(context.Background()) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("callback not entered")
	}
	scheduler.Close()
	select {
	case err = <-done:
		if err != nil {
			t.Fatal("close failed to cancel active callback", err)
		}
	case <-time.After(time.Second):
		t.Fatal("active callback did not stop")
	}
	if scheduler.Snapshot()[0].Running {
		t.Fatal("active close retained running state")
	}
}
