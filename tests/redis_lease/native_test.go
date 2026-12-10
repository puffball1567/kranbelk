package main

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestRedisLeasePanicReleasesOwnedToken(t *testing.T) {
	store, err := createRedisLeaseStore(fixtureOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	options := defaultRedisLeaseRunOptions()
	options.Lease = time.Second
	options.Timeout = 3 * time.Second
	sentinel := errors.New("lease panic")
	func() {
		defer func() {
			if recover() != sentinel {
				t.Fatal("lease did not propagate callback panic")
			}
		}()
		_, _ = store.Run(context.Background(), "panic", options, func(context.Context) error { panic(sentinel) })
		t.Fatal("panic missing")
	}()
	ran, err := store.Run(context.Background(), "panic", options, func(context.Context) error { return nil })
	if err != nil || !ran {
		t.Fatal("panic cleanup did not release owned key", ran, err)
	}
}
func TestRedisLeaseWaitsForCanceledCallback(t *testing.T) {
	store, err := createRedisLeaseStore(fixtureOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	options := defaultRedisLeaseRunOptions()
	options.Lease = time.Second
	options.Timeout = 100 * time.Millisecond
	entered, release := make(chan context.Context, 1), make(chan struct{})
	var released sync.Once
	defer released.Do(func() { close(release) })
	done := make(chan error, 1)
	go func() {
		_, err := store.Run(context.Background(), "joining", options, func(ctx context.Context) error { entered <- ctx; <-release; return nil })
		done <- err
	}()
	var execution context.Context
	select {
	case execution = <-entered:
	case <-time.After(time.Second):
		t.Fatal("work did not begin")
	}
	select {
	case <-execution.Done():
	case <-time.After(time.Second):
		t.Fatal("work timeout was not delivered")
	}
	select {
	case err := <-done:
		t.Fatal("run returned before callback completed", err)
	default:
	}
	released.Do(func() { close(release) })
	select {
	case err = <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("work timeout lost", err)
		}
	case <-time.After(time.Second):
		t.Fatal("run did not join callback")
	}
	ran, err := store.Run(context.Background(), "joining", options, func(context.Context) error { return nil })
	if err != nil || !ran {
		t.Fatal("completed callback leaked lease", ran, err)
	}
}
