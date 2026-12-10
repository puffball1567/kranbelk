package kranbelk

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestBatchValidation(t *testing.T) {
	valid := BatchOptions{ChunkSize: 1, Parallelism: 1}
	read := func(context.Context, int) ([]int, error) { panic("unexpected batch read") }
	process := func(context.Context, []int) error { panic("unexpected batch processing") }
	ctx := context.Background()
	for _, args := range []BatchOptions{
		{Parallelism: 1}, {ChunkSize: 10001, Parallelism: 1},
		{ChunkSize: 1}, {ChunkSize: 1, Parallelism: 65},
	} {
		if err := testRunIntBatch(ctx, args, read, process); err == nil {
			t.Errorf("accepted invalid options %+v", args)
		}
	}
	var typedNil *embeddedBatchContext
	for _, missing := range []context.Context{nil, typedNil} {
		if err := testRunIntBatch(missing, valid, read, process); err == nil {
			t.Error("accepted nil context")
		}
	}
	if err := testRunIntBatch(ctx, valid, nil, process); err == nil {
		t.Error("accepted nil read callback")
	}
	if err := testRunIntBatch(ctx, valid, read, nil); err == nil {
		t.Error("accepted nil process callback")
	}
	if err := testRunIntBatch(ctx, valid, func(context.Context, int) ([]int, error) {
		return []int{1, 2}, nil
	}, process); err == nil || !strings.Contains(err.Error(), "exceeded") {
		t.Fatalf("oversized chunk error = %v", err)
	}
	canceled, cancel := context.WithCancelCause(ctx)
	cause := errors.New("batch preflight canceled")
	cancel(cause)
	if err := testRunIntBatch(canceled, valid, read, process); !errors.Is(err, cause) {
		t.Fatalf("canceled batch error = %v", err)
	}
}

type embeddedBatchContext struct{ context.Context }

