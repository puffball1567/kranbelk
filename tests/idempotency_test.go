package kranbelk

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
)

func idempotencyRequest() IdempotencyRequest {
	return IdempotencyRequest{Operation: "orders.create", Subject: "Alice", Key: "opaque-request-key-001", Input: "canonical input"}
}

func directIdempotencyTransaction() IdempotencyTransaction {
	return IdempotencyTransaction{
		Run:       func(work func() error) error { return work() },
		Committed: func(error) bool { return false },
	}
}

func integerIdempotencyStore() IdempotencyStore[int] {
	return IdempotencyStore[int]{
		Operation: "orders.create",
		Claim:     func(string, string, string) (bool, error) { return true, nil },
		Load:      func(string, string) (int, error) { return 42, nil },
		Complete:  func(string, string, int) error { return nil },
	}
}

func TestIdempotencyValidatesBeforeEnteringTransaction(t *testing.T) {
	for _, key := range []string{"", "short", strings.Repeat("a", 65), strings.Repeat("a", 16) + "\n", "invalid,key,value"} {
		if validIdempotencyKey(key) {
			t.Fatalf("accepted invalid key %q", key)
		}
	}
	for _, key := range []string{strings.Repeat("a", 16), strings.Repeat("B", 64), "opaque-request-key-001"} {
		if !validIdempotencyKey(key) {
			t.Fatalf("rejected valid key %q", key)
		}
	}
	for _, operation := range []string{"", "bad operation", strings.Repeat("a", 129), "another.operation"} {
		request := idempotencyRequest()
		request.Operation = operation
		_, err := runIdempotent(request, integerIdempotencyStore(), directIdempotencyTransaction(), func() (int, error) { t.Fatal("invalid request reached work"); return 0, nil })
		if err == nil {
			t.Fatal("accepted invalid or mismatched operation", operation)
		}
	}
	request := idempotencyRequest()
	request.Key = "short"
	if _, err := runIdempotent(request, integerIdempotencyStore(), directIdempotencyTransaction(), func() (int, error) { return 1, nil }); err == nil {
		t.Fatal("invalid key entered coordinator")
	}
	for missing := 0; missing < 6; missing++ {
		store := integerIdempotencyStore()
		transaction := directIdempotencyTransaction()
		work := func() (int, error) { t.Fatal("missing callback reached work"); return 0, nil }
		switch missing {
		case 0:
			store.Claim = nil
		case 1:
			store.Complete = nil
		case 2:
			transaction.Run = nil
		case 3:
			transaction.Committed = nil
		case 4:
			store.Load = nil
		case 5:
			work = nil
		}
		if _, err := runIdempotent(idempotencyRequest(), store, transaction, work); err == nil {
			t.Fatal("accepted missing callback", missing)
		}
	}
}

func TestIdempotencyCreatesOnceAndReplaysTypedValue(t *testing.T) {
	type receipt struct{ ID int }
	request := idempotencyRequest()
	var saved receipt
	var canonical string
	completed := false
	calls := 0
	store := IdempotencyStore[receipt]{
		Operation: "orders.create",
		Claim: func(subject, key, input string) (bool, error) {
			if subject != request.Subject || key != request.Key {
				t.Fatal("identity changed", subject, key)
			}
			if completed && canonical != input {
				return false, idempotencyConflict()
			}
			return !completed, nil
		},
		Load: func(string, string) (receipt, error) { return saved, nil },
		Complete: func(subject, key string, value receipt) error {
			saved, canonical, completed = value, request.Input, true
			return nil
		},
	}
	work := func() (receipt, error) { calls++; return receipt{ID: 42}, nil }
	first, err := runIdempotent(request, store, directIdempotencyTransaction(), work)
	if err != nil || first.Replayed || first.Value.ID != 42 || first.AfterCommitError != nil {
		t.Fatal(first, err)
	}
	second, err := runIdempotent(request, store, directIdempotencyTransaction(), work)
	if err != nil || !second.Replayed || second.Value != first.Value || calls != 1 {
		t.Fatal("replay repeated work or changed result", second, err, calls)
	}
	request.Input = "different input"
	if _, err := runIdempotent(request, store, directIdempotencyTransaction(), work); !errors.Is(err, idempotencyConflict()) || calls != 1 {
		t.Fatal("conflict repeated work", err, calls)
	}
	zero := integerIdempotencyStore()
	zero.Claim = func(string, string, string) (bool, error) { return false, nil }
	zero.Load = func(string, string) (int, error) { return 0, nil }
	result, err := runIdempotent(idempotencyRequest(), zero, directIdempotencyTransaction(), func() (int, error) { t.Fatal("replay ran work"); return 0, nil })
	if err != nil || !result.Replayed || result.Value != 0 {
		t.Fatal("zero result lost", result, err)
	}
}

