package kranbelk

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func claimedOutbox(t *testing.T, f outboxFixture) *OutboxLease {
	t.Helper()
	stageOutbox(t, f, NewJob("long.work", "original"))
	read, err := f.box.Claim(context.Background())
	if err != nil || !read.Found {
		t.Fatal("claim", read, err)
	}
	return read.Lease
}

func outboxPeer(t *testing.T, f outboxFixture, options OutboxOptions) *SQLiteJobOutbox {
	t.Helper()
	db, err := openSQLDatabase(context.Background(), "sqlite", f.source)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	box, err := createSQLiteJobOutboxWithClock(db, options, func() time.Time { return time.Unix(0, f.now.Load()) })
	if err != nil {
		t.Fatal(err)
	}
	return box
}

func TestOutboxRenewPreservesOwnerBudgetAndPersistedJob(t *testing.T) {
	options := defaultOutboxOptions()
	options.Lease = 2 * time.Second
	f := newOutboxFixture(t, options)
	lease := claimedOutbox(t, f)
	ctx := context.Background()
	f.now.Add(int64(time.Second))
	// Only the persisted ID/token authorize renewal; caller metadata is not trusted.
	input := NewOutboxLease(lease.Id(), nil, lease.LeaseToken(), 99, time.Time{})
	renewed, err := f.box.Renew(ctx, input)
	if err != nil || renewed == nil {
		t.Fatal(err)
	}
	if renewed.Id() != lease.Id() || renewed.LeaseToken() != lease.LeaseToken() || renewed.Attempt() != 1 || renewed.Job().Name != "long.work" || renewed.Job().Payload != "original" || renewed.Expires().UnixNano() != f.now.Load()+int64(options.Lease) {
		t.Fatal("renewal changed ownership, budget or job", renewed)
	}
	if lease.Expires().Equal(renewed.Expires()) {
		t.Fatal("original snapshot mutated or lease not extended")
	}
	copy := renewed.Job()
	copy.Payload = "mutated"
	if renewed.Job().Payload != "original" {
		t.Fatal("renewed lease exposed mutable job")
	}
	peer := outboxPeer(t, f, options)
	// Repeated early renewals are idempotent, rather than adding another interval.
	again, err := peer.Renew(ctx, lease)
	if err != nil || !again.Expires().Equal(renewed.Expires()) {
		t.Fatal("renewal accumulated intervals", err)
	}
	f.now.Add(int64(-time.Second))
	short := options
	short.Lease = time.Second
	backward, err := outboxPeer(t, f, short).Renew(ctx, lease)
	if err != nil || !backward.Expires().Equal(renewed.Expires()) {
		t.Fatal("backward clock or shorter policy shortened lease", err)
	}
	f.now.Store(lease.Expires().UnixNano())
	read, err := peer.Claim(ctx)
	if err != nil || read.Found {
		t.Fatal("renewed row reclaimed at old deadline", err)
	}
	// A prior snapshot from this same claim still carries the current owner's token.
	if err := peer.Acknowledge(ctx, lease); err != nil {
		t.Fatal(err)
	}
	if _, err := f.box.Renew(ctx, renewed); !errors.Is(err, outboxLeaseLost()) {
		t.Fatal("completed job renewed", err)
	}
}

func TestOutboxRenewExpiryReclaimRetryAndFinalAttempt(t *testing.T) {
	options := defaultOutboxOptions()
	options.Lease = time.Second
	options.RetryDelay = 0
	options.MaxAttempts = 2
	f := newOutboxFixture(t, options)
	lease := claimedOutbox(t, f)
	f.now.Store(lease.Expires().UnixNano())
	if _, err := f.box.Renew(context.Background(), lease); !errors.Is(err, outboxLeaseLost()) {
		t.Fatal("exactly expired owner renewed", err)
	}
	peer := outboxPeer(t, f, options)
	read, err := peer.Claim(context.Background())
	if err != nil || !read.Found || read.Lease.Attempt() != 2 {
		t.Fatal("expired job not reclaimed", err)
	}
	if _, err := f.box.Renew(context.Background(), lease); !errors.Is(err, outboxLeaseLost()) {
		t.Fatal("stale owner renewed another claim", err)
	}
	f.now.Add(int64(time.Second / 2))
	last, err := peer.Renew(context.Background(), read.Lease)
	if err != nil || last.Attempt() != 2 {
		t.Fatal("final attempt cannot renew", err)
	}
	if err := peer.Retry(context.Background(), last); err != nil {
		t.Fatal(err)
	}
	if _, err := peer.Renew(context.Background(), last); !errors.Is(err, outboxLeaseLost()) {
		t.Fatal("failed row renewed", err)
	}
	if outboxCount(t, f, "state='failed' AND attempts=2") != 1 {
		t.Fatal("renewal reset attempt budget")
	}
	// A retry releases ownership even while the original deadline is in the future.
	fresh := newOutboxFixture(t, options)
	active := claimedOutbox(t, fresh)
	if err := fresh.box.Retry(context.Background(), active); err != nil {
		t.Fatal(err)
	}
	if _, err := fresh.box.Renew(context.Background(), active); !errors.Is(err, outboxLeaseLost()) {
		t.Fatal("pending row renewed", err)
	}
}

