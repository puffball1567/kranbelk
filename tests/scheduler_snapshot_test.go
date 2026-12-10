package kranbelk

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestScheduleSnapshotDoesNotStartOrMutateScheduler(t *testing.T) {
	scheduler := createTaskScheduler()
	defer scheduler.Close()
	if len(scheduler.Snapshot()) != 0 {
		t.Fatal("empty scheduler returned schedules")
	}
	clock := createFakeClock(time.Unix(100, 0))
	if err := scheduler.UseClock(clock.Now); err != nil {
		t.Fatal("snapshot froze configuration", err)
	}
	calls := 0
	for _, name := range []string{"second", "first"} {
		if err := scheduler.Every(name, time.Minute, func(context.Context) error { calls++; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	before := scheduler.Snapshot()
	if len(before) != 2 || before[0].Name != "second" || before[1].Name != "first" || before[0].Interval != time.Minute || before[0].Running || !before[0].NextRun.Equal(time.Unix(160, 0)) {
		t.Fatalf("incorrect registration metadata: %+v", before)
	}
	before[0].Name = "changed"
	before[0].Interval = time.Nanosecond
	before[0].NextRun = time.Time{}
	before[0].Running = true
	if err := clock.Advance(2 * time.Minute); err != nil {
		t.Fatal(err)
	}
	listed := scheduler.Snapshot()
	if calls != 0 || listed[0].Name != "second" || listed[0].Interval != time.Minute || listed[0].Running || !listed[0].NextRun.Equal(time.Unix(160, 0)) {
		t.Fatalf("snapshot ran work, changed a deadline or shared storage: %+v", listed)
	}
	if err := scheduler.Every("third", time.Hour, func(context.Context) error { return nil }); err != nil {
		t.Fatal("snapshot prevented further registration", err)
	}
	if n, err := scheduler.RunDue(context.Background()); err != nil || n != 2 || calls != 2 {
		t.Fatal("listing interfered with due execution", n, calls, err)
	}
	after := scheduler.Snapshot()
	if !after[0].NextRun.Equal(time.Unix(280, 0)) || after[0].Running || len(listed) != 2 {
		t.Fatalf("next run or snapshot ownership was lost: %+v", after)
	}
	scheduler.Close()
	if !reflect.DeepEqual(scheduler.Snapshot(), after) {
		t.Fatal("close lost diagnostic metadata")
	}
}

func TestScheduleSnapshotDuringCallbackAndFailure(t *testing.T) {
	scheduler := createTaskScheduler()
	defer scheduler.Close()
	clock := createFakeClock(time.Unix(0, 0))
	if err := scheduler.UseClock(clock.Now); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	failure := errors.New("task failed")
	if err := scheduler.Every("running", time.Second, func(context.Context) error {
		// Snapshot must release its lock before any task callback is entered.
		inside := scheduler.Snapshot()
		if len(inside) != 1 || !inside[0].Running {
			return errors.New("callback did not observe running metadata")
		}
		close(entered)
		<-release
		return failure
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
		close(release)
		t.Fatal("callback or snapshot deadlocked")
	}
	active := scheduler.Snapshot()
	close(release)
	if err := <-done; !errors.Is(err, failure) {
		t.Fatal("callback failure changed", err)
	}
	if !active[0].Running || !active[0].NextRun.Equal(time.Unix(2, 0)) || scheduler.Snapshot()[0].Running {
		t.Fatal("running metadata did not follow execution or snapshots were shared")
	}
}

func TestScheduleSnapshotConcurrentRegistrationAndInspection(t *testing.T) {
	scheduler := createTaskScheduler()
	defer scheduler.Close()
	var readers sync.WaitGroup
	for i := 0; i < 8; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for j := 0; j < 100; j++ {
				for k, row := range scheduler.Snapshot() {
					if row.Name != fmt.Sprintf("task.%d", k) || row.Interval != time.Hour || row.Running || row.NextRun.IsZero() {
						t.Error("inconsistent registration snapshot", row)
					}
				}
			}
		}()
	}
	for i := 0; i < 64; i++ {
		if err := scheduler.Every(fmt.Sprintf("task.%d", i), time.Hour, func(context.Context) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	readers.Wait()
	if len(scheduler.Snapshot()) != 64 {
		t.Fatal("registrations were lost")
	}
}