func TestIdempotencyPreservesFailuresAndRollback(t *testing.T) {
	failure := errors.New("private operation failure")
	rollbackFailure := errors.New("cleanup failure")
	for _, stage := range []string{"claim", "load", "work", "complete"} {
		store := integerIdempotencyStore()
		persisted := 0
		completions := 0
		store.Claim = func(string, string, string) (bool, error) {
			if stage == "claim" {
				return false, failure
			}
			return stage != "load", nil
		}
		store.Load = func(string, string) (int, error) { return 0, failure }
		store.Complete = func(string, string, int) error {
			completions++
			if stage == "complete" {
				return failure
			}
			return nil
		}
		transaction := directIdempotencyTransaction()
		transaction.Run = func(work func() error) error {
			err := work()
			if err != nil {
				persisted = 0
				return errors.Join(err, rollbackFailure)
			}
			return nil
		}
		_, err := runIdempotent(idempotencyRequest(), store, transaction, func() (int, error) {
			persisted++
			if stage == "work" {
				return 0, failure
			}
			return 1, nil
		})
		if !errors.Is(err, failure) || !errors.Is(err, rollbackFailure) || persisted != 0 {
			t.Fatal(stage, err, persisted)
		}
		if stage != "complete" && completions != 0 {
			t.Fatal("completed failed work", stage)
		}
	}
	for _, duringWork := range []bool{false, true} {
		store := IdempotencyStore[*int]{Operation: "orders.create",
			Claim:    func(string, string, string) (bool, error) { return duringWork, nil },
			Load:     func(string, string) (*int, error) { return nil, nil },
			Complete: func(string, string, *int) error { t.Fatal("nil result reached store"); return nil },
		}
		if _, err := runIdempotent(idempotencyRequest(), store, directIdempotencyTransaction(), func() (*int, error) { return nil, nil }); err == nil {
			t.Fatal("accepted nil result", duringWork)
		}
	}
}

func TestIdempotencyDistinguishesCommitAndDeliveryFailures(t *testing.T) {
	failure := errors.New("commit or delivery failed")
	for _, afterCommit := range []bool{false, true} {
		transaction := IdempotencyTransaction{
			Run: func(work func() error) error {
				if err := work(); err != nil {
					return err
				}
				return failure
			},
			Committed: func(err error) bool { return afterCommit && errors.Is(err, failure) },
		}
		outcome, err := runIdempotent(idempotencyRequest(), integerIdempotencyStore(), transaction, func() (int, error) { return 42, nil })
		if afterCommit {
			if err != nil || outcome.Value != 42 || !errors.Is(outcome.AfterCommitError, failure) {
				t.Fatal("committed result lost", outcome, err)
			}
		} else if !errors.Is(err, failure) {
			t.Fatal("commit failure became success", outcome, err)
		}
	}
	transaction := directIdempotencyTransaction()
	transaction.Run = func(func() error) error { return failure }
	transaction.Committed = func(error) bool { return true }
	if _, err := runIdempotent(idempotencyRequest(), integerIdempotencyStore(), transaction, func() (int, error) { t.Fatal("begin failure ran work"); return 0, nil }); !errors.Is(err, failure) {
		t.Fatal("missing result became committed success", err)
	}
}

func TestIdempotencyRejectsBrokenTransactionCallbacks(t *testing.T) {
	for _, mode := range []string{"missing", "twice", "swallowed"} {
		calls := 0
		transaction := directIdempotencyTransaction()
		transaction.Run = func(work func() error) error {
			if mode == "missing" {
				return nil
			}
			err := work()
			if mode == "twice" && err == nil {
				return work()
			}
			return nil
		}
		_, err := runIdempotent(idempotencyRequest(), integerIdempotencyStore(), transaction, func() (int, error) {
			calls++
			if mode == "swallowed" {
				return 0, errors.New("failed work")
			}
			return 42, nil
		})
		if err == nil || calls > 1 {
			t.Fatal("invalid transaction accepted", mode, err, calls)
		}
	}
}

func TestIdempotencyMissingCallbacksPerformNoTransactionOrStoreWork(t *testing.T) {
	for missing := 0; missing < 6; missing++ {
		calls := 0
		store := IdempotencyStore[int]{Operation: "orders.create",
			Claim:    func(string, string, string) (bool, error) { calls++; return true, nil },
			Load:     func(string, string) (int, error) { calls++; return 1, nil },
			Complete: func(string, string, int) error { calls++; return nil },
		}
		tx := IdempotencyTransaction{Run: func(fn func() error) error { calls++; return fn() }, Committed: func(error) bool { calls++; return true }}
		work := func() (int, error) { calls++; return 1, nil }
		switch missing {
		case 0:
			store.Claim = nil
		case 1:
			store.Load = nil
		case 2:
			store.Complete = nil
		case 3:
			tx.Run = nil
		case 4:
			tx.Committed = nil
		case 5:
			work = nil
		}
		if _, err := runIdempotent(idempotencyRequest(), store, tx, work); err == nil || calls != 0 {
			t.Fatal("incomplete configuration performed work", missing, calls, err)
		}
	}
}