func TestBatchBoundsParallelismAndDrainsAtEOF(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	type contextKey struct{}
	ctx = context.WithValue(ctx, contextKey{}, "source")
	started := make(chan struct{}, 3)
	release := make(chan struct{})
	eof := make(chan struct{})
	finish := make(chan error, 1)
	var reads atomic.Int32
	var seenMu sync.Mutex
	seen := make(map[int]int)
	go func() {
		finish <- testRunIntBatch(ctx, BatchOptions{ChunkSize: 4, Parallelism: 3},
			func(ctx context.Context, limit int) ([]int, error) {
				if ctx.Value(contextKey{}) != "source" || limit != 4 {
					return nil, errors.New("read lost context or chunk limit")
				}
				index := int(reads.Add(1))
				if index == 7 {
					close(eof)
					return nil, nil
				}
				if index > 7 {
					return nil, errors.New("read repeated after EOF")
				}
				return []int{index}, nil // Short nonempty chunks do not terminate the source.
			}, func(ctx context.Context, chunk []int) error {
				if chunk[0] <= 3 {
					started <- struct{}{}
					select {
					case <-release:
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				if chunk[0] == 6 {
					select {
					case <-eof: // An idle worker must see EOF while this chunk is still active.
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				seenMu.Lock()
				defer seenMu.Unlock()
				seen[chunk[0]]++
				return ctx.Err()
			})
	}()
	for index := 0; index < 3; index++ {
		select {
		case <-started:
		case err := <-finish:
			t.Fatalf("batch finished before reaching configured concurrency: %v", err)
		case <-ctx.Done():
			t.Fatal("batch did not process three concurrent chunks")
		}
	}
	if count := reads.Load(); count != 3 {
		t.Errorf("prefetched %d chunks with three workers", count)
	}
	close(release)
	if err := <-finish; err != nil {
		t.Fatalf("batch failed: %v", err)
	}
	if want := (map[int]int{1: 1, 2: 1, 3: 1, 4: 1, 5: 1, 6: 1}); !reflect.DeepEqual(seen, want) {
		t.Fatalf("processed %v, want %v", seen, want)
	}
}

func TestBatchFailureCancelsAndJoinsActiveCallbacks(t *testing.T) {
	for _, phase := range []string{"read", "process", "parent"} {
		t.Run(phase, func(t *testing.T) {
			deadline, bounded := context.WithTimeout(context.Background(), 5*time.Second)
			defer bounded()
			ctx, cancel := context.WithCancelCause(deadline)
			defer cancel(nil)
			cause := errors.New("batch stopped in " + phase)
			active := make(chan struct{})
			stopped := make(chan struct{})
			reads := 0 // Reads are serialized even while a process callback is running.
			processedSecond := false
			err := testRunIntBatch(ctx, BatchOptions{ChunkSize: 1, Parallelism: 2},
				func(ctx context.Context, limit int) ([]int, error) {
					reads++
					if reads == 1 {
						return []int{1}, nil
					}
					select {
					case <-active:
					case <-ctx.Done():
						return nil, ctx.Err()
					}
					if phase == "read" {
						return nil, cause
					}
					if phase == "parent" {
						cancel(cause)
					}
					return []int{2}, nil
				}, func(ctx context.Context, chunk []int) error {
					if chunk[0] == 2 {
						processedSecond = true
						return cause
					}
					close(active)
					<-ctx.Done()
					close(stopped)
					return ctx.Err()
				})
			if !errors.Is(err, cause) || reads != 2 {
				t.Fatalf("batch failure = %v, reads = %d", err, reads)
			}
			if processedSecond != (phase == "process") {
				t.Fatalf("unexpected admission of second chunk: %v", processedSecond)
			}
			select {
			case <-stopped:
			default:
				t.Fatal("batch returned before canceled callback stopped")
			}
		})
	}
}

func TestBatchNativeExceptions(t *testing.T) {
	for _, readThrows := range []bool{true, false} {
		cause := errors.New("batch callback threw")
		if err := testThrowingBatch(context.Background(), readThrows, cause); !errors.Is(err, cause) {
			t.Fatalf("native exception = %v, want %v", err, cause)
		}
	}
}

func TestBatchProgressCountsSuccessfulChunksAndStopsOnErrors(t *testing.T) {
	ctx := context.Background()
	options := BatchOptions{ChunkSize: 3, Parallelism: 4}
	reads := 0
	read := func(context.Context, int) ([]int, error) {
		reads++
		if reads <= 16 {
			return []int{1, 2, 3}, nil
		}
		return nil, nil
	}
	observe := func(progress BatchProgress) error { return nil }
	handle := func(context.Context, []int) error { return nil }
	if err := testRunIntBatchWithProgress(ctx, options, read, nil, observe); err == nil || reads != 0 {
		t.Fatalf("missing processor reached the source: %v, reads %d", err, reads)
	}
	var observed []BatchProgress
	err := testRunIntBatchWithProgress(ctx, options, read, handle, func(progress BatchProgress) error {
		observed = append(observed, progress)
		return nil
	})
	if err != nil || len(observed) != 16 {
		t.Fatalf("batch progress = %v, error = %v", observed, err)
	}
	for i, progress := range observed {
		if progress.CompletedChunks != uint64(i+1) || progress.CompletedItems != uint64(i+1)*3 {
			t.Fatalf("unordered or incorrect progress at %d: %+v", i, progress)
		}
	}
	options.Parallelism = 1
	cause := errors.New("batch processing interrupted")
	reads = 0
	observed = nil
	err = testRunIntBatchWithProgress(ctx, options, read, func(context.Context, []int) error {
		if reads == 2 {
			return cause
		}
		return nil
	}, func(progress BatchProgress) error {
		observed = append(observed, progress)
		return nil
	})
	if !errors.Is(err, cause) || len(observed) != 1 || observed[0].CompletedItems != 3 {
		t.Fatalf("failed chunk affected progress: %v, error %v", observed, err)
	}
	reads = 0
	err = testRunIntBatchWithProgress(ctx, options, read, handle, func(BatchProgress) error { return cause })
	if !errors.Is(err, cause) || reads != 1 {
		t.Fatalf("observer failure = %v, reads %d", err, reads)
	}
}
