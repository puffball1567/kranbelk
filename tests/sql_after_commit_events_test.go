package kranbelk

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
)

func TestSQLAfterCommitEventsDeliveryAndLifecycle(t *testing.T) {
	name, state := registerSQLProbe()
	db, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	bus := createEventDispatcher()
	key := EventKey[eventRecord]{Name: "notes.created"}
	var seen []int
	if err := testEventDispatcherOn(bus, key, func(ctx context.Context, event eventRecord) error {
		state.mutex.Lock()
		commits := state.commit
		state.mutex.Unlock()
		if commits != 1 {
			t.Fatalf("listener ran before commit: %d", commits)
		}
		if ctx.Value("request") != "example" {
			t.Fatal("request context lost")
		}
		seen = append(seen, event.ID)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), "request", "example")
	var retained *SQLAfterCommitEvents
	err = db.WithTransactionEvents(ctx, nil, func(_ *sql.Tx, events *SQLAfterCommitEvents) error {
		retained = events
		if err := testSQLAfterCommitEventsDispatch(events, bus, key, eventRecord{ID: 1}); err != nil {
			return err
		}
		if err := testSQLAfterCommitEventsDispatch(events, bus, key, eventRecord{ID: 2}); err != nil {
			return err
		}
		if len(seen) != 0 {
			t.Fatal("event delivered inside transaction")
		}
		return nil
	})
	if err != nil || !reflect.DeepEqual(seen, []int{1, 2}) || state.commit != 1 {
		t.Fatalf("events not delivered after commit: %v, %v, %+v", err, seen, state)
	}
	if err := testSQLAfterCommitEventsDispatch(retained, bus, key, eventRecord{ID: 3}); err == nil {
		t.Fatal("completed scope accepted an event")
	}
	if err := retained.ExecuteTransaction(db, ctx, nil, func(*sql.Tx, *SQLAfterCommitEvents) error { t.Fatal("scope reused"); return nil }); err == nil {
		t.Fatal("completed scope started another transaction")
	}
}

func TestSQLAfterCommitEventsDiscardOnFailure(t *testing.T) {
	name, state := registerSQLProbe()
	db, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	bus := createEventDispatcher()
	key := EventKey[eventRecord]{Name: "notes.created"}
	called := 0
	if err := testEventDispatcherOn(bus, key, func(context.Context, eventRecord) error { called++; return nil }); err != nil {
		t.Fatal(err)
	}
	workError := errors.New("write failed")
	var retained *SQLAfterCommitEvents
	err = db.WithTransactionEvents(context.Background(), nil, func(_ *sql.Tx, events *SQLAfterCommitEvents) error {
		retained = events
		if err := testSQLAfterCommitEventsDispatch(events, bus, key, eventRecord{}); err != nil {
			return err
		}
		return workError
	})
	if !errors.Is(err, workError) || afterCommitEventDeliveryFailed(err) || called != 0 || state.commit != 0 || state.rollback != 1 {
		t.Fatalf("failed work delivered an event: %v, called=%d, state=%+v", err, called, state)
	}
	if err := testSQLAfterCommitEventsDispatch(retained, bus, key, eventRecord{}); err == nil {
		t.Fatal("failed scope accepted an event")
	}
	state.commitError = errors.New("commit failed")
	err = db.WithTransactionEvents(context.Background(), nil, func(_ *sql.Tx, events *SQLAfterCommitEvents) error {
		return testSQLAfterCommitEventsDispatch(events, bus, key, eventRecord{})
	})
	if !errors.Is(err, state.commitError) || called != 0 {
		t.Fatalf("failed commit delivered an event: %v", err)
	}
	state.commitError = nil
	ctx, cancel := context.WithCancel(context.Background())
	err = db.WithTransactionEvents(ctx, nil, func(_ *sql.Tx, events *SQLAfterCommitEvents) error {
		if err := testSQLAfterCommitEventsDispatch(events, bus, key, eventRecord{}); err != nil {
			return err
		}
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || called != 0 {
		t.Fatalf("canceled transaction delivered an event: %v", err)
	}
}

func TestSQLAfterCommitEventsDeliveryFailureIsPostCommit(t *testing.T) {
	name, state := registerSQLProbe()
	db, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	bus := createEventDispatcher()
	key := EventKey[eventRecord]{Name: "notes.created"}
	listenerError := errors.New("listener failed")
	called := 0
	if err := testEventDispatcherOn(bus, key, func(context.Context, eventRecord) error { called++; return listenerError }); err != nil {
		t.Fatal(err)
	}
	if err := testEventDispatcherOn(bus, key, func(context.Context, eventRecord) error { called++; return nil }); err != nil {
		t.Fatal(err)
	}
	err = db.WithTransactionEvents(context.Background(), nil, func(_ *sql.Tx, events *SQLAfterCommitEvents) error {
		if err := testSQLAfterCommitEventsDispatch(events, bus, key, eventRecord{ID: 1}); err != nil {
			return err
		}
		return testSQLAfterCommitEventsDispatch(events, bus, key, eventRecord{ID: 2})
	})
	if !afterCommitEventDeliveryFailed(err) || !errors.Is(err, listenerError) || state.commit != 1 || called != 1 {
		t.Fatalf("listener failure lost committed status: %v, called=%d, state=%+v", err, called, state)
	}
	if afterCommitEventDeliveryFailed(nil) {
		t.Fatal("nil is a delivery failure")
	}
}

func TestSQLAfterCommitEventsValidationAndPanic(t *testing.T) {
	name, state := registerSQLProbe()
	db, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.WithTransactionEvents(context.Background(), nil, nil); err == nil {
		t.Fatal("nil callback accepted")
	}
	if state.begin != 0 {
		t.Fatal("invalid callback began transaction")
	}
	scope := NewSQLAfterCommitEvents()
	if err := scope.ExecuteTransaction(nil, context.Background(), nil, func(*sql.Tx, *SQLAfterCommitEvents) error { return nil }); err == nil {
		t.Fatal("nil database accepted")
	}
	if err := scope.ExecuteTransaction(db, context.Background(), nil, nil); err == nil {
		t.Fatal("nil scope callback accepted")
	}
	bus := createEventDispatcher()
	key := EventKey[eventRecord]{Name: "notes.created"}
	var retained *SQLAfterCommitEvents
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("panic did not propagate")
			}
		}()
		_ = db.WithTransactionEvents(context.Background(), nil, func(_ *sql.Tx, events *SQLAfterCommitEvents) error {
			retained = events
			if err := testSQLAfterCommitEventsDispatch(events, nil, key, eventRecord{}); err == nil {
				t.Fatal("nil dispatcher accepted")
			}
			if err := testSQLAfterCommitEventsDispatch(events, bus, EventKey[eventRecord]{Name: "bad/name"}, eventRecord{}); err == nil {
				t.Fatal("invalid key accepted")
			}
			if err := testSQLAfterCommitEventsDispatch(events, bus, EventKey[*eventRecord]{Name: "pointer"}, nil); err == nil {
				t.Fatal("nil payload accepted")
			}
			if err := testSQLAfterCommitEventsDispatch(events, bus, key, eventRecord{}); err != nil {
				t.Fatal(err)
			}
			panic("rollback")
		})
	}()
	if err := testSQLAfterCommitEventsDispatch(retained, bus, key, eventRecord{}); err == nil {
		t.Fatal("panicked scope accepted an event")
	}
	if state.commit != 0 || state.rollback != 1 {
		t.Fatalf("panic did not roll back: %+v", state)
	}
}