func TestIdempotencyRetainedCallbackIsClosedAfterEveryExit(t *testing.T) {
	for _, mode := range []string{"never", "begin failure", "success", "work failure", "panic"} {
		t.Run(mode, func(t *testing.T) {
			var retained func() error
			calls := 0
			failure := errors.New("independent failure")
			marker := &struct{}{}
			store := integerIdempotencyStore()
			store.Claim = func(string, string, string) (bool, error) { calls++; return true, nil }
			store.Complete = func(string, string, int) error { calls++; return nil }
			tx := directIdempotencyTransaction()
			tx.Run = func(fn func() error) error {
				retained = fn
				if mode == "never" {
					return nil
				}
				if mode == "begin failure" {
					return failure
				}
				return fn()
			}
			func() {
				defer func() {
					if value := recover(); value != nil {
						if mode != "panic" || value != marker {
							t.Fatal("panic changed", value)
						}
					} else if mode == "panic" {
						t.Fatal("panic swallowed")
					}
				}()
				_, err := runIdempotent(idempotencyRequest(), store, tx, func() (int, error) {
					calls++
					if mode == "panic" {
						panic(marker)
					}
					if mode == "work failure" {
						return 0, failure
					}
					return 42, nil
				})
				if mode == "success" {
					if err != nil {
						t.Fatal(err)
					}
				} else if err == nil {
					t.Fatal("invalid transaction succeeded", mode)
				}
				if mode == "begin failure" && err != failure {
					t.Fatal("begin failure identity changed", err)
				}
			}()
			before := calls
			if err := retained(); err == nil || err.Error() != "idempotency transaction callback is closed" || calls != before {
				t.Fatal("retained callback performed work", mode, calls, err)
			}
		})
	}
}

func TestIdempotencyConcurrentRepeatedCallbackRunsWorkOnce(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var claims, workCalls, completions atomic.Int32
	store := integerIdempotencyStore()
	store.Claim = func(string, string, string) (bool, error) { claims.Add(1); return true, nil }
	store.Complete = func(string, string, int) error { completions.Add(1); return nil }
	tx := directIdempotencyTransaction()
	tx.Run = func(fn func() error) error {
		done := make(chan error, 1)
		go func() { done <- fn() }()
		<-started
		repeated := fn()
		close(release)
		return errors.Join(<-done, repeated)
	}
	_, err := runIdempotent(idempotencyRequest(), store, tx, func() (int, error) { workCalls.Add(1); close(started); <-release; return 42, nil })
	if err == nil || !strings.Contains(err.Error(), "repeated its callback") || claims.Load() != 1 || workCalls.Load() != 1 || completions.Load() != 1 {
		t.Fatal("concurrent callback repeated work", claims.Load(), workCalls.Load(), completions.Load(), err)
	}
}

func TestIdempotencyPrematureTransactionReturnRejectsResultAndCompletion(t *testing.T) {
	for _, stage := range []string{"claim", "work"} {
		t.Run(stage, func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			done := make(chan error, 1)
			var claims, workCalls, completions atomic.Int32
			failure := errors.New("transaction returned early")
			store := integerIdempotencyStore()
			store.Claim = func(string, string, string) (bool, error) {
				claims.Add(1)
				if stage == "claim" {
					close(started)
					<-release
				}
				return true, nil
			}
			store.Complete = func(string, string, int) error { completions.Add(1); return nil }
			tx := IdempotencyTransaction{Run: func(fn func() error) error { go func() { done <- fn() }(); <-started; return failure }, Committed: func(error) bool { t.Error("unfinished work classified as committed"); return true }}
			_, err := runIdempotent(idempotencyRequest(), store, tx, func() (int, error) { workCalls.Add(1); close(started); <-release; return 42, nil })
			close(release)
			callbackError := <-done
			if !errors.Is(err, failure) || !strings.Contains(err.Error(), "before its callback completed") || callbackError == nil || callbackError.Error() != "idempotency transaction callback is closed" || claims.Load() != 1 || completions.Load() != 0 {
				t.Fatal("premature return completed or accepted work", stage, err, callbackError)
			}
			if stage == "claim" && workCalls.Load() != 0 {
				t.Fatal("closed claim reached work")
			}
		})
	}
}

func TestIdempotencySwallowedPanicCannotProduceSuccessfulOutcome(t *testing.T) {
	tx := directIdempotencyTransaction()
	tx.Run = func(fn func() error) (err error) { defer func() { _ = recover() }(); return fn() }
	if _, err := runIdempotent(idempotencyRequest(), integerIdempotencyStore(), tx, func() (int, error) { panic("adapter must not swallow") }); err == nil {
		t.Fatal("swallowed panic became success")
	}
}
