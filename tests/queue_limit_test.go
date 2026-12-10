package kranbelk

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestJobWorkerRunJobsRetainsRemainingFIFO(t *testing.T) {
	queue, err := createMemoryJobQueue(3)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	worker, err := createJobWorker(queue.Adapter())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var got []string
	if err := worker.Handle("work", func(_ context.Context, payload string) error {
		got = append(got, payload)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, payload := range []string{"first", "second", "third"} {
		if err := queue.Enqueue(ctx, NewJob("work", payload)); err != nil {
			t.Fatal(err)
		}
	}
	if err := worker.RunJobs(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"first", "second"}) {
		t.Fatalf("batch = %v", got)
	}
	if err := worker.RunJobs(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"first", "second", "third"}) {
		t.Fatalf("remaining batch = %v", got)
	}
}

func TestJobWorkerRunJobsValidatesBeforeTake(t *testing.T) {
	calls := 0
	failure := errors.New("queue unavailable")
	worker, err := createJobWorker(JobQueue{Take: func(context.Context) (*Job, error) {
		calls++
		return nil, failure
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int{-1, 0, 1000001} {
		if err := worker.RunJobs(context.Background(), limit); err == nil {
			t.Fatalf("accepted limit %d", limit)
		}
	}
	if err := worker.RunJobs(nil, 1); err == nil {
		t.Fatal("accepted nil context")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := worker.RunJobs(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context: %v", err)
	}
	if calls != 0 {
		t.Fatalf("invalid input consumed %d jobs", calls)
	}
	if err := worker.RunJobs(context.Background(), 1000000); !errors.Is(err, failure) || calls != 1 {
		t.Fatalf("upper bound / queue failure: calls=%d error=%v", calls, err)
	}
}

func TestJobWorkerRunJobsCountsJobsAcrossRetries(t *testing.T) {
	queue, err := createMemoryJobQueue(2)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	worker, err := createJobWorkerWithRetry(queue.Adapter(), retryOptions(2), FailedJobSink{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	attempts := 0
	transient := errors.New("retry")
	if err := worker.Handle("work", func(context.Context, string) error {
		attempts++
		if attempts == 1 {
			return transient
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, payload := range []string{"first", "second"} {
		if err := queue.Enqueue(ctx, NewJob("work", payload)); err != nil {
			t.Fatal(err)
		}
	}
	if err := worker.RunJobs(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d", attempts)
	}
	remaining, err := queue.Take(ctx)
	if err != nil || remaining.Payload != "second" {
		t.Fatalf("remaining = %#v, %v", remaining, err)
	}
}

func TestJobWorkerRunJobsPreservesFailureAndPendingJobs(t *testing.T) {
	queue, err := createMemoryJobQueue(2)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	failed, err := createMemoryFailedJobStore(1)
	if err != nil {
		t.Fatal(err)
	}
	defer failed.Close()
	worker, err := createJobWorkerWithRetry(queue.Adapter(), retryOptions(2), failed.Sink())
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("handler failed")
	if err := worker.Handle("work", func(context.Context, string) error { return failure }); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, payload := range []string{"failed", "untouched"} {
		if err := queue.Enqueue(ctx, NewJob("work", payload)); err != nil {
			t.Fatal(err)
		}
	}
	if err := worker.RunJobs(ctx, 2); !errors.Is(err, failure) {
		t.Fatalf("handler failure = %v", err)
	}
	if history := failed.All(); len(history) != 1 || history[0].Attempts != 2 || history[0].Job.Payload != "failed" {
		t.Fatalf("failed history = %#v", history)
	}
	remaining, err := queue.Take(ctx)
	if err != nil || remaining.Payload != "untouched" {
		t.Fatalf("remaining = %#v, %v", remaining, err)
	}
}

func TestJobWorkerRunJobsWaitsAndCancels(t *testing.T) {
	queue, err := createMemoryJobQueue(1)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	worker, err := createJobWorker(queue.Adapter())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- worker.RunJobs(ctx, 1) }()
	select {
	case err := <-done:
		t.Fatalf("empty queue must wait: %v", err)
	case <-time.After(10 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("wait cancellation = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("worker did not stop")
	}
}

func TestJobWorkerRunJobsObservesFinalCancellation(t *testing.T) {
	queue, err := createMemoryJobQueue(2)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	worker, err := createJobWorker(queue.Adapter())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := worker.Handle("work", func(context.Context, string) error { cancel(); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := queue.Enqueue(ctx, NewJob("work", "first")); err != nil {
		t.Fatal(err)
	}
	if err := queue.Enqueue(ctx, NewJob("work", "remaining")); err != nil {
		t.Fatal(err)
	}
	if err := worker.RunJobs(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("final cancellation = %v", err)
	}
	remaining, err := queue.Take(context.Background())
	if err != nil || remaining.Payload != "remaining" {
		t.Fatalf("remaining = %#v, %v", remaining, err)
	}
}