func TestOutboxRenewAcrossConcurrentConnections(t *testing.T) {
	for _, journal := range []string{"DELETE", "WAL"} {
		t.Run(journal, func(t *testing.T) {
			options := defaultOutboxOptions()
			options.Lease = 2 * time.Second
			f := newOutboxFixture(t, options)
			pool, _ := f.db.Native()
			if _, err := pool.Exec("PRAGMA journal_mode=" + journal); err != nil {
				t.Fatal(err)
			}
			lease := claimedOutbox(t, f)
			peer := outboxPeer(t, f, options)
			f.now.Add(int64(time.Second))
			var workers sync.WaitGroup
			for i := 0; i < 32; i++ {
				workers.Add(1)
				go func(i int) {
					defer workers.Done()
					box := f.box
					if i%2 != 0 {
						box = peer
					}
					renewed, err := box.Renew(context.Background(), lease)
					if err != nil {
						t.Error(err)
						return
					}
					if renewed.Expires().UnixNano() != f.now.Load()+int64(options.Lease) || renewed.Attempt() != 1 || renewed.LeaseToken() != lease.LeaseToken() {
						t.Error("concurrent renewal changed claim")
					}
				}(i)
			}
			workers.Wait()
			if outboxCount(t, f, "state='leased' AND attempts=1") != 1 {
				t.Fatal("renewal changed job count")
			}
			// Completion races are serialized against renewal; a loser must report lost ownership.
			workers.Add(2)
			go func() {
				defer workers.Done()
				if err := peer.Acknowledge(context.Background(), lease); err != nil {
					t.Error(err)
				}
			}()
			go func() {
				defer workers.Done()
				_, err := f.box.Renew(context.Background(), lease)
				if err != nil && !errors.Is(err, outboxLeaseLost()) {
					t.Error(err)
				}
			}()
			workers.Wait()
			if outboxCount(t, f, "1=1") != 0 {
				t.Fatal("renewal resurrected acknowledged job")
			}
		})
	}
}

func TestOutboxOwnershipTimeAfterWriterWait(t *testing.T) {
	for _, operation := range []string{"claim", "acknowledge", "retry", "renew"} {
		for _, canceled := range []bool{false, true} {
			t.Run(operation+map[bool]string{false: "/expired", true: "/canceled"}[canceled], func(t *testing.T) {
				options := defaultOutboxOptions()
				options.Lease = time.Second
				options.RetryDelay = 0
				f := newOutboxFixture(t, options)
				lease := claimedOutbox(t, f)
				pool, _ := f.db.Native()
				hold, err := pool.Begin()
				if err != nil {
					t.Fatal(err)
				}
				defer hold.Rollback()
				if _, err := hold.Exec("UPDATE kranbelk_job_outbox SET lease_until_ns=lease_until_ns"); err != nil {
					t.Fatal(err)
				}
				sampled := make(chan struct{}, 1)
				box, _ := createSQLiteJobOutboxWithClock(f.db, options, func() time.Time { sampled <- struct{}{}; return time.Unix(0, f.now.Load()) })
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				type result struct {
					lease *OutboxLease
					err   error
				}
				done := make(chan result, 1)
				go func() {
					var next *OutboxLease
					var failure error
					switch operation {
					case "claim":
						read, err := box.Claim(ctx)
						failure = err
						if err == nil {
							if !read.Found {
								failure = errors.New("claim used stale ownership time")
							} else {
								next = read.Lease
							}
						}
					case "acknowledge":
						failure = box.Acknowledge(ctx, lease)
					case "retry":
						failure = box.Retry(ctx, lease)
					case "renew":
						next, failure = box.Renew(ctx, lease)
					}
					done <- result{next, failure}
				}()
				select {
				case <-sampled:
					t.Fatal("ownership clock read before writer lock")
				case <-time.After(30 * time.Millisecond):
				}
				f.now.Store(lease.Expires().UnixNano())
				if canceled {
					cancel()
				}
				if err := hold.Rollback(); err != nil {
					t.Fatal(err)
				}
				select {
				case actual := <-done:
					if canceled {
						if !errors.Is(actual.err, context.Canceled) {
							t.Fatal("cancellation lost", actual.err)
						}
					} else if operation == "claim" {
						if actual.err != nil || actual.lease == nil || actual.lease.Attempt() != 2 || actual.lease.Expires().UnixNano() != f.now.Load()+int64(options.Lease) {
							t.Fatal("fresh claim did not receive its lease interval", actual.lease, actual.err)
						}
					} else if !errors.Is(actual.err, outboxLeaseLost()) {
						t.Fatal("expired waiter mutated lease", actual.err)
					}
				case <-time.After(10 * time.Second):
					t.Fatal("ownership waiter did not stop")
				}
				if canceled || operation != "claim" {
					var until int64
					var attempt int
					if err := pool.QueryRow("SELECT lease_until_ns,attempts FROM kranbelk_job_outbox WHERE id=?", lease.Id()).Scan(&until, &attempt); err != nil || until != lease.Expires().UnixNano() || attempt != 1 {
						t.Fatal("failed waiter changed claim", until, attempt, err)
					}
				}
			})
		}
	}
}

