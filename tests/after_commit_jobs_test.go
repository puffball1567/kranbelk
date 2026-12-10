package kranbelk

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestSQLAfterCommitJobEnqueueAfterSaveAndRollback(t *testing.T) {
	name, state := registerSQLProbe()
	db, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	fake, err := createFakeJobQueue(4)
	if err != nil {
		t.Fatal(err)
	}
	defer fake.Close()
	job := NewJob("notes.notify", "42")
	ctx := context.Background()
	err = db.WithTransactionEvents(ctx, nil, func(tx *sql.Tx, after *SQLAfterCommitEvents) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO notes (id) VALUES (42)"); err != nil {
			return err
		}
		if err := after.EnqueueJob(fake.Adapter(), job); err != nil {
			return err
		}
		job.Payload = "changed after scheduling"
		if len(fake.Enqueued()) != 0 {
			t.Fatal("job enqueued before commit")
		}
		return nil
	})
	if err != nil || state.commit != 1 || state.exec != 1 {
		t.Fatalf("save did not commit: %v, %+v", err, state)
	}
	if got := fake.Enqueued(); len(got) != 1 || got[0].Payload != "42" {
		t.Fatalf("committed job not enqueued: %#v", got)
	}

	rollback := errors.New("write failed")
	err = db.WithTransactionEvents(ctx, nil, func(tx *sql.Tx, after *SQLAfterCommitEvents) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO notes (id) VALUES (43)"); err != nil {
			return err
		}
		if err := after.EnqueueJob(fake.Adapter(), NewJob("notes.notify", "43")); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) || state.rollback != 1 || len(fake.Enqueued()) != 1 {
		t.Fatalf("rollback enqueued a job: %v, %+v, %#v", err, state, fake.Enqueued())
	}
	commitFailure := errors.New("commit failed")
	state.commitError = commitFailure
	err = db.WithTransactionEvents(ctx, nil, func(_ *sql.Tx, after *SQLAfterCommitEvents) error {
		return after.EnqueueJob(fake.Adapter(), NewJob("notes.notify", "44"))
	})
	if !errors.Is(err, commitFailure) || len(fake.Enqueued()) != 1 {
		t.Fatalf("failed commit enqueued a job: %v", err)
	}
}

func TestSQLAfterCommitJobDeliveryFailureAndValidation(t *testing.T) {
	name, state := registerSQLProbe()
	db, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	fake, err := createFakeJobQueue(1)
	if err != nil {
		t.Fatal(err)
	}
	defer fake.Close()
	backend := errors.New("queue unavailable")
	if err := fake.FailNext(backend); err != nil {
		t.Fatal(err)
	}
	var retained *SQLAfterCommitEvents
	err = db.WithTransactionEvents(context.Background(), nil, func(_ *sql.Tx, after *SQLAfterCommitEvents) error {
		retained = after
		if err := after.EnqueueJob(JobQueue{}, NewJob("valid", "")); err == nil {
			t.Fatal("missing enqueue callback accepted")
		}
		if err := after.EnqueueJob(fake.Adapter(), nil); err == nil {
			t.Fatal("nil job accepted")
		}
		if err := after.EnqueueJob(fake.Adapter(), NewJob("bad/name", "")); err == nil {
			t.Fatal("invalid job accepted")
		}
		return after.EnqueueJob(fake.Adapter(), NewJob("valid", "queued"))
	})
	if !afterCommitDeliveryFailed(err) || !afterCommitEventDeliveryFailed(err) || !errors.Is(err, backend) || state.commit != 1 || len(fake.Enqueued()) != 0 {
		t.Fatalf("post-commit queue failure lost: %v, %+v", err, state)
	}
	if err := retained.EnqueueJob(fake.Adapter(), NewJob("valid", "later")); err == nil {
		t.Fatal("closed scope accepted a job")
	}
}
