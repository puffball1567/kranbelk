package kranbelk

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
)

func TestEventDispatcherOrderSnapshotAndTypeSafety(t *testing.T) {
	bus := createEventDispatcher()
	key := EventKey[eventRecord]{Name: "notes.created"}
	ctx := context.Background()
	var seen []int
	if err := testEventDispatcherOn(bus, key, func(_ context.Context, value eventRecord) error {
		seen = append(seen, value.ID)
		return testEventDispatcherOn(bus, key, func(_ context.Context, value eventRecord) error {
			seen = append(seen, value.ID+100)
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}
	if err := testEventDispatcherOn(bus, key, func(_ context.Context, value eventRecord) error {
		seen = append(seen, value.ID+10)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := testEventDispatcherDispatch(bus, ctx, key, eventRecord{ID: 1}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(seen, []int{1, 11}) {
		t.Fatalf("listener order or dispatch snapshot changed: %v", seen)
	}
	seen = nil
	if err := testEventDispatcherDispatch(bus, ctx, key, eventRecord{ID: 2}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(seen, []int{2, 12, 102}) {
		t.Fatalf("new listener was not present on the next dispatch: %v", seen)
	}
	if err := testEventDispatcherOn(bus, EventKey[string]{Name: key.Name}, func(context.Context, string) error { return nil }); err == nil {
		t.Fatal("same event name accepted a different payload type")
	}
	if err := testEventDispatcherDispatch(bus, ctx, EventKey[string]{Name: key.Name}, "wrong"); err == nil {
		t.Fatal("dispatch accepted a different payload type")
	}
	if err := testEventDispatcherDispatch(bus, ctx, EventKey[eventRecord]{Name: "unused"}, eventRecord{}); err != nil {
		t.Fatal("unobserved event should succeed:", err)
	}
}

func TestEventDispatcherStopsOnErrorAndCancellation(t *testing.T) {
	bus := createEventDispatcher()
	key := EventKey[eventRecord]{Name: "notes.saved"}
	backend := errors.New("listener failed")
	called := false
	if err := testEventDispatcherOn(bus, key, func(context.Context, eventRecord) error { return backend }); err != nil {
		t.Fatal(err)
	}
	if err := testEventDispatcherOn(bus, key, func(context.Context, eventRecord) error { called = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := testEventDispatcherDispatch(bus, context.Background(), key, eventRecord{}); !errors.Is(err, backend) || called {
		t.Fatalf("listener error did not stop dispatch: %v, called=%v", err, called)
	}

	bus = createEventDispatcher()
	ctx, cancel := context.WithCancel(context.Background())
	if err := testEventDispatcherOn(bus, key, func(context.Context, eventRecord) error { cancel(); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := testEventDispatcherOn(bus, key, func(context.Context, eventRecord) error { called = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := testEventDispatcherDispatch(bus, ctx, key, eventRecord{}); !errors.Is(err, context.Canceled) || called {
		t.Fatalf("cancellation did not stop the next listener: %v, called=%v", err, called)
	}
	if err := testEventDispatcherDispatch(bus, ctx, key, eventRecord{}); !errors.Is(err, context.Canceled) {
		t.Fatal("pre-canceled dispatch lost context error:", err)
	}
}

func TestEventDispatcherValidationCloseAndConcurrentDispatch(t *testing.T) {
	bus := createEventDispatcher()
	key := EventKey[eventRecord]{Name: "notes.changed"}
	ctx := context.Background()
	if err := testEventDispatcherOn(bus, EventKey[eventRecord]{Name: "bad/name"}, func(context.Context, eventRecord) error { return nil }); err == nil {
		t.Fatal("invalid event name accepted")
	}
	if err := testEventDispatcherDispatch(bus, ctx, EventKey[eventRecord]{Name: ""}, eventRecord{}); err == nil {
		t.Fatal("empty event name accepted")
	}
	if err := testEventDispatcherOn(bus, key, nil); err == nil {
		t.Fatal("nil listener accepted")
	}
	if err := testEventDispatcherDispatch(bus, nil, key, eventRecord{}); err == nil {
		t.Fatal("nil context accepted")
	}
	if err := testEventDispatcherDispatch(bus, ctx, EventKey[*eventRecord]{Name: "pointer"}, nil); err == nil {
		t.Fatal("nil payload accepted")
	}
	if err := testEventDispatcherOn(bus, key, func(context.Context, eventRecord) error { return nil }); err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for i := 0; i < 32; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			if err := testEventDispatcherDispatch(bus, ctx, key, eventRecord{ID: 1}); err != nil {
				t.Error(err)
			}
		}()
	}
	workers.Wait()
	bus.Close()
	bus.Close()
	if err := testEventDispatcherOn(bus, key, func(context.Context, eventRecord) error { return nil }); err == nil {
		t.Fatal("closed dispatcher accepted registration")
	}
	if err := testEventDispatcherDispatch(bus, ctx, key, eventRecord{}); err == nil {
		t.Fatal("closed dispatcher accepted dispatch")
	}
}

func TestRejectedEventListenerDoesNotReserveNameOrType(t *testing.T) {
	bus := createEventDispatcher()
	defer bus.Close()
	if err := testEventDispatcherOn(bus, EventKey[eventRecord]{Name: "shared.created"}, nil); err == nil {
		t.Fatal("missing listener accepted")
	}
	var seen []string
	key := EventKey[string]{Name: "shared.created"}
	if err := testEventDispatcherOn(bus, key, func(_ context.Context, value string) error { seen = append(seen, "one:"+value); return nil }); err != nil {
		t.Fatal("rejected listener reserved its type", err)
	}
	if err := testEventDispatcherOn(bus, key, nil); err == nil {
		t.Fatal("missing later listener accepted")
	}
	if err := testEventDispatcherOn(bus, key, func(_ context.Context, value string) error { seen = append(seen, "two:"+value); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := testEventDispatcherDispatch(bus, context.Background(), key, "accepted"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(seen, []string{"one:accepted", "two:accepted"}) {
		t.Fatal("rejected listener changed order or delivery", seen)
	}
	if err := testEventDispatcherOn(bus, EventKey[eventRecord]{Name: key.Name}, func(context.Context, eventRecord) error { t.Fatal("wrong-type listener invoked"); return nil }); err == nil {
		t.Fatal("accepted payload type was replaced")
	}
}