func TestOutboxRenewValidationStorageAndRollback(t *testing.T) {
	f := newOutboxFixture(t, defaultOutboxOptions())
	lease := claimedOutbox(t, f)
	ctx := context.Background()
	for _, bad := range []*OutboxLease{nil, NewOutboxLease("bad", nil, "bad", 1, time.Now())} {
		if _, err := f.box.Renew(ctx, bad); err == nil {
			t.Fatal("invalid lease accepted")
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.box.Renew(nil, lease); err == nil {
		t.Fatal("nil context accepted")
	}
	if _, err := f.box.Renew(canceled, lease); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, at := range []time.Time{time.Unix(-1, 0), time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)} {
		box, _ := createSQLiteJobOutboxWithClock(f.db, defaultOutboxOptions(), func() time.Time { return at })
		if _, err := box.Renew(ctx, lease); err == nil {
			t.Fatal("invalid clock accepted")
		}
	}
	pool, _ := f.db.Native()
	pool.SetMaxOpenConns(1)
	f.now.Add(int64(time.Second))
	for _, behavior := range []string{"ABORT,'renew unavailable'", "IGNORE"} {
		if _, err := pool.Exec("CREATE TRIGGER reject_renew BEFORE UPDATE ON kranbelk_job_outbox BEGIN SELECT RAISE(" + behavior + "); END"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.box.Renew(ctx, lease); err == nil {
			t.Fatal("failed/suppressed renewal succeeded")
		}
		if _, err := pool.Exec("DROP TRIGGER reject_renew"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec("PRAGMA ignore_check_constraints=ON"); err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"name='bad/name'", "payload='" + strings.Repeat("x", 65537) + "'", "attempts=0", "attempts=11", "attempts='bad'"} {
		if _, err := pool.Exec("UPDATE kranbelk_job_outbox SET " + change); err != nil {
			t.Fatal(err)
		}
		if _, err := f.box.Renew(ctx, lease); err == nil {
			t.Fatal("corrupt renewal accepted", change)
		}
		var until int64
		if err := pool.QueryRow("SELECT lease_until_ns FROM kranbelk_job_outbox").Scan(&until); err != nil || until != lease.Expires().UnixNano() {
			t.Fatal("bad renewal was not rolled back", until, err)
		}
		if _, err := pool.Exec("UPDATE kranbelk_job_outbox SET name='long.work',payload='original',attempts=1"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec("DROP TABLE kranbelk_job_outbox"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.box.Renew(ctx, lease); err == nil {
		t.Fatal("missing schema accepted")
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.box.Renew(ctx, lease); err == nil {
		t.Fatal("closed database accepted")
	}
}

func TestOutboxLeaseSnapshotsConstructorInputAndAllowsOwnerOnlyReceipt(t *testing.T) {
	job := NewJob("saved", "private original")
	lease := NewOutboxLease("id", job, "token", 1, time.Now())
	job.Name, job.Payload = "changed", "changed"
	copy := lease.Job()
	if copy == nil || copy.Name != "saved" || copy.Payload != "private original" {
		t.Fatal("constructor input aliases stored job")
	}
	copy.Payload = "changed again"
	if lease.Job().Payload != "private original" {
		t.Fatal("accessor exposes stored job")
	}
	ownerOnly := NewOutboxLease("id", nil, "token", 1, time.Now())
	if ownerOnly.Job() != nil {
		t.Fatal("owner-only receipt manufactured a job")
	}
}
