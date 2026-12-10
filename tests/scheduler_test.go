package kranbelk

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestTaskSchedulerDueOrderAndMissedTicks(t *testing.T) {
	clock := createFakeClock(time.Unix(100, 0))
	scheduler := createTaskScheduler()
	defer scheduler.Close()
	if err := scheduler.UseClock(clock.Now); err != nil {
		t.Fatal(err)
	}
	var order []string
	if err := scheduler.Every("first", time.Minute, func(context.Context) error { order = append(order, "first"); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := scheduler.Every("second", 2*time.Minute, func(context.Context) error { order = append(order, "second"); return nil }); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if got, err := scheduler.RunDue(ctx); err != nil || got != 0 {
		t.Fatalf("task ran before first interval: %d, %v", got, err)
	}
	if err := clock.Advance(time.Minute); err != nil {
		t.Fatal(err)
	}
	if got, err := scheduler.RunDue(ctx); err != nil || got != 1 {
		t.Fatalf("first due count: %d, %v", got, err)
	}
	if err := clock.Advance(5 * time.Minute); err != nil {
		t.Fatal(err)
	}
	if got, err := scheduler.RunDue(ctx); err != nil || got != 2 {
		t.Fatalf("missed ticks were not coalesced: %d, %v", got, err)
	}
	if got, err := scheduler.RunDue(ctx); err != nil || got != 0 {
		t.Fatalf("same instant ran twice: %d, %v", got, err)
	}
	if !reflect.DeepEqual(order, []string{"first", "first", "second"}) {
		t.Fatalf("wrong order: %v", order)
	}
	if err := clock.Advance(-time.Nanosecond); err == nil {
		t.Fatal("negative clock advance accepted")
	}
	if !clock.Now().Equal(time.Unix(100, 0).Add(6 * time.Minute)) {
		t.Fatal("fake clock moved unexpectedly")
	}
}

func TestTaskSchedulerOverlapFailureAndCloseDuringSweep(t *testing.T) {
	clock := createFakeClock(time.Unix(0, 0))
	scheduler := createTaskScheduler()
	if err := scheduler.UseClock(clock.Now); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	calls := 0
	backend := errors.New("scheduled task failed")
	if err := scheduler.Every("slow", time.Second, func(context.Context) error {
		calls++
		if calls == 1 {
			close(entered)
			<-release
			return nil
		}
		return backend
	}); err != nil {
		t.Fatal(err)
	}
	if err := clock.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := scheduler.RunDue(context.Background()); done <- err }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("first task did not start")
	}
	if err := clock.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	if got, err := scheduler.RunDue(context.Background()); err != nil || got != 0 {
		t.Fatalf("overlapping task ran: %d, %v", got, err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, err := scheduler.RunDue(context.Background()); !errors.Is(err, backend) || got != 0 {
		t.Fatalf("callback failure not propagated: %d, %v", got, err)
	}
	if got, err := scheduler.RunDue(context.Background()); err != nil || got != 0 {
		t.Fatalf("failed task immediately retried: %d, %v", got, err)
	}
	scheduler.Close()
	if _, err := scheduler.RunDue(context.Background()); err == nil {
		t.Fatal("closed scheduler accepted runDue")
	}

	other := createTaskScheduler()
	defer other.Close()
	if err := other.UseClock(clock.Now); err != nil {
		t.Fatal(err)
	}
	if err := other.Every("close", time.Second, func(context.Context) error { other.Close(); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := other.Every("later", time.Second, func(context.Context) error { t.Fatal("task ran after close"); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := clock.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := other.RunDue(context.Background()); err == nil {
		t.Fatal("close during sweep was ignored")
	}
}

func TestTaskSchedulerRunLoopCloseCancellationAndTaskError(t *testing.T) {
	scheduler := createTaskScheduler()
	called := make(chan struct{}, 2)
	if err := scheduler.Every("tick", time.Millisecond, func(context.Context) error {
		select {
		case called <- struct{}{}:
		default:
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- scheduler.Run(context.Background()) }()
	select {
	case <-called:
	case <-time.After(time.Second):
		t.Fatal("scheduler run loop did not tick")
	}
	if err := scheduler.Run(context.Background()); err == nil {
		t.Fatal("duplicate run loop accepted")
	}
	scheduler.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("close returned error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("close did not wake run loop")
	}
	scheduler.Close()
	if err := scheduler.Run(context.Background()); err == nil {
		t.Fatal("closed scheduler ran")
	}

	canceled := createTaskScheduler()
	if err := canceled.Every("later", time.Hour, func(context.Context) error { t.Fatal("unexpected task execution"); return nil }); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { done <- canceled.Run(ctx) }()
	time.Sleep(5 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("caller cancellation lost: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancellation did not wake run loop")
	}
	canceled.Close()

	failed := createTaskScheduler()
	defer failed.Close()
	backend := errors.New("task failed")
	if err := failed.Every("fail", time.Millisecond, func(context.Context) error { return backend }); err != nil {
		t.Fatal(err)
	}
	if err := failed.Run(context.Background()); !errors.Is(err, backend) {
		t.Fatalf("run loop swallowed callback failure: %v", err)
	}

	closing := createTaskScheduler()
	entered := make(chan struct{})
	release := make(chan struct{})
	if err := closing.Every("fail-on-close", time.Millisecond, func(context.Context) error {
		close(entered)
		<-release
		return backend
	}); err != nil {
		t.Fatal(err)
	}
	go func() { done <- closing.Run(context.Background()) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("closing task did not start")
	}
	closing.Close()
	close(release)
	select {
	case err := <-done:
		if !errors.Is(err, backend) {
			t.Fatalf("close hid callback error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("closing task did not return")
	}
}

func TestTaskSchedulerOverdueLoopAndCallbackCancellation(t *testing.T) {
	scheduler := createTaskScheduler()
	count := 0
	if err := scheduler.Every("overdue", time.Millisecond, func(context.Context) error {
		count++
		time.Sleep(3 * time.Millisecond)
		if count == 2 {
			scheduler.Close()
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := scheduler.Run(context.Background()); err != nil || count != 2 {
		t.Fatalf("overdue loop failed: count=%d err=%v", count, err)
	}

	clock := createFakeClock(time.Unix(0, 0))
	other := createTaskScheduler()
	defer other.Close()
	if err := other.UseClock(clock.Now); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := other.Every("cancel", time.Second, func(context.Context) error { cancel(); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := clock.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := other.RunDue(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("callback cancellation was lost: %v", err)
	}
}

func TestTaskSchedulerValidationAndFakeClockConcurrency(t *testing.T) {
	scheduler := createTaskScheduler()
	if _, err := scheduler.RunDue(context.Background()); err == nil {
		t.Fatal("empty scheduler accepted runDue")
	}
	if err := scheduler.Run(context.Background()); err == nil {
		t.Fatal("empty scheduler accepted run")
	}
	if _, err := scheduler.RunDue(nil); err == nil {
		t.Fatal("nil context accepted")
	}
	if err := scheduler.Run(nil); err == nil {
		t.Fatal("nil run context accepted")
	}
	if err := scheduler.UseClock(nil); err == nil {
		t.Fatal("nil clock accepted")
	}
	clock := createFakeClock(time.Unix(0, 0))
	if err := scheduler.UseClock(clock.Now); err != nil {
		t.Fatal(err)
	}
	callback := func(context.Context) error { return nil }
	if err := scheduler.Every("bad/name", time.Second, callback); err == nil {
		t.Fatal("invalid name accepted")
	}
	for _, interval := range []time.Duration{0, -time.Second, 25 * time.Hour} {
		if err := scheduler.Every("valid", interval, callback); err == nil {
			t.Fatalf("invalid interval accepted: %v", interval)
		}
	}
	if err := scheduler.Every("valid", time.Second, nil); err == nil {
		t.Fatal("nil callback accepted")
	}
	if err := scheduler.Every("valid", time.Second, callback); err != nil {
		t.Fatal(err)
	}
	if err := scheduler.Every("valid", time.Second, callback); err == nil {
		t.Fatal("duplicate name accepted")
	}
	if err := scheduler.UseClock(clock.Now); err == nil {
		t.Fatal("clock changed after registration")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := scheduler.RunDue(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := clock.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	if got, err := scheduler.RunDue(context.Background()); err != nil || got != 1 {
		t.Fatalf("valid task did not run: %d, %v", got, err)
	}
	if err := scheduler.Every("late", time.Second, callback); err == nil {
		t.Fatal("late registration accepted")
	}
	scheduler.Close()
	if err := scheduler.Every("closed", time.Second, callback); err == nil {
		t.Fatal("closed scheduler accepted task")
	}
	if err := scheduler.UseClock(clock.Now); err == nil {
		t.Fatal("closed scheduler accepted clock")
	}

	var workers sync.WaitGroup
	for i := 0; i < 32; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			if err := clock.Advance(time.Second); err != nil {
				t.Error(err)
			}
		}()
	}
	workers.Wait()
	if !clock.Now().Equal(time.Unix(0, 0).Add(33 * time.Second)) {
		t.Fatal("concurrent fake clock advances lost")
	}
}

func TestInvalidScheduledTaskDoesNotSampleClockOrReserveName(t *testing.T) {
	scheduler := createTaskScheduler()
	defer scheduler.Close()
	reads, runs := 0, 0
	if err := scheduler.UseClock(func() time.Time { reads++; return time.Unix(0, 0) }); err != nil {
		t.Fatal(err)
	}
	for _, input := range []struct {
		name     string
		interval time.Duration
		execute  func(context.Context) error
	}{
		{"bad/name", time.Second, func(context.Context) error { runs++; return nil }},
		{"valid", 0, func(context.Context) error { runs++; return nil }},
		{"valid", time.Second, nil},
	} {
		if err := scheduler.Every(input.name, input.interval, input.execute); err == nil {
			t.Fatal("invalid task accepted")
		}
	}
	if reads != 0 || runs != 0 || len(scheduler.Snapshot()) != 0 {
		t.Fatal("invalid registration changed scheduler", reads, runs)
	}
	if err := scheduler.Every("valid", time.Second, func(context.Context) error { runs++; return nil }); err != nil {
		t.Fatal("invalid registration reserved task name", err)
	}
	if reads != 1 || runs != 0 || len(scheduler.Snapshot()) != 1 {
		t.Fatal("valid registration executed task or lost metadata", reads, runs)
	}
}
