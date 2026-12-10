package kranbelk

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const sqliteQuotaSecret = "SQLite quota test key; at least 32 bytes"

type sqliteQuotaFixture struct {
	db       *SQLDatabase
	store    *SQLiteRateLimitStore
	now      *atomic.Int64
	source   string
	capacity int
}

func newSQLiteQuota(t *testing.T, capacity int) sqliteQuotaFixture {
	t.Helper()
	source := filepath.Join(t.TempDir(), "quota.db") + "?_pragma=busy_timeout(5000)"
	db, err := openSQLDatabase(context.Background(), "sqlite", source)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, statement := range sqliteRateLimitSchema() {
		pool, _ := db.Native()
		if _, err := pool.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	clock := &atomic.Int64{}
	clock.Store(time.Unix(1000, 0).UnixNano())
	store, err := createSQLiteRateLimitStoreWithClock(db, capacity, sqliteQuotaSecret, func() time.Time { return time.Unix(0, clock.Load()) })
	if err != nil {
		t.Fatal(err)
	}
	return sqliteQuotaFixture{db, store, clock, source, capacity}
}
func quotaPool(t *testing.T, f sqliteQuotaFixture) *sql.DB {
	t.Helper()
	pool, err := f.db.Native()
	if err != nil {
		t.Fatal(err)
	}
	return pool
}
func quotaSQL(t *testing.T, f sqliteQuotaFixture, statement string, args ...any) {
	t.Helper()
	if _, err := quotaPool(t, f).Exec(statement, args...); err != nil {
		t.Fatal(err)
	}
}
func quotaDecision(t *testing.T, s *SQLiteRateLimitStore, o RateLimitOptions, key string, allowed bool, wait time.Duration) {
	t.Helper()
	value, err := s.Consume(context.Background(), o, key)
	if err != nil || value == nil || value.Allowed() != allowed || value.RetryAfter() != wait {
		t.Fatalf("consume: decision=%v err=%v, want %t/%s", value, err, allowed, wait)
	}
}
func quotaCounts(t *testing.T, f sqliteQuotaFixture) (int, int) {
	t.Helper()
	var rows, count int
	if err := quotaPool(t, f).QueryRow("SELECT COUNT(*),COALESCE(SUM(count),0) FROM kranbelk_rate_limit_buckets").Scan(&rows, &count); err != nil {
		t.Fatal(err)
	}
	return rows, count
}
func reopenQuota(t *testing.T, f sqliteQuotaFixture) *SQLiteRateLimitStore {
	t.Helper()
	db, err := openSQLDatabase(context.Background(), "sqlite", f.source)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store, err := createSQLiteRateLimitStoreWithClock(db, f.capacity, sqliteQuotaSecret, func() time.Time { return time.Unix(0, f.now.Load()) })
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestSQLiteQuotaWindowPolicyCapacityAndRestart(t *testing.T) {
	f := newSQLiteQuota(t, 2)
	ctx := context.Background()
	o := RateLimitOptions{Namespace: "api/read", Limit: 2, Window: time.Second}
	quotaDecision(t, f.store, o, "alice", true, 0)
	other := reopenQuota(t, f)
	quotaDecision(t, other, o, "alice", true, 0)
	quotaDecision(t, f.store, o, "alice", false, time.Second)
	f.now.Add(1)
	quotaDecision(t, other, o, "alice", false, time.Second-1)
	for _, changed := range []RateLimitOptions{{Namespace: o.Namespace, Limit: 3, Window: o.Window}, {Namespace: o.Namespace, Limit: o.Limit, Window: 2 * time.Second}} {
		if _, err := other.Consume(ctx, changed, "alice"); err == nil || !strings.Contains(err.Error(), "policy conflicts") {
			t.Fatal("active policy replaced", err)
		}
	}
	quotaDecision(t, f.store, o, "bob", true, 0)
	if _, err := other.Consume(ctx, o, "carol"); err == nil || !strings.Contains(err.Error(), "capacity") {
		t.Fatal("live identity evicted", err)
	}
	if rows, count := quotaCounts(t, f); rows != 2 || count != 3 {
		t.Fatal("refusal changed buckets", rows, count)
	}
	// Expiry is anchored to admission, and denied requests do not extend it.
	f.now.Add(int64(time.Second) - 1)
	changed := o
	changed.Limit = 1
	changed.Window = time.Nanosecond
	quotaDecision(t, other, changed, "alice", true, 0)
	if rows, count := quotaCounts(t, f); rows != 2 || count != 2 {
		t.Fatal("wrong exact-boundary cleanup", rows, count)
	}
	f.now.Add(1)
	quotaDecision(t, f.store, changed, "carol", true, 0)
	// Expired identities from every namespace free capacity, without refunding a live key.
	another := o
	another.Namespace = "other"
	quotaDecision(t, other, another, "bob", true, 0)
	if rows, _ := quotaCounts(t, f); rows != 2 {
		t.Fatal("capacity not global", rows)
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	quotaDecision(t, other, another, "bob", true, 0)
	quotaDecision(t, reopenQuota(t, f), another, "bob", false, time.Second)
}

func TestSQLiteQuotaAtomicAcrossPoolsAndCapacityRace(t *testing.T) {
	for _, mode := range []string{"DELETE", "WAL"} {
		t.Run(mode, func(t *testing.T) {
			f := newSQLiteQuota(t, 3)
			quotaSQL(t, f, "PRAGMA journal_mode="+mode)
			other := reopenQuota(t, f)
			quotaPool(t, f).SetMaxOpenConns(4)
			o := RateLimitOptions{Namespace: "shared", Limit: 7, Window: time.Minute}
			var allowed, denied atomic.Int32
			var wg sync.WaitGroup
			for i := 0; i < 64; i++ {
				wg.Add(1)
				go func(index int) {
					defer wg.Done()
					store := f.store
					if index%2 != 0 {
						store = other
					}
					d, err := store.Consume(context.Background(), o, "same-account")
					if err != nil {
						t.Error(err)
						return
					}
					if d.Allowed() {
						allowed.Add(1)
					} else {
						denied.Add(1)
					}
				}(i)
			}
			wg.Wait()
			if allowed.Load() != 7 || denied.Load() != 57 {
				t.Fatal("shared budget exceeded", allowed.Load(), denied.Load())
			}
			var inserted, full atomic.Int32
			for i := 0; i < 16; i++ {
				wg.Add(1)
				go func(index int) {
					defer wg.Done()
					store := f.store
					if index%2 != 0 {
						store = other
					}
					_, err := store.Consume(context.Background(), o, string(rune('A'+index)))
					if err == nil {
						inserted.Add(1)
					} else if strings.Contains(err.Error(), "capacity") {
						full.Add(1)
					} else {
						t.Error(err)
					}
				}(i)
			}
			wg.Wait()
			if inserted.Load() != 2 || full.Load() != 14 {
				t.Fatal("shared capacity exceeded", inserted.Load(), full.Load())
			}
			if rows, count := quotaCounts(t, f); rows != 3 || count != 9 {
				t.Fatal("lost atomic counters", rows, count)
			}

		})
	}
}

func TestSQLiteQuotaPrivateKeysAndConfigurationFence(t *testing.T) {
	f := newSQLiteQuota(t, 4)
	o := RateLimitOptions{Namespace: "private/ip", Limit: 1, Window: time.Minute}
	quotaDecision(t, f.store, o, "192.0.2.1", true, 0)
	var ref string
	if err := quotaPool(t, f).QueryRow("SELECT key_ref FROM kranbelk_rate_limit_buckets").Scan(&ref); err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, []byte(sqliteQuotaSecret))
	mac.Write([]byte("kranbelk.sqlite-rate-limit.v1:10:private/ip192.0.2.1"))
	if ref != hex.EncodeToString(mac.Sum(nil)) || strings.Contains(ref, "192.0.2.1") {
		t.Fatal("identity is not a domain-separated keyed reference")
	}
	for _, input := range []struct {
		capacity int
		key      string
	}{{5, sqliteQuotaSecret}, {4, strings.Repeat("B", 32)}} {
		incompatible, err := createSQLiteRateLimitStoreWithClock(f.db, input.capacity, input.key, func() time.Time { return time.Unix(0, f.now.Load()) })
		if err != nil {
			t.Fatal(err)
		}
		if _, err := incompatible.Consume(context.Background(), o, "192.0.2.2"); err == nil || !strings.Contains(err.Error(), "configuration conflicts") {
			t.Fatal("configuration fork reset a quota", err)
		}
	}
	quotaDecision(t, f.store, o, "192.0.2.1", false, time.Minute)
	if rows, count := quotaCounts(t, f); rows != 1 || count != 1 {
		t.Fatal("mismatch mutated counters", rows, count)
	}
	// Length-prefixed namespaces prevent ambiguous namespace/key pairs.
	for _, input := range []struct{ namespace, key string }{{"a", "bc"}, {"ab", "c"}, {"other", "192.0.2.1"}} {
		policy := o
		policy.Namespace = input.namespace
		quotaDecision(t, f.store, policy, input.key, true, 0)
	}
}

func TestSQLiteQuotaAuthenticationHTTPAcrossInstances(t *testing.T) {
	f := newSQLiteQuota(t, 32)
	other := reopenQuota(t, f)
	options := defaultAuthenticationLimitOptions("sqlite/login")
	options.SubjectLimit = 2
	options.IpLimit = 20
	var reached atomic.Int32
	apps := []*Application{authLimitApp(t, options, f.store.Adapter(), authLimitSecret, &reached), authLimitApp(t, options, other.Adapter(), authLimitSecret, &reached)}
	for i, want := range []int{401, 401, 429} {
		response := authLimitRequest(apps[i%2], "192.0.2."+string(rune('1'+i)), "private-user")
		if response.Code != want {
			t.Fatal("replica bypassed login budget", response.Code, response.Body.String())
		}
		if want == 429 && (response.Header().Get("Retry-After") != "900" || response.Header().Get("Cache-Control") != "no-store" || response.Body.String() != `{"error":"rate_limit_exceeded"}`) {
			t.Fatal("unsafe denial", response.Header(), response.Body.String())
		}
	}
	if reached.Load() != 2 {
		t.Fatal("denial reached password work", reached.Load())
	}
	var refs string
	rows, err := quotaPool(t, f).Query("SELECT key_ref FROM kranbelk_rate_limit_buckets")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			t.Fatal(err)
		}
		refs += ref
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(refs, "private-user") || strings.Contains(refs, "192.0.2.") || strings.Contains(refs, authLimitSecret) || strings.Contains(refs, sqliteQuotaSecret) {
		t.Fatal("credential identity persisted in plaintext")
	}
	quotaSQL(t, f, "CREATE TRIGGER refuse_admission BEFORE UPDATE ON kranbelk_rate_limit_buckets BEGIN SELECT RAISE(ABORT,'store unavailable'); END")
	if response := authLimitRequest(apps[0], "192.0.2.1", "another-user"); response.Code != 500 || reached.Load() != 2 || strings.Contains(response.Body.String(), "store unavailable") {
		t.Fatal("storage failure allowed work or leaked details", response.Code, response.Body.String())
	}
}

func TestSQLiteQuotaValidationCorruptionAndStorage(t *testing.T) {
	f := newSQLiteQuota(t, 4)
	ctx := context.Background()
	o := RateLimitOptions{Namespace: "test", Limit: 3, Window: time.Minute}
	if _, err := createSQLiteRateLimitStore(f.db, 4, sqliteQuotaSecret); err != nil {
		t.Fatal(err)
	}
	for _, input := range []struct {
		db       *SQLDatabase
		capacity int
		key      string
		clock    func() time.Time
	}{{nil, 4, sqliteQuotaSecret, time.Now}, {f.db, 0, sqliteQuotaSecret, time.Now}, {f.db, 1000001, sqliteQuotaSecret, time.Now}, {f.db, 4, "short", time.Now}, {f.db, 4, strings.Repeat("x", 1025), time.Now}, {f.db, 4, sqliteQuotaSecret, nil}} {
		if _, err := createSQLiteRateLimitStoreWithClock(input.db, input.capacity, input.key, input.clock); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, badContext := range []context.Context{nil, canceled} {
		if _, err := f.store.Consume(badContext, o, "key"); err == nil {
			t.Fatal("invalid context accepted")
		}
	}
	badOptions := o
	badOptions.Namespace = "bad namespace"
	if _, err := f.store.Consume(ctx, badOptions, "key"); err == nil {
		t.Fatal("invalid options")
	}
	if _, err := f.store.Consume(ctx, o, " padded"); err == nil {
		t.Fatal("invalid key")
	}
	for _, at := range []time.Time{time.Unix(-1, 0), time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), time.Unix(0, math.MaxInt64)} {
		store, _ := createSQLiteRateLimitStoreWithClock(f.db, 4, sqliteQuotaSecret, func() time.Time { return at })
		if _, err := store.Consume(ctx, o, "key"); err == nil {
			t.Fatal("invalid/overflowing clock admitted")
		}
	}
	quotaDecision(t, f.store, o, "key", true, 0)
	pool := quotaPool(t, f)
	pool.SetMaxOpenConns(1)
	// Exercise storage errors and silent trigger suppression: neither may grant quota.
	for _, operation := range []string{"UPDATE", "INSERT", "DELETE"} {
		for _, behavior := range []string{"ABORT,'write unavailable'", "IGNORE"} {
			if operation == "DELETE" {
				f.now.Add(int64(time.Minute))
			}
			quotaSQL(t, f, "CREATE TRIGGER refuse_write BEFORE "+operation+" ON kranbelk_rate_limit_buckets BEGIN SELECT RAISE("+behavior+"); END")
			key := "key"
			if operation == "INSERT" {
				key = "new-key"
			}
			_, err := f.store.Consume(ctx, o, key)
			if err == nil {
				t.Fatal("suppressed/failed write admitted", operation, behavior)
			}
			quotaSQL(t, f, "DROP TRIGGER refuse_write")
		}
	}
	// Restore a live row then inject malformed persisted values through an operator connection.
	quotaSQL(t, f, "DELETE FROM kranbelk_rate_limit_buckets")
	quotaDecision(t, f.store, o, "key", true, 0)
	quotaSQL(t, f, "PRAGMA ignore_check_constraints=ON")
	for _, value := range []any{0, "malformed"} {
		quotaSQL(t, f, "UPDATE kranbelk_rate_limit_buckets SET count=?", value)
		if d, err := f.store.Consume(ctx, o, "key"); err == nil || d != nil {
			t.Fatal("corrupt row admitted", value, err)
		}
		quotaSQL(t, f, "UPDATE kranbelk_rate_limit_buckets SET count=1")
	}
	quotaSQL(t, f, "UPDATE kranbelk_rate_limit_settings SET capacity='malformed'")
	if _, err := f.store.Consume(ctx, o, "key"); err == nil {
		t.Fatal("corrupt configuration admitted")
	}
	quotaSQL(t, f, "UPDATE kranbelk_rate_limit_settings SET capacity=4")
	quotaSQL(t, f, "DELETE FROM kranbelk_rate_limit_settings")
	quotaSQL(t, f, "CREATE TRIGGER ignore_settings BEFORE INSERT ON kranbelk_rate_limit_settings BEGIN SELECT RAISE(IGNORE); END")
	if _, err := f.store.Consume(ctx, o, "key"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("missing settings admitted", err)
	}
	quotaSQL(t, f, "DROP TRIGGER ignore_settings")
	quotaSQL(t, f, "DROP TABLE kranbelk_rate_limit_buckets")
	if _, err := f.store.Consume(ctx, o, "key"); err == nil {
		t.Fatal("missing bucket schema admitted")
	}
	quotaSQL(t, f, "DROP TABLE kranbelk_rate_limit_settings")
	if _, err := f.store.Consume(ctx, o, "key"); err == nil {
		t.Fatal("missing settings schema admitted")
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Consume(ctx, o, "key"); err == nil {
		t.Fatal("closed database admitted")
	}
}

func TestSQLiteQuotaSamplesClockAfterWriterLockAndCancels(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		t.Run(map[bool]string{false: "expiry", true: "cancellation"}[canceled], func(t *testing.T) {
			f := newSQLiteQuota(t, 4)
			o := RateLimitOptions{Namespace: "lock", Limit: 1, Window: time.Second}
			quotaDecision(t, f.store, o, "key", true, 0)
			writer, err := quotaPool(t, f).Begin()
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Rollback()
			if _, err := writer.Exec("UPDATE kranbelk_rate_limit_settings SET capacity=capacity"); err != nil {
				t.Fatal(err)
			}
			sampled := make(chan struct{}, 1)
			waiting, _ := createSQLiteRateLimitStoreWithClock(f.db, 4, sqliteQuotaSecret, func() time.Time { sampled <- struct{}{}; return time.Unix(0, f.now.Load()) })
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				decision, err := waiting.Consume(ctx, o, "key")
				if err == nil && !decision.Allowed() {
					err = errors.New("expired quota used a pre-lock clock")
				}
				done <- err
			}()
			select {
			case <-sampled:
				t.Fatal("clock sampled before writer ownership")
			case <-time.After(30 * time.Millisecond):
			}
			f.now.Add(int64(time.Second))
			if canceled {
				cancel()
			}
			if err := writer.Rollback(); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if canceled {
					if !errors.Is(err, context.Canceled) {
						t.Fatal("canceled waiter admitted", err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("writer wait did not finish")
			}
			if !canceled {
				select {
				case <-sampled:
				default:
					t.Fatal("clock was not sampled")
				}
			}
			// The canceled waiter has not deleted/refunded the old bucket.
			var expires int64
			if err := quotaPool(t, f).QueryRow("SELECT expires_ns FROM kranbelk_rate_limit_buckets").Scan(&expires); err != nil {
				t.Fatal(err)
			}
			want := f.now.Load() + int64(time.Second)
			if canceled {
				want = f.now.Load()
			}
			if expires != want {
				t.Fatal("wrong persisted expiry", expires, want)
			}
		})
	}
}

func TestSQLiteQuotaConstructionAndDefaultClock(t *testing.T) {
	ctx := context.Background()
	db, err := openSQLDatabase(ctx, "sqlite", filepath.Join(t.TempDir(), "unmigrated.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, err := createSQLiteRateLimitStore(db, 4, sqliteQuotaSecret)
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.Native()
	var tables int
	if err := pool.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table'").Scan(&tables); err != nil || tables != 0 {
		t.Fatal("construction installed schema", err, tables)
	}
	policy := RateLimitOptions{Namespace: "default", Limit: 1, Window: time.Minute}
	if _, err := store.Consume(ctx, policy, "key"); err == nil {
		t.Fatal("unmigrated store admitted a request")
	}
	if err := pool.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table'").Scan(&tables); err != nil || tables != 0 {
		t.Fatal("consume installed schema", err, tables)
	}
	for _, statement := range sqliteRateLimitSchema() {
		if _, err := pool.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	quotaDecision(t, store, policy, "key", true, 0)
	replacement, err := createSQLiteRateLimitStore(db, 4, sqliteQuotaSecret)
	if err != nil {
		t.Fatal(err)
	}
	decision, err := replacement.Consume(ctx, policy, "key")
	if err != nil || decision.Allowed() || decision.RetryAfter() <= 0 || decision.RetryAfter() > time.Minute {
		t.Fatal("construction refunded a real-clock budget", decision, err)
	}
}
