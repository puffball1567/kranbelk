package kranbelk

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type observedJobContext struct {
	context.Context
	mutex   sync.Mutex
	checks  int
	waiting chan struct{}
}

func (ctx *observedJobContext) Err() error {
	ctx.mutex.Lock()
	ctx.checks++
	if ctx.checks == 2 {
		close(ctx.waiting)
	}
	ctx.mutex.Unlock()
	return ctx.Context.Err()
}

func TestMemoryJobQueueFIFOAndWorker(t *testing.T) {
	queue, err := createMemoryJobQueue(2)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	adapter := queue.Adapter()
	worker, err := createJobWorker(adapter)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := worker.Handle("notes.created", func(_ context.Context, payload string) error {
		got = append(got, payload)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first := NewJob("notes.created", "first")
	if err := enqueueJob(adapter, ctx, first); err != nil {
		t.Fatal(err)
	}
	first.Payload = "changed after enqueue"
	if err := enqueueJob(adapter, ctx, NewJob("notes.created", "second")); err != nil {
		t.Fatal(err)
	}
	if err := queue.Enqueue(ctx, NewJob("notes.created", "third")); err == nil {
		t.Fatal("full queue accepted another job")
	}
	if err := worker.RunOne(ctx); err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOne(ctx); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "first,second" {
		t.Fatalf("wrong delivery order: %v", got)
	}
	if err := queue.Enqueue(ctx, NewJob("other", "payload")); err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOne(ctx); err == nil {
		t.Fatal("unregistered job was accepted")
	}
	expected := errors.New("handler failed")
	if err := worker.Handle("failure", func(context.Context, string) error { return expected }); err != nil {
		t.Fatal(err)
	}
	if err := queue.Enqueue(ctx, NewJob("failure", "")); err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOne(ctx); !errors.Is(err, expected) {
		t.Fatalf("handler error lost: %v", err)
	}
}

func TestMemoryJobQueueWakeCancellationAndClose(t *testing.T) {
	queue, err := createMemoryJobQueue(1)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	received := make(chan *Job, 1)
	failed := make(chan error, 1)
	go func() { job, err := queue.Take(ctx); received <- job; failed <- err }()
	if err := queue.Enqueue(ctx, NewJob("wake", "yes")); err != nil {
		t.Fatal(err)
	}
	select {
	case job := <-received:
		if job.Payload != "yes" {
			t.Fatalf("wrong job: %#v", job)
		}
	case <-ctx.Done():
		t.Fatal("take did not wake on enqueue")
	}
	if err := <-failed; err != nil {
		t.Fatal(err)
	}
	canceled, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := queue.Take(canceled); done <- err }()
	stop()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("wrong cancellation: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("take did not wake on cancellation")
	}
	go func() { _, err := queue.Take(context.Background()); done <- err }()
	queue.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("closed queue returned a job")
		}
	case <-time.After(time.Second):
		t.Fatal("take did not wake on close")
	}
	queue.Close()
	if err := queue.Enqueue(context.Background(), NewJob("wake", "")); err == nil {
		t.Fatal("closed queue accepted a job")
	}
}