func TestSQLAfterCommitRejectedConfigurationPreservesScopeAndPendingEffects(t *testing.T) {
	name, state := registerSQLProbe()
	db, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	queue, err := createFakeJobQueue(2)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	bus := createEventDispatcher()
	key := EventKey[eventRecord]{Name: "notes.saved"}
	seen := 0
	if err := testEventDispatcherOn(bus, key, func(_ context.Context, event eventRecord) error {
		if state.commit != 1 || event.ID != 42 {
			t.Fatal("event ran before commit or changed", state.commit, event.ID)
		}
		seen++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	scope := NewSQLAfterCommitEvents()
	job := NewJob("notes.notify", "captured")
	if err := scope.EnqueueJob(queue.Adapter(), job); err != nil {
		t.Fatal(err)
	}
	job.Payload = "mutated"
	if err := testSQLAfterCommitEventsDispatch(scope, bus, key, eventRecord{ID: 42}); err != nil {
		t.Fatal(err)
	}
	if err := testSQLAfterCommitEventsDispatch(scope, nil, key, eventRecord{}); err == nil {
		t.Fatal("missing dispatcher accepted")
	}
	workCalls := 0
	work := func(*sql.Tx, *SQLAfterCommitEvents) error { workCalls++; return nil }
	if err := scope.ExecuteTransaction(nil, context.Background(), nil, work); err == nil {
		t.Fatal("missing database accepted")
	}
	if err := scope.ExecuteTransaction(db, context.Background(), nil, nil); err == nil {
		t.Fatal("missing callback accepted")
	}
	if state.begin != 0 || workCalls != 0 || seen != 0 || len(queue.Enqueued()) != 0 {
		t.Fatal("rejected configuration began work or delivery")
	}
	if err := scope.ExecuteTransaction(db, context.Background(), nil, work); err != nil {
		t.Fatal("rejection consumed scope", err)
	}
	enqueued := queue.Enqueued()
	if state.begin != 1 || state.commit != 1 || state.rollback != 0 || workCalls != 1 || seen != 1 || len(enqueued) != 1 || enqueued[0].Payload != "captured" {
		t.Fatal("pending effects were lost, changed or delivered more than once", state, workCalls, seen, enqueued)
	}
	if err := scope.ExecuteTransaction(db, context.Background(), nil, work); err == nil || workCalls != 1 || state.begin != 1 {
		t.Fatal("completed scope reused")
	}
}
