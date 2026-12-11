package kranbelk

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

type outboxFixture struct {
	db     *SQLDatabase
	box    *SQLiteJobOutbox
	now    *atomic.Int64
	source string
}

func newOutboxFixture(t *testing.T, options OutboxOptions) outboxFixture {
	t.Helper()
	clock := &atomic.Int64{}
	clock.Store(time.Now().UnixNano())
	source := filepath.Join(t.TempDir(), "outbox.db") + "?_pragma=busy_timeout(5000)"
	db, err := openSQLDatabase(context.Background(), "sqlite", source)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.WithTransaction(context.Background(), nil, func(tx *sql.Tx) error {
		for _, statement := range append(sqliteOutboxSchema(), "CREATE TABLE business (id TEXT PRIMARY KEY)") {
			if _, err := tx.Exec(statement); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	box, err := createSQLiteJobOutboxWithClock(db, options, func() time.Time { return time.Unix(0, clock.Load()) })
	if err != nil {
		t.Fatal(err)
	}
	return outboxFixture{db, box, clock, source}
}

func stageOutbox(t *testing.T, f outboxFixture, job *Job) string {
	t.Helper()
	var id string
	err := f.db.WithTransaction(context.Background(), nil, func(tx *sql.Tx) error {
		var err error
		id, err = f.box.Stage(context.Background(), tx, job)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func outboxCount(t *testing.T, f outboxFixture, where string) int {
	t.Helper()
	pool, err := f.db.Native()
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow("SELECT COUNT(*) FROM kranbelk_job_outbox WHERE " + where).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestOutboxTransactionRestartAndSnapshot(t *testing.T) {
	f := newOutboxFixture(t, defaultOutboxOptions())
	cause := errors.New("domain write rolled back")
	if err := f.db.WithTransaction(context.Background(), nil, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO business VALUES ('aborted')"); err != nil {
			return err
		}
		if _, err := f.box.Stage(context.Background(), tx, NewJob("saved", "secret payload")); err != nil {
			return err
		}
		return cause
	}); !errors.Is(err, cause) || outboxCount(t, f, "1=1") != 0 {
		t.Fatal("rollback published a job", err)
	}
	var id string
	job := NewJob("saved", "original payload")
	if err := f.db.WithTransaction(context.Background(), nil, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO business VALUES ('committed')"); err != nil {
			return err
		}
		var err error
		id, err = f.box.Stage(context.Background(), tx, job)
		job.Name, job.Payload = "changed", "changed"
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := openSQLDatabase(context.Background(), "sqlite", f.source)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	box, _ := createSQLiteJobOutboxWithClock(restarted, defaultOutboxOptions(), func() time.Time { return time.Unix(0, f.now.Load()) })
	read, err := box.Claim(context.Background())
	if err != nil || !read.Found || read.Lease.Id() != id || read.Lease.Attempt() != 1 || read.Lease.Job().Name != "saved" || read.Lease.Job().Payload != "original payload" {
		t.Fatal("committed job did not survive restart intact", err)
	}
	copy := read.Lease.Job()
	copy.Payload = "mutated"
	if read.Lease.Job().Payload != "original payload" {
		t.Fatal("lease exposed mutable stored job")
	}
	if err := box.Acknowledge(context.Background(), read.Lease); err != nil {
		t.Fatal(err)
	}
	pool, _ := restarted.Native()
	var count int
	if err := pool.QueryRow("SELECT COUNT(*) FROM business").Scan(&count); err != nil || count != 1 {
		t.Fatal("business write did not commit/rollback with its outbox row", err)
	}
}

func TestOutboxCapacityRetryAndCrashExhaustion(t *testing.T) {
	options := defaultOutboxOptions()
	options.Capacity, options.MaxAttempts, options.Lease, options.RetryDelay = 1, 3, time.Second, time.Second
	f := newOutboxFixture(t, options)
	options.Capacity = 100 // factory snapshot must retain capacity one
	id := stageOutbox(t, f, NewJob("work", "payload"))
	if err := f.db.WithTransaction(context.Background(), nil, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO business VALUES ('must-rollback')"); err != nil {
			return err
		}
		_, err := f.box.Stage(context.Background(), tx, NewJob("full", ""))
		return err
	}); !errors.Is(err, outboxFull()) {
		t.Fatal("capacity did not abort producer transaction", err)
	}
	one, err := f.box.Claim(context.Background())
	if err != nil || !one.Found {
		t.Fatal(err)
	}
	f.now.Add(int64(time.Second)) // exact expiry belongs to the next owner
	if err := f.box.Acknowledge(context.Background(), one.Lease); !errors.Is(err, outboxLeaseLost()) {
		t.Fatal("expired lease acknowledged", err)
	}
	two, err := f.box.Claim(context.Background())
	if err != nil || !two.Found || two.Lease.Id() != id || two.Lease.Attempt() != 2 || two.Lease.LeaseToken() == one.Lease.LeaseToken() {
		t.Fatal("crashed owner was not reclaimed with a fresh token", err)
	}
	if err := f.box.Retry(context.Background(), one.Lease); !errors.Is(err, outboxLeaseLost()) {
		t.Fatal("stale owner changed a newer lease", err)
	}
	if err := f.box.Retry(context.Background(), two.Lease); err != nil {
		t.Fatal(err)
	}
	if waiting, err := f.box.Claim(context.Background()); err != nil || waiting.Found {
		t.Fatal("retry delay ignored", err)
	}
	f.now.Add(int64(time.Second))
	three, err := f.box.Claim(context.Background())
	if err != nil || !three.Found || three.Lease.Attempt() != 3 {
		t.Fatal(err)
	}
	if err := f.box.Retry(context.Background(), three.Lease); err != nil || outboxCount(t, f, "state='failed' AND attempts=3 AND lease_token<>''") != 1 {
		t.Fatal("exhausted job not retained as failed", err)
	}
	f.now.Add(int64(time.Hour))
	if read, err := f.box.Claim(context.Background()); err != nil || read.Found {
		t.Fatal("exhausted job ran again", err)
	}
	if err := f.db.WithTransaction(context.Background(), nil, func(tx *sql.Tx) error {
		_, err := f.box.Stage(context.Background(), tx, NewJob("full", ""))
		return err
	}); !errors.Is(err, outboxFull()) {
		t.Fatal("failed jobs bypassed capacity", err)
	}
	lastOptions := defaultOutboxOptions()
	lastOptions.MaxAttempts, lastOptions.Lease = 1, time.Second
	last := newOutboxFixture(t, lastOptions)
	stageOutbox(t, last, NewJob("crash", ""))
	if read, err := last.box.Claim(context.Background()); err != nil || !read.Found {
		t.Fatal(err)
	}
	last.now.Add(int64(time.Second))
	if read, err := last.box.Claim(context.Background()); err != nil || read.Found || outboxCount(t, last, "state='failed'") != 1 {
		t.Fatal("final crashed claim was not exhausted", err)
	}
}

func TestOutboxConcurrentClaimAcrossConnections(t *testing.T) {
	f := newOutboxFixture(t, defaultOutboxOptions())
	id := stageOutbox(t, f, NewJob("concurrent", ""))
	otherDB, err := openSQLDatabase(context.Background(), "sqlite", f.source)
	if err != nil {
		t.Fatal(err)
	}
	defer otherDB.Close()
	other, _ := createSQLiteJobOutboxWithClock(otherDB, defaultOutboxOptions(), func() time.Time { return time.Unix(0, f.now.Load()) })
	var count atomic.Int32
	var group sync.WaitGroup
	for index := 0; index < 16; index++ {
		box := f.box
		if index%2 == 0 {
			box = other
		}
		group.Add(1)
		go func() {
			defer group.Done()
			read, err := box.Claim(context.Background())
			if err != nil {
				t.Error(err)
			} else if read.Found {
				count.Add(1)
				if read.Lease.Id() != id {
					t.Error("wrong claimed job")
				}
			}
		}()
	}
	group.Wait()
	if count.Load() != 1 {
		t.Fatal("multiple live owners", count.Load())
	}
}

func TestOutboxConcurrentProducerCapacityAcrossConnections(t *testing.T) {
	options := defaultOutboxOptions()
	options.Capacity = 2
	f := newOutboxFixture(t, options)
	otherDB, err := openSQLDatabase(context.Background(), "sqlite", f.source)
	if err != nil {
		t.Fatal(err)
	}
	defer otherDB.Close()
	other, _ := createSQLiteJobOutboxWithClock(otherDB, options, func() time.Time { return time.Unix(0, f.now.Load()) })
	var accepted atomic.Int32
	var full atomic.Int32
	var group sync.WaitGroup
	for index := 0; index < 8; index++ {
		db, box := f.db, f.box
		if index%2 == 0 {
			db, box = otherDB, other
		}
		group.Add(1)
		go func() {
			defer group.Done()
			err := db.WithTransaction(context.Background(), nil, func(tx *sql.Tx) error {
				if _, err := tx.Exec("INSERT INTO business VALUES (lower(hex(randomblob(16))))"); err != nil {
					return err
				}
				_, err := box.Stage(context.Background(), tx, NewJob("capacity", ""))
				return err
			})
			if err == nil {
				accepted.Add(1)
			} else if errors.Is(err, outboxFull()) {
				full.Add(1)
			} else {
				t.Error(err)
			}
		}()
	}
	group.Wait()
	pool, _ := f.db.Native()
	var business int
	if err := pool.QueryRow("SELECT COUNT(*) FROM business").Scan(&business); err != nil {
		t.Fatal(err)
	}
	if accepted.Load() != 2 || full.Load() != 6 || business != 2 || outboxCount(t, f, "1=1") != 2 {
		t.Fatal("concurrent producers exceeded capacity or partially committed", accepted.Load(), full.Load(), business)
	}
}

func TestOutboxDeliveryRetryCancellationAndDuplicate(t *testing.T) {
	options := defaultOutboxOptions()
	options.Lease, options.RetryDelay = time.Second, 0
	f := newOutboxFixture(t, options)
	id := stageOutbox(t, f, NewJob("deliver", "body"))
	cause := errors.New("destination unavailable")
	deliver := func(ctx context.Context, got string, job *Job) error {
		if got != id || job.Name != "deliver" || job.Payload != "body" {
			t.Error("delivery input changed")
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Error("delivery missing a lease deadline")
		}
		return cause
	}
	if _, err := f.box.DeliverOne(context.Background(), deliver); !errors.Is(err, cause) || outboxCount(t, f, "state='pending'") != 1 {
		t.Fatal("failed delivery was not retried", err)
	}
	pool, _ := f.db.Native()
	if _, err := pool.Exec("CREATE TRIGGER reject_ack BEFORE DELETE ON kranbelk_job_outbox BEGIN SELECT RAISE(ABORT,'ack unavailable'); END"); err != nil {
		t.Fatal(err)
	}
	invocations, effects := 0, 0
	seen := map[string]bool{}
	idempotent := func(_ context.Context, got string, _ *Job) error {
		invocations++
		if !seen[got] {
			seen[got] = true
			effects++
		}
		return nil
	}
	if _, err := f.box.DeliverOne(context.Background(), idempotent); err == nil || outboxCount(t, f, "state='leased'") != 1 {
		t.Fatal("ack failure falsely completed delivery", err)
	}
	if _, err := pool.Exec("DROP TRIGGER reject_ack"); err != nil {
		t.Fatal(err)
	}
	f.now.Add(int64(time.Second))
	if delivered, err := f.box.DeliverOne(context.Background(), idempotent); err != nil || !delivered || effects != 1 || invocations != 2 || outboxCount(t, f, "1=1") != 0 {
		t.Fatal("stable ID did not allow destination deduplication", err)
	}
	if delivered, err := f.box.DeliverOne(context.Background(), idempotent); err != nil || delivered {
		t.Fatal("empty outbox delivered a job", err)
	}
	stageOutbox(t, f, NewJob("cancel", ""))
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := f.box.DeliverOne(ctx, func(context.Context, string, *Job) error { cancel(); return cause }); !errors.Is(err, cause) || !errors.Is(err, context.Canceled) || outboxCount(t, f, "state='leased'") != 1 {
		t.Fatal("caller cancellation acknowledged or dropped work", err)
	}
	f.now.Add(int64(time.Second))
	if delivered, err := f.box.DeliverOne(context.Background(), func(context.Context, string, *Job) error { return nil }); err != nil || !delivered {
		t.Fatal("canceled work could not be reclaimed", err)
	}
}

func TestOutboxPanicDeadlineAndExpiredOwner(t *testing.T) {
	options := defaultOutboxOptions()
	options.Lease, options.RetryDelay = time.Second, 0
	f := newOutboxFixture(t, options)
	stageOutbox(t, f, NewJob("panic", ""))
	func() {
		defer func() {
			if recover() != "panic" {
				t.Error("handler panic was swallowed")
			}
		}()
		_, _ = f.box.DeliverOne(context.Background(), func(context.Context, string, *Job) error { panic("panic") })
	}()
	f.now.Add(int64(time.Second))
	if _, err := f.box.DeliverOne(context.Background(), func(ctx context.Context, _ string, _ *Job) error { <-ctx.Done(); return nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("late nil result acknowledged after deadline", err)
	}
	if _, err := f.box.DeliverOne(context.Background(), func(context.Context, string, *Job) error {
		f.now.Add(int64(time.Second))
		return errors.New("expired while executing")
	}); !errors.Is(err, outboxLeaseLost()) {
		t.Fatal("expired delivery reset another owner's state", err)
	}
}

func TestOutboxValidationCorruptionAndStorageErrors(t *testing.T) {
	f := newOutboxFixture(t, defaultOutboxOptions())
	for index := 0; index < 8; index++ {
		options := defaultOutboxOptions()
		db, clock := f.db, func() time.Time { return time.Now() }
		switch index {
		case 0:
			db = nil
		case 1:
			clock = nil
		case 2:
			options.Capacity = 0
		case 3:
			options.Capacity = 1000001
		case 4:
			options.Lease = 0
		case 5:
			options.Lease = time.Hour + 1
		case 6:
			options.MaxAttempts = 11
		case 7:
			options.RetryDelay = -1
		}
		if _, err := createSQLiteJobOutboxWithClock(db, options, clock); err == nil {
			t.Fatal("invalid outbox configuration accepted", index)
		}
	}
	if _, err := createSQLiteJobOutbox(f.db, defaultOutboxOptions()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.box.Claim(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := f.box.Claim(nil); err == nil {
		t.Fatal("nil context accepted")
	}
	if _, err := f.box.DeliverOne(context.Background(), nil); err == nil {
		t.Fatal("nil delivery accepted")
	}
	if err := f.box.Acknowledge(context.Background(), nil); err == nil {
		t.Fatal("nil lease accepted")
	}
	if err := f.box.Retry(context.Background(), NewOutboxLease("bad", NewJob("job", ""), "bad", 1, time.Now())); err == nil {
		t.Fatal("invalid lease accepted")
	}
	for _, job := range []*Job{nil, NewJob("bad/name", ""), NewJob(strings.Repeat("x", 129), ""), NewJob("valid", strings.Repeat("x", 65537))} {
		if err := f.db.WithTransaction(context.Background(), nil, func(tx *sql.Tx) error { _, err := f.box.Stage(context.Background(), tx, job); return err }); err == nil {
			t.Fatal("invalid job staged")
		}
	}
	if _, err := f.box.Stage(context.Background(), nil, NewJob("valid", "")); err == nil {
		t.Fatal("nil transaction accepted")
	}
	valid := NewOutboxLease(strings.Repeat("A", 26), NewJob("valid", ""), strings.Repeat("B", 26), 1, time.Now())
	if err := f.box.Acknowledge(ctx, valid); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := f.box.Retry(ctx, valid); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := f.box.Acknowledge(context.Background(), valid); !errors.Is(err, outboxLeaseLost()) {
		t.Fatal(err)
	}
	if err := f.box.Retry(context.Background(), valid); !errors.Is(err, outboxLeaseLost()) {
		t.Fatal(err)
	}
	id := stageOutbox(t, f, NewJob("valid", ""))
	pool, _ := f.db.Native()
	if _, err := pool.Exec("UPDATE kranbelk_job_outbox SET name='bad/name' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.box.Claim(context.Background()); err == nil || outboxCount(t, f, "state='pending'") != 1 {
		t.Fatal("corrupt claim was not rolled back", err)
	}
	if _, err := pool.Exec("UPDATE kranbelk_job_outbox SET name='valid',id='bad' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.box.Claim(context.Background()); err == nil {
		t.Fatal("invalid stored ID accepted")
	}
	if _, err := pool.Exec("UPDATE kranbelk_job_outbox SET id=? WHERE id='bad'", id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec("CREATE TRIGGER reject_claim BEFORE UPDATE ON kranbelk_job_outbox WHEN NEW.state='leased' BEGIN SELECT RAISE(ABORT,'claim unavailable'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.box.Claim(context.Background()); err == nil {
		t.Fatal("claim storage error lost")
	}
	if _, err := pool.Exec("DROP TABLE kranbelk_job_outbox"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.box.Claim(context.Background()); err == nil {
		t.Fatal("sweep storage error lost")
	}
	if err := f.box.Acknowledge(context.Background(), valid); err == nil {
		t.Fatal("ack storage error lost")
	}
	if err := f.box.Retry(context.Background(), valid); err == nil {
		t.Fatal("retry storage error lost")
	}
	if err := f.db.WithTransaction(context.Background(), nil, func(tx *sql.Tx) error {
		_, err := f.box.Stage(context.Background(), tx, NewJob("valid", ""))
		return err
	}); err == nil {
		t.Fatal("stage storage error lost")
	}
	for _, at := range []time.Time{time.Unix(-1, 0), time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)} {
		invalid, _ := createSQLiteJobOutboxWithClock(f.db, defaultOutboxOptions(), func() time.Time { return at })
		if _, err := invalid.Claim(context.Background()); err == nil {
			t.Fatal("invalid clock accepted")
		}
		if err := invalid.Acknowledge(context.Background(), valid); err == nil {
			t.Fatal("ack invalid clock accepted")
		}
		if err := invalid.Retry(context.Background(), valid); err == nil {
			t.Fatal("retry invalid clock accepted")
		}
		if err := f.db.WithTransaction(context.Background(), nil, func(tx *sql.Tx) error {
			_, err := invalid.Stage(context.Background(), tx, NewJob("valid", ""))
			return err
		}); err == nil {
			t.Fatal("stage invalid clock accepted")
		}
	}
	f.db.Close()
	if _, err := f.box.Claim(context.Background()); err == nil {
		t.Fatal("closed database accepted")
	}
	if err := f.box.Acknowledge(context.Background(), valid); err == nil {
		t.Fatal("closed ack database accepted")
	}
	if err := f.box.Retry(context.Background(), valid); err == nil {
		t.Fatal("closed retry database accepted")
	}
}

func TestOutboxClockJumpBeforeDeliveryAndCanceledProducer(t *testing.T) {
	for _, invalid := range []bool{false, true} {
		f := newOutboxFixture(t, defaultOutboxOptions())
		stageOutbox(t, f, NewJob("jump", ""))
		calls := 0
		box, _ := createSQLiteJobOutboxWithClock(f.db, defaultOutboxOptions(), func() time.Time {
			calls++
			if calls > 1 {
				if invalid {
					return time.Unix(-1, 0)
				}
				return time.Unix(0, f.now.Load()).Add(time.Minute)
			}
			return time.Unix(0, f.now.Load())
		})
		called := false
		if _, err := box.DeliverOne(context.Background(), func(context.Context, string, *Job) error { called = true; return nil }); err == nil || called {
			t.Fatal("invalid/expired lease clock reached the destination", err)
		}
	}
	f := newOutboxFixture(t, defaultOutboxOptions())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := f.db.WithTransaction(context.Background(), nil, func(tx *sql.Tx) error {
		_, err := f.box.Stage(ctx, tx, NewJob("canceled", ""))
		return err
	}); !errors.Is(err, context.Canceled) || outboxCount(t, f, "1=1") != 0 {
		t.Fatal("canceled producer persisted work", err)
	}
	if _, err := createSQLiteJobOutbox(nil, defaultOutboxOptions()); err == nil {
		t.Fatal("default-clock factory accepted a nil database")
	}
	if _, err := f.box.DeliverOne(ctx, func(context.Context, string, *Job) error { t.Error("canceled claim reached destination"); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal("claim failure lost its identity", err)
	}
}

func TestOutboxBackwardClockDoesNotExtendExecutionBudget(t *testing.T) {
	options := defaultOutboxOptions()
	options.Lease = time.Second
	f := newOutboxFixture(t, options)
	stageOutbox(t, f, NewJob("backward-clock", ""))
	calls := 0
	box, _ := createSQLiteJobOutboxWithClock(f.db, options, func() time.Time {
		calls++
		at := time.Unix(0, f.now.Load())
		if calls > 1 {
			return at.Add(-time.Hour)
		}
		return at
	})
	delivered, err := box.DeliverOne(context.Background(), func(ctx context.Context, _ string, _ *Job) error {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > time.Second {
			t.Error("backward clock extended the execution budget")
		}
		return nil
	})
	if err != nil || !delivered {
		t.Fatal(err)
	}
}

func TestDirectNotificationDeliveryFromOutbox(t *testing.T) {
	dispatcher := createNotificationDispatcher()
	defer dispatcher.Close()
	channel := createFakeNotificationChannel()
	defer channel.Close()
	if err := dispatcher.Register("test", channel.Adapter()); err != nil {
		t.Fatal(err)
	}
	for _, run := range []func() error{
		func() error { return deliverNotificationJob(nil, dispatcher, "") },
		func() error { return deliverNotificationJob(context.Background(), nil, "") },
		func() error {
			return deliverNotificationJob(context.Background(), dispatcher, strings.Repeat("x", 65537))
		},
	} {
		if err := run(); err == nil {
			t.Fatal("invalid direct delivery accepted")
		}
	}
	f := newOutboxFixture(t, defaultOutboxOptions())
	job, err := notificationDeliveryJob([]string{"test"}, NewNotification("operator@example.test", "changed", "synthetic body"))
	if err != nil {
		t.Fatal(err)
	}
	id := stageOutbox(t, f, job)
	delivered, err := f.box.DeliverOne(context.Background(), func(ctx context.Context, got string, saved *Job) error {
		if got != id || saved.Name != "kranbelk.notification.send" {
			t.Error("notification job identity lost")
		}
		return deliverNotificationJob(ctx, dispatcher, saved.Payload)
	})
	if err != nil || !delivered || len(channel.Notifications()) != 1 {
		t.Fatal("persisted notification was not dispatched", err)
	}
}

func TestOutboxRunPollingDrainCancellationAndFailure(t *testing.T) {
	f := newOutboxFixture(t, defaultOutboxOptions())
	for range 2 {
		stageOutbox(t, f, NewJob("run", ""))
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	var calls atomic.Int32
	go func() {
		finished <- f.box.Run(ctx, time.Minute, func(context.Context, string, *Job) error { calls.Add(1); return nil })
	}()
	deadline := time.After(5 * time.Second)
	for outboxCount(t, f, "1=1") != 0 {
		select {
		case <-deadline:
			t.Fatal("runner failed to drain")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-finished:
		if err != context.Canceled || calls.Load() != 2 {
			t.Fatal("idle polling did not stop cleanly", err, calls.Load())
		}
	case <-time.After(time.Second):
		t.Fatal("poll interval delayed cancellation")
	}
	for _, interval := range []time.Duration{0, time.Minute + 1} {
		if err := f.box.Run(context.Background(), interval, func(context.Context, string, *Job) error { return nil }); err == nil {
			t.Fatal("invalid polling interval accepted")
		}
	}
	if err := f.box.Run(context.Background(), time.Second, nil); err == nil {
		t.Fatal("nil runner accepted")
	}
	if err := f.box.Run(ctx, time.Second, func(context.Context, string, *Job) error { t.Error("canceled runner invoked handler"); return nil }); err != context.Canceled {
		t.Fatal("pre-canceled runner lost identity", err)
	}
	stageOutbox(t, f, NewJob("failed-run", ""))
	cause := errors.New("independent delivery failure")
	if err := f.box.Run(context.Background(), time.Millisecond, func(context.Context, string, *Job) error { return cause }); !errors.Is(err, cause) || outboxCount(t, f, "state='pending' AND attempts=1") != 1 {
		t.Fatal("runner swallowed failure or retried in a busy loop", err)
	}
}

func TestOutboxRunCancelsAfterEmptyPoll(t *testing.T) {
	f := newOutboxFixture(t, defaultOutboxOptions())
	pool, err := f.db.Native()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	polling := make(chan struct{})
	var firstPoll sync.Once
	clock := f.box.clock
	f.box.clock = func() time.Time {
		firstPoll.Do(func() { close(polling) })
		return clock()
	}
	finished := make(chan error, 1)
	go func() {
		finished <- f.box.Run(ctx, time.Minute, func(context.Context, string, *Job) error {
			return errors.New("empty outbox invoked delivery")
		})
	}()
	select {
	case <-polling:
	case err := <-finished:
		t.Fatalf("runner stopped before polling: %v", err)
	case <-ctx.Done():
		t.Fatal("runner did not poll")
	}
	// Wait for the empty claim transaction to finish before interrupting the interval.
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for pool.Stats().InUse != 0 {
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("empty poll did not release its SQL connection")
		}
	}
	cancel()
	select {
	case err := <-finished:
		if err != context.Canceled {
			t.Fatalf("idle runner returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("idle runner did not stop after cancellation")
	}
}

func TestOutboxPureCancellationPreservesErrorIdentity(t *testing.T) {
	for _, returnError := range []bool{false, true} {
		f := newOutboxFixture(t, defaultOutboxOptions())
		stageOutbox(t, f, NewJob("cancel", ""))
		ctx, cancel := context.WithCancel(context.Background())
		_, err := f.box.DeliverOne(ctx, func(context.Context, string, *Job) error {
			cancel()
			if returnError {
				return ctx.Err()
			}
			return nil
		})
		cancel()
		if err != context.Canceled || outboxCount(t, f, "state='leased'") != 1 {
			t.Fatal("pure shutdown cancellation wrapped or acknowledged work", err)
		}
	}
}

func TestOutboxCanceledAfterClaimDoesNotStartDelivery(t *testing.T) {
	f := newOutboxFixture(t, defaultOutboxOptions())
	stageOutbox(t, f, NewJob("canceled-before-delivery", ""))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	box, _ := createSQLiteJobOutboxWithClock(f.db, defaultOutboxOptions(), func() time.Time {
		calls++
		if calls == 2 {
			cancel() // Claim committed; execution has not started yet.
		}
		return time.Unix(0, f.now.Load())
	})
	called := false
	_, err := box.DeliverOne(ctx, func(context.Context, string, *Job) error { called = true; return nil })
	if err != context.Canceled || called || outboxCount(t, f, "state='leased'") != 1 {
		t.Fatal("stopped worker began or acknowledged new execution", err)
	}
}

func failOutbox(t *testing.T, f outboxFixture) *OutboxLease {
	t.Helper()
	read, err := f.box.Claim(context.Background())
	if err != nil || !read.Found {
		t.Fatal("claim", err)
	}
	if err := f.box.Retry(context.Background(), read.Lease); err != nil {
		t.Fatal(err)
	}
	return read.Lease
}

func TestOutboxFailedInspectionAndFencedRequeue(t *testing.T) {
	ctx := context.Background()
	options := defaultOutboxOptions()
	options.MaxAttempts = 1
	options.RetryDelay = time.Minute
	f := newOutboxFixture(t, options)
	id := stageOutbox(t, f, NewJob("saved", "private message"))
	oldLease := failOutbox(t, f)
	failures, err := f.box.Failed(ctx, "", 1)
	if err != nil || len(failures) != 1 {
		t.Fatal("failed metadata", err)
	}
	entry := failures[0]
	if entry.Id() != id || entry.Name() != "saved" || entry.Attempts() != 1 || entry.MaxAttempts() != 1 || entry.Created().UnixNano() != f.now.Load() || entry.Receipt() == "" || entry.Receipt() == oldLease.LeaseToken() {
		t.Fatal("wrong failure metadata", entry)
	}
	if page, err := f.box.Failed(ctx, id, 100); err != nil || len(page) != 0 {
		t.Fatal("exclusive cursor", err)
	}
	if outboxCount(t, f, "state='failed' AND attempts=1") != 1 {
		t.Fatal("inspection mutated job")
	}
	// Two operators replaying the same generation must not reset a live job twice.
	var success, stale atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := f.box.RequeueFailed(ctx, id, entry.Receipt())
			if err == nil {
				success.Add(1)
			} else if errors.Is(err, outboxFailureChanged()) {
				stale.Add(1)
			} else {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if success.Load() != 1 || stale.Load() != 1 {
		t.Fatal("requeue race", success.Load(), stale.Load())
	}
	if err := f.box.Acknowledge(ctx, oldLease); !errors.Is(err, outboxLeaseLost()) {
		t.Fatal("old lease acknowledged replay", err)
	}
	if err := f.box.Retry(ctx, oldLease); !errors.Is(err, outboxLeaseLost()) {
		t.Fatal("old lease retried replay", err)
	}
	pool, _ := f.db.Native()
	var payload string
	var created, available, delay int64
	var attempts, maximum int
	if err := pool.QueryRow("SELECT payload,created_ns,available_ns,attempts,max_attempts,retry_ns FROM kranbelk_job_outbox WHERE id=?", id).Scan(&payload, &created, &available, &attempts, &maximum, &delay); err != nil || payload != "private message" || created != entry.Created().UnixNano() || available != f.now.Load() || attempts != 0 || maximum != 1 || delay != int64(time.Minute) {
		t.Fatal("requeue changed stored contract", err)
	}
	next, err := f.box.Claim(ctx)
	if err != nil || !next.Found || next.Lease.Id() != id || next.Lease.Attempt() != 1 {
		t.Fatal("replay not immediately ready", err)
	}
	if err := f.box.RequeueFailed(ctx, id, entry.Receipt()); !errors.Is(err, outboxFailureChanged()) {
		t.Fatal("admin reset active lease", err)
	}
	if err := f.box.Acknowledge(ctx, oldLease); !errors.Is(err, outboxLeaseLost()) {
		t.Fatal("old lease affected next owner", err)
	}
	if err := f.box.Retry(ctx, next.Lease); err != nil {
		t.Fatal(err)
	}
	// Fake time has not moved: the generation must still change.
	nextFailures, err := f.box.Failed(ctx, "", 20)
	if err != nil || len(nextFailures) != 1 || nextFailures[0].Receipt() == entry.Receipt() || nextFailures[0].Receipt() == next.Lease.LeaseToken() {
		t.Fatal("failure receipt reused", err)
	}
	if err := f.box.RequeueFailed(ctx, id, entry.Receipt()); !errors.Is(err, outboxFailureChanged()) {
		t.Fatal("stale generation replayed", err)
	}
	if err := f.box.RequeueFailed(ctx, id, nextFailures[0].Receipt()); err != nil {
		t.Fatal(err)
	}
	if delivered, err := f.box.DeliverOne(ctx, func(_ context.Context, got string, job *Job) error {
		if got != id || job.Payload != "private message" {
			t.Error("replay identity changed")
		}
		return nil
	}); err != nil || !delivered {
		t.Fatal("replay delivery", err)
	}
	if err := f.box.RequeueFailed(ctx, id, nextFailures[0].Receipt()); !errors.Is(err, outboxFailureChanged()) {
		t.Fatal("completed job resurrected", err)
	}
}

func TestOutboxFailedPagesLegacyAndCrashGeneration(t *testing.T) {
	ctx := context.Background()
	options := defaultOutboxOptions()
	options.MaxAttempts = 1
	f := newOutboxFixture(t, options)
	for i := 0; i < 3; i++ {
		stageOutbox(t, f, NewJob("page", "secret"))
		failOutbox(t, f)
	}
	all, err := f.box.Failed(ctx, "", 100)
	if err != nil || len(all) != 3 {
		t.Fatal(err)
	}
	cursor := ""
	for _, want := range all {
		page, err := f.box.Failed(ctx, cursor, 1)
		if err != nil || len(page) != 1 || page[0].Id() != want.Id() || want.Id() <= cursor {
			t.Fatal("page order", err)
		}
		cursor = want.Id()
	}
	pool, _ := f.db.Native()
	id := all[0].Id()
	if _, err := pool.Exec("UPDATE kranbelk_job_outbox SET lease_token='' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	legacy, err := f.box.Failed(ctx, "", 1)
	if err != nil || len(legacy) != 1 || legacy[0].Receipt() != "legacy" {
		t.Fatal("legacy inspection", err)
	}
	if err := f.box.RequeueFailed(ctx, id, "legacy"); err != nil {
		t.Fatal(err)
	}
	read, err := f.box.Claim(ctx)
	if err != nil || !read.Found || read.Lease.Id() != id {
		t.Fatal(err)
	}
	f.now.Add(int64(options.Lease))
	// Inspection does not perform a claim sweep, even for an exhausted lease.
	before, err := f.box.Failed(ctx, "", 100)
	if err != nil || len(before) != 2 {
		t.Fatal("inspection swept active rows", err)
	}
	if empty, err := f.box.Claim(ctx); err != nil || empty.Found {
		t.Fatal("exhausted claim delivered again", err)
	}
	after, err := f.box.Failed(ctx, "", 1)
	if err != nil || len(after) != 1 || after[0].Receipt() == "legacy" || after[0].Receipt() == read.Lease.LeaseToken() {
		t.Fatal("crash did not create independent generation", err)
	}
	if err := f.box.RequeueFailed(ctx, id, "legacy"); !errors.Is(err, outboxFailureChanged()) {
		t.Fatal("legacy replay crossed generation", err)
	}
	if err := f.box.RequeueFailed(ctx, id, after[0].Receipt()); err != nil {
		t.Fatal(err)
	}
}

func TestOutboxFailedValidationAndStorage(t *testing.T) {
	ctx := context.Background()
	options := defaultOutboxOptions()
	options.MaxAttempts = 1
	f := newOutboxFixture(t, options)
	id := stageOutbox(t, f, NewJob("metadata", "body"))
	valid := strings.Repeat("A", 26)
	for _, limit := range []int{0, 101} {
		if _, err := f.box.Failed(ctx, "", limit); err == nil {
			t.Fatal("invalid limit")
		}
	}
	if _, err := f.box.Failed(ctx, "bad", 20); err == nil {
		t.Fatal("invalid cursor")
	}
	for _, pair := range [][2]string{{"bad", valid}, {id, "bad"}} {
		if err := f.box.RequeueFailed(ctx, pair[0], pair[1]); err == nil {
			t.Fatal("invalid replay reference")
		}
	}
	if err := f.box.RequeueFailed(ctx, id, valid); !errors.Is(err, outboxFailureChanged()) {
		t.Fatal("pending job replayed", err)
	}
	if err := f.box.RequeueFailed(ctx, valid, valid); !errors.Is(err, outboxFailureChanged()) {
		t.Fatal("unknown job replayed", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, contextValue := range []context.Context{nil, canceled} {
		if _, err := f.box.Failed(contextValue, "", 20); err == nil {
			t.Fatal("invalid context listed")
		}
		if err := f.box.RequeueFailed(contextValue, id, valid); err == nil {
			t.Fatal("invalid context replayed")
		}
	}
	failOutbox(t, f)
	pool, _ := f.db.Native()
	// Reject malformed stored metadata without returning a partial page.
	for _, change := range []string{"id='bad'", "name='bad/name'", "name='" + strings.Repeat("x", 129) + "'", "attempts=0", "created_ns=-1", "lease_token='bad'", "created_ns='invalid'"} {
		tx, err := pool.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec("UPDATE kranbelk_job_outbox SET " + change); err != nil {
			t.Fatal(err)
		}
		// A separate reader cannot see uncommitted SQLite writes; commit then restore.
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if values, err := f.box.Failed(ctx, "", 20); err == nil || len(values) != 0 {
			t.Fatal("corrupt metadata returned", change, err)
		}
		if _, err := pool.Exec("UPDATE kranbelk_job_outbox SET id=?,name='metadata',attempts=1,created_ns=?,lease_token=?", id, f.now.Load(), valid); err != nil {
			t.Fatal(err)
		}
	}
	badClock, _ := createSQLiteJobOutboxWithClock(f.db, options, func() time.Time { return time.Unix(-1, 0) })
	if err := badClock.RequeueFailed(ctx, id, valid); err == nil {
		t.Fatal("invalid clock replayed")
	}
	if _, err := pool.Exec("DROP TABLE kranbelk_job_outbox"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.box.Failed(ctx, "", 20); err == nil {
		t.Fatal("missing table listed")
	}
	if err := f.box.RequeueFailed(ctx, id, valid); err == nil {
		t.Fatal("missing table replayed")
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.box.Failed(ctx, "", 20); err == nil {
		t.Fatal("closed store listed")
	}
	if err := f.box.RequeueFailed(ctx, id, valid); err == nil {
		t.Fatal("closed store replayed")
	}
}

func TestOutboxRejectedInputDoesNotClaimOrChangeOwnership(t *testing.T) {
	f := newOutboxFixture(t, defaultOutboxOptions())
	lease := claimedOutbox(t, f)
	stageOutbox(t, f, NewJob("pending", "private payload"))
	var clockCalls atomic.Int64
	box, err := createSQLiteJobOutboxWithClock(f.db, defaultOutboxOptions(), func() time.Time {
		clockCalls.Add(1)
		return time.Unix(0, f.now.Load())
	})
	if err != nil {
		t.Fatal(err)
	}
	// A claim here would expire/reclaim the existing owner and consume a retry.
	f.now.Store(lease.Expires().UnixNano())
	for _, invalid := range []*OutboxLease{nil, NewOutboxLease("bad", nil, "bad", 1, time.Time{})} {
		if err := box.Acknowledge(context.Background(), invalid); err == nil {
			t.Fatal("invalid completion accepted")
		}
		if err := box.Retry(context.Background(), invalid); err == nil {
			t.Fatal("invalid retry accepted")
		}
		if _, err := box.Renew(context.Background(), invalid); err == nil {
			t.Fatal("invalid renewal accepted")
		}
	}
	if _, err := box.DeliverOne(context.Background(), nil); err == nil {
		t.Fatal("missing delivery accepted")
	}
	if err := box.Run(context.Background(), time.Second, nil); err == nil {
		t.Fatal("missing runner accepted")
	}
	if err := box.Run(context.Background(), 0, func(context.Context, string, *Job) error {
		t.Fatal("invalid polling configuration invoked delivery")
		return nil
	}); err == nil {
		t.Fatal("invalid polling interval accepted")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := box.Acknowledge(canceled, nil); err != context.Canceled {
		t.Fatal("cancellation did not precede lease validation", err)
	}
	if err := box.Retry(canceled, nil); err != context.Canceled {
		t.Fatal("retry lost cancellation identity", err)
	}
	if _, err := box.Renew(canceled, nil); err != context.Canceled {
		t.Fatal("renewal lost cancellation identity", err)
	}
	if clockCalls.Load() != 0 {
		t.Fatal("rejected input sampled clock", clockCalls.Load())
	}
	if outboxCount(t, f, "state='pending' AND attempts=0 AND lease_token='' AND lease_until_ns=0") != 1 || outboxCount(t, f, "state='leased' AND attempts=1") != 1 {
		t.Fatal("rejected input changed pending or leased jobs")
	}
	pool, _ := f.db.Native()
	var token string
	var until int64
	if err := pool.QueryRow("SELECT lease_token,lease_until_ns FROM kranbelk_job_outbox WHERE id=?", lease.Id()).Scan(&token, &until); err != nil || token != lease.LeaseToken() || until != lease.Expires().UnixNano() {
		t.Fatal("rejected input changed ownership", err)
	}
}