func TestJobQueueValidationAndWorkerRun(t *testing.T) {
	if _, err := createMemoryJobQueue(0); err == nil {
		t.Fatal("zero capacity accepted")
	}
	queue, err := createMemoryJobQueue(32)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	ctx := context.Background()
	for _, job := range []*Job{nil, NewJob("bad/name", ""), NewJob("valid", strings.Repeat("x", 65537))} {
		if err := queue.Enqueue(ctx, job); err == nil {
			t.Fatalf("invalid job accepted: %#v", job)
		}
	}
	if err := enqueueJob(JobQueue{}, ctx, NewJob("valid", "")); err == nil {
		t.Fatal("missing enqueue accepted")
	}
	if err := enqueueJob(queue.Adapter(), nil, NewJob("valid", "")); err == nil {
		t.Fatal("nil context accepted")
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if err := queue.Enqueue(canceled, NewJob("valid", "")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := queue.Take(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := queue.Take(nil); err == nil {
		t.Fatal("nil take context accepted")
	}
	if _, err := createJobWorker(JobQueue{}); err == nil {
		t.Fatal("missing take accepted")
	}
	worker, err := createJobWorker(queue.Adapter())
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.Handle("bad/name", func(context.Context, string) error { return nil }); err == nil {
		t.Fatal("invalid handler name accepted")
	}
	if err := worker.Handle("valid", nil); err == nil {
		t.Fatal("nil handler accepted")
	}
	if err := worker.Handle("valid", func(context.Context, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := worker.Handle("valid", func(context.Context, string) error { return nil }); err == nil {
		t.Fatal("duplicate handler accepted")
	}
	if err := worker.RunOne(nil); err == nil {
		t.Fatal("nil worker context accepted")
	}
	if err := worker.Run(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := queue.Enqueue(ctx, NewJob("valid", "done")); err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOne(ctx); err != nil {
		t.Fatal(err)
	}
	invalid := JobQueue{Take: func(context.Context) (*Job, error) { return NewJob("bad/name", ""), nil }}
	worker, err = createJobWorker(invalid)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOne(ctx); err == nil {
		t.Fatal("invalid backend job accepted")
	}
	boom := errors.New("take failed")
	worker, err = createJobWorker(JobQueue{Take: func(context.Context) (*Job, error) { return nil, boom }})
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOne(ctx); !errors.Is(err, boom) {
		t.Fatal(err)
	}
}

func TestMemoryJobQueueConcurrentProducers(t *testing.T) {
	queue, err := createMemoryJobQueue(64)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	var workers sync.WaitGroup
	for i := 0; i < 64; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			if err := queue.Enqueue(context.Background(), NewJob("batch", "x")); err != nil {
				t.Error(err)
			}
		}()
	}
	workers.Wait()
	for i := 0; i < 64; i++ {
		if _, err := queue.Take(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestJobQueueCancellationAfterWaitAndAdapterGuards(t *testing.T) {
	queue, err := createMemoryJobQueue(1)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	base, cancel := context.WithCancel(context.Background())
	observed := &observedJobContext{Context: base, waiting: make(chan struct{})}
	done := make(chan error, 1)
	go func() { _, err := queue.Take(observed); done <- err }()
	select {
	case <-observed.waiting:
	case <-time.After(time.Second):
		t.Fatal("take did not reach wait loop")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("wrong wait cancellation: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("context callback did not wake waiter")
	}

	if err := enqueueJob(queue.Adapter(), context.Background(), NewJob("bad/name", "")); err == nil {
		t.Fatal("invalid helper job accepted")
	}
	if err := enqueueJob(queue.Adapter(), base, NewJob("valid", "")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := NewJobWorker(JobQueue{}).RunOne(context.Background()); err == nil {
		t.Fatal("worker accepted missing take")
	}

	workerContext, stopWorker := context.WithCancel(context.Background())
	worker, err := createJobWorker(JobQueue{Take: func(context.Context) (*Job, error) { stopWorker(); return NewJob("valid", ""), nil }})
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOne(workerContext); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestJobWorkerRejectsInvalidTakenJobsBeforeRetry(t *testing.T) {
	for _, tc := range []struct {
		name    string
		job     *Job
		message string
	}{
		{"missing", nil, "job must not be nil"},
		{"name", NewJob("bad/name", "private"), "job name"},
		{"payload", NewJob("valid", strings.Repeat("x", 65537)), "job payload"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			takes, handlers, records := 0, 0, 0
			queue := JobQueue{Take: func(context.Context) (*Job, error) { takes++; return tc.job, nil }}
			worker, err := createJobWorkerWithRetry(queue, retryOptions(3), FailedJobSink{Record: func(context.Context, *FailedJob) error { records++; return nil }})
			if err != nil {
				t.Fatal(err)
			}
			if err := worker.Handle("valid", func(context.Context, string) error { handlers++; return errors.New("handler must not run") }); err != nil {
				t.Fatal(err)
			}
			err = worker.RunOne(context.Background())
			requireError(t, err, tc.message)
			if takes != 1 || handlers != 0 || records != 0 {
				t.Fatal("invalid record reached retry or failure sink", takes, handlers, records)
			}
		})
	}
}

func TestJobQueueConfigurationDoesNotExecuteCallbacks(t *testing.T) {
	calls := 0
	queue := JobQueue{
		Enqueue: func(context.Context, *Job) error { calls++; return nil },
		Take:    func(context.Context) (*Job, error) { calls++; return NewJob("valid", ""), nil },
	}
	if err := enqueueJob(queue, context.Background(), nil); err == nil {
		t.Fatal("nil job accepted")
	}
	worker, err := createJobWorker(queue)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.Handle("valid", nil); err == nil {
		t.Fatal("nil handler accepted")
	}
	if calls != 0 {
		t.Fatal("job configuration invoked queue", calls)
	}
}
