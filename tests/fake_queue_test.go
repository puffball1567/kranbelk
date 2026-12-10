package kranbelk

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestFakeJobQueueCapturesAcceptedJobsAndRunsWorker(t *testing.T) {
	fake, err := createFakeJobQueue(2)
	if err != nil {
		t.Fatal(err)
	}
	defer fake.Close()
	queue := fake.Adapter()
	job := NewJob("notes.created", "42")
	if err := enqueueJob(queue, context.Background(), job); err != nil {
		t.Fatal(err)
	}
	job.Payload = "changed"
	recorded := fake.Enqueued()
	if len(recorded) != 1 || recorded[0].Payload != "42" {
		t.Fatalf("wrong captured job: %#v", recorded)
	}
	recorded[0].Payload = "changed snapshot"
	if fake.Enqueued()[0].Payload != "42" {
		t.Fatal("fake exposed mutable internal state")
	}
	worker, err := createJobWorker(queue)
	if err != nil {
		t.Fatal(err)
	}
	seen := ""
	if err := worker.Handle("notes.created", func(_ context.Context, payload string) error { seen = payload; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOne(context.Background()); err != nil || seen != "42" {
		t.Fatalf("fake did not execute queued job: %v, %q", err, seen)
	}
	if len(fake.Enqueued()) != 1 {
		t.Fatal("taking job erased enqueue history")
	}
}

func TestFakeJobQueueFailuresCapacityAndClose(t *testing.T) {
	if _, err := createFakeJobQueue(0); err == nil {
		t.Fatal("zero capacity accepted")
	}
	fake, err := createFakeJobQueue(1)
	if err != nil {
		t.Fatal(err)
	}
	queue := fake.Adapter()
	ctx := context.Background()
	backend := errors.New("backend unavailable")
	if err := fake.FailNext(nil); err == nil {
		t.Fatal("nil injected failure accepted")
	}
	if err := fake.FailNext(backend); err != nil {
		t.Fatal(err)
	}
	if err := fake.Enqueue(ctx, NewJob("bad/name", "")); err == nil {
		t.Fatal("invalid job accepted")
	}
	if err := fake.Enqueue(nil, NewJob("valid", "")); err == nil {
		t.Fatal("nil context accepted")
	}
	if err := fake.Enqueue(ctx, NewJob("valid", "first")); !errors.Is(err, backend) {
		t.Fatalf("one-shot failure was consumed by invalid input: %v", err)
	}
	if len(fake.Enqueued()) != 0 {
		t.Fatal("failed enqueue was recorded")
	}
	if err := fake.Enqueue(ctx, NewJob("valid", "first")); err != nil {
		t.Fatal(err)
	}
	if err := fake.Enqueue(ctx, NewJob("valid", "second")); err == nil {
		t.Fatal("full fake queue accepted job")
	}
	if len(fake.Enqueued()) != 1 {
		t.Fatal("capacity failure was recorded")
	}
	if err := fake.FailNext(backend); err != nil {
		t.Fatal(err)
	}
	if _, err := fake.Take(nil); err == nil {
		t.Fatal("nil take context accepted")
	}
	if _, err := fake.Take(ctx); !errors.Is(err, backend) {
		t.Fatalf("injected take failure lost: %v", err)
	}
	job, err := queue.Take(ctx)
	if err != nil || job.Payload != "first" {
		t.Fatalf("take after one-shot failure: %#v, %v", job, err)
	}
	fake.Close()
	fake.Close()
	if len(fake.Enqueued()) != 0 {
		t.Fatal("closed fake retained history")
	}
	if err := fake.FailNext(backend); err == nil {
		t.Fatal("closed fake accepted failure")
	}
	if err := fake.Enqueue(ctx, NewJob("valid", "")); err == nil {
		t.Fatal("closed fake accepted enqueue")
	}
	if _, err := fake.Take(ctx); err == nil {
		t.Fatal("closed fake accepted take")
	}
}

func TestFakeJobQueueConcurrentEnqueueAndCancellation(t *testing.T) {
	fake, err := createFakeJobQueue(64)
	if err != nil {
		t.Fatal(err)
	}
	defer fake.Close()
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := fake.Enqueue(canceled, NewJob("batch", "x")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := fake.Take(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for i := 0; i < 64; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			if err := fake.Enqueue(context.Background(), NewJob("batch", "x")); err != nil {
				t.Error(err)
			}
		}()
	}
	workers.Wait()
	if len(fake.Enqueued()) != 64 {
		t.Fatalf("accepted jobs = %d", len(fake.Enqueued()))
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for i := 0; i < 64; i++ {
		if _, err := fake.Take(ctx); err != nil {
			t.Fatal(err)
		}
	}
}
