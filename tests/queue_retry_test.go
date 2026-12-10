package kranbelk

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func retryOptions(attempts int) JobRetryOptions {
	return JobRetryOptions{MaxAttempts: attempts, InitialDelay: time.Millisecond, MaxDelay: 8 * time.Millisecond}
}

type cancelOnSecondCheck struct {
	context.Context
	cancel context.CancelFunc
	checks int
}

func (ctx *cancelOnSecondCheck) Err() error {
	ctx.checks++
	if ctx.checks == 2 {
		ctx.cancel()
	}
	return ctx.Context.Err()
}

func TestJobWorkerRetrySuccessAndFailureRecord(t *testing.T) {
	queue, err := createMemoryJobQueue(2)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	failed, err := createMemoryFailedJobStore(2)
	if err != nil {
		t.Fatal(err)
	}
	defer failed.Close()
	worker, err := createJobWorkerWithRetry(queue.Adapter(), retryOptions(3), failed.Sink())
	if err != nil {
		t.Fatal(err)
	}
	attempts := 0
	backend := errors.New("temporary failure")
	if err := worker.Handle("notify", func(context.Context, string) error {
		attempts++
		if attempts < 3 {
			return backend
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := queue.Enqueue(ctx, NewJob("notify", "first")); err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOne(ctx); err != nil {
		t.Fatal(err)
	}
	if attempts != 3 || len(failed.All()) != 0 {
		t.Fatalf("unexpected successful retry: attempts=%d failed=%d", attempts, len(failed.All()))
	}

	worker, err = createJobWorkerWithRetry(queue.Adapter(), retryOptions(3), failed.Sink())
	if err != nil {
		t.Fatal(err)
	}
	attempts = 0
	if err := worker.Handle("notify", func(context.Context, string) error { attempts++; return backend }); err != nil {
		t.Fatal(err)
	}
	job := NewJob("notify", "second")
	if err := queue.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	job.Payload = "mutated"
	if err := worker.RunOne(ctx); !errors.Is(err, backend) {
		t.Fatalf("original handler error lost: %v", err)
	}
	if attempts != 3 {
		t.Fatalf("attempt count = %d", attempts)
	}
	records := failed.All()
	if len(records) != 1 || records[0].Attempts != 3 || records[0].Job.Payload != "second" || !errors.Is(records[0].Cause, backend) {
		t.Fatalf("wrong failed-job record: %#v", records)
	}
	records[0].Job.Payload = "changed snapshot"
	if failed.All()[0].Job.Payload != "second" {
		t.Fatal("failed-job snapshot leaked mutable state")
	}
}

func TestJobWorkerRetryCancellationAndFailureSinkError(t *testing.T) {
	ctx := context.Background()
	backend := errors.New("handler failed")
	sinkFailure := errors.New("failed-job sink unavailable")
	worker, err := createJobWorkerWithRetry(JobQueue{Take: func(context.Context) (*Job, error) { return NewJob("work", "x"), nil }}, retryOptions(2), FailedJobSink{
		Record: func(context.Context, *FailedJob) error { return sinkFailure },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.Handle("work", func(context.Context, string) error { return backend }); err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOne(ctx); !errors.Is(err, backend) || !errors.Is(err, sinkFailure) {
		t.Fatalf("joined failure lost: %v", err)
	}

	worker, err = createJobWorkerWithRetry(JobQueue{Take: func(context.Context) (*Job, error) { return NewJob("work", "x"), nil }}, retryOptions(3), FailedJobSink{})
	if err != nil {
		t.Fatal(err)
	}
	base, cancel := context.WithCancel(ctx)
	attempts := 0
	if err := worker.Handle("work", func(context.Context, string) error { attempts++; cancel(); return backend }); err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOne(base); !errors.Is(err, context.Canceled) || attempts != 1 {
		t.Fatalf("canceled handler retried: attempts=%d err=%v", attempts, err)
	}

	worker, err = createJobWorkerWithRetry(JobQueue{Take: func(context.Context) (*Job, error) { return NewJob("work", "x"), nil }}, retryOptions(3), FailedJobSink{})
	if err != nil {
		t.Fatal(err)
	}
	attempts = 0
	if err := worker.Handle("work", func(context.Context, string) error { attempts++; return context.DeadlineExceeded }); err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOne(ctx); !errors.Is(err, context.DeadlineExceeded) || attempts != 1 {
		t.Fatalf("terminal context error retried: attempts=%d err=%v", attempts, err)
	}

	worker, err = createJobWorkerWithRetry(JobQueue{Take: func(context.Context) (*Job, error) { return NewJob("work", "x"), nil }}, JobRetryOptions{MaxAttempts: 2, InitialDelay: time.Hour, MaxDelay: time.Hour}, FailedJobSink{})
	if err != nil {
		t.Fatal(err)
	}
	base, cancel = context.WithCancel(ctx)
	started := make(chan struct{})
	if err := worker.Handle("work", func(context.Context, string) error { close(started); return backend }); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- worker.RunOne(base) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("handler did not start")
	}
	time.Sleep(10 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("backoff did not stop on cancellation: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("backoff did not wake")
	}
}

func TestRetryBackoffAndStoreCancellationBoundaries(t *testing.T) {
	base, cancel := context.WithCancel(context.Background())
	time.AfterFunc(5*time.Millisecond, cancel)
	if err := waitJobRetry(base, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("backoff ignored cancellation: %v", err)
	}
	if err := waitJobRetry(base, time.Millisecond); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled backoff accepted: %v", err)
	}

	queue, err := createMemoryJobQueue(1)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	base, cancel = context.WithCancel(context.Background())
	if err := queue.Enqueue(&cancelOnSecondCheck{Context: base, cancel: cancel}, NewJob("work", "")); !errors.Is(err, context.Canceled) {
		t.Fatalf("enqueue ignored cancellation while acquiring lock: %v", err)
	}
	store, err := createMemoryFailedJobStore(1)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	base, cancel = context.WithCancel(context.Background())
	failed := NewFailedJob(NewJob("work", ""), 1, errors.New("failed"))
	if err := store.Record(&cancelOnSecondCheck{Context: base, cancel: cancel}, failed); !errors.Is(err, context.Canceled) {
		t.Fatalf("failed-job record ignored cancellation while acquiring lock: %v", err)
	}
	if len(store.All()) != 0 {
		t.Fatal("canceled failed-job record was retained")
	}
}

func TestJobRetryValidationAndFailedStore(t *testing.T) {
	if defaultJobRetryOptions().MaxAttempts != 1 {
		t.Fatal("default worker should attempt once")
	}
	for _, options := range []JobRetryOptions{
		{}, {MaxAttempts: 11}, {MaxAttempts: 1, InitialDelay: time.Millisecond},
		{MaxAttempts: 2}, {MaxAttempts: 2, InitialDelay: 2 * time.Millisecond, MaxDelay: time.Millisecond},
		{MaxAttempts: 2, InitialDelay: time.Millisecond, MaxDelay: 2 * time.Hour},
	} {
		calls := 0
		if _, err := createJobWorkerWithRetry(JobQueue{Take: func(context.Context) (*Job, error) { calls++; return nil, nil }}, options, FailedJobSink{}); err == nil {
			t.Fatalf("invalid retry policy accepted: %#v", options)
		}
		if calls != 0 {
			t.Fatal("invalid retry configuration dequeued a job", calls)
		}
	}
	if _, err := createJobWorkerWithRetry(JobQueue{}, retryOptions(2), FailedJobSink{}); err == nil {
		t.Fatal("missing take callback accepted")
	}
	if _, err := createMemoryFailedJobStore(0); err == nil {
		t.Fatal("zero failed-job capacity accepted")
	}
	store, err := createMemoryFailedJobStore(1)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	failure := NewFailedJob(NewJob("work", "payload"), 2, errors.New("failed"))
	if err := store.Record(nil, failure); err == nil {
		t.Fatal("nil context accepted")
	}
	if err := store.Record(ctx, nil); err == nil {
		t.Fatal("nil failed job accepted")
	}
	for _, record := range []*FailedJob{
		NewFailedJob(NewJob("bad/name", ""), 1, failure.Cause),
		NewFailedJob(NewJob("work", ""), 0, failure.Cause),
		NewFailedJob(NewJob("work", ""), 1, nil),
	} {
		if err := store.Record(ctx, record); err == nil {
			t.Fatalf("invalid failure accepted: %#v", record)
		}
	}
	if err := store.Sink().Record(ctx, failure); err != nil {
		t.Fatal(err)
	}
	if err := store.Record(ctx, failure); err == nil {
		t.Fatal("full failed-job store accepted a record")
	}
	if got := store.All(); len(got) != 1 || got[0].Attempts != 2 {
		t.Fatalf("wrong stored failures: %#v", got)
	}
	store.Close()
	store.Close()
	if err := store.Record(ctx, failure); err == nil {
		t.Fatal("closed store accepted a record")
	}
	if len(store.All()) != 0 {
		t.Fatal("closed store retained failures")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := store.Record(canceled, failure); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}

	worker, err := createJobWorker(JobQueue{Take: func(context.Context) (*Job, error) { return NewJob("work", ""), nil }})
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.ConfigureRetry(JobRetryOptions{MaxAttempts: 2, InitialDelay: time.Millisecond, MaxDelay: 0}, FailedJobSink{}); err == nil {
		t.Fatal("invalid worker policy accepted")
	}
	if err := worker.ConfigureRetry(retryOptions(2), FailedJobSink{}); err != nil {
		t.Fatal(err)
	}
	if err := worker.Handle("work", func(context.Context, string) error { return errors.New(strings.Repeat("x", 1)) }); err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOne(ctx); err == nil {
		t.Fatal("exhausted handler succeeded without sink")
	}
}
