package kranbelk

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type sqliteCacheFixture struct {
	db     *SQLDatabase
	store  *SQLiteCacheStore
	clock  *atomic.Int64
	source string
}

func sqliteCache(t *testing.T, capacity int) sqliteCacheFixture {
	t.Helper()
	source := filepath.Join(t.TempDir(), "cache.db") + "?_pragma=busy_timeout(5000)"
	db, err := openSQLDatabase(context.Background(), "sqlite", source)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	pool, _ := db.Native()
	for _, statement := range sqliteCacheSchema() {
		if _, err := pool.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	clock := &atomic.Int64{}
	clock.Store(time.Unix(1000, 0).UnixNano())
	store, err := createSQLiteCacheStoreWithClock(db, capacity, func() time.Time { return time.Unix(0, clock.Load()) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	return sqliteCacheFixture{db, store, clock, source}
}

func cacheSQL(t *testing.T, f sqliteCacheFixture, statement string, args ...any) {
	t.Helper()
	pool, err := f.db.Native()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(statement, args...); err != nil {
		t.Fatal(err)
	}
}

func cachedValue(t *testing.T, store *SQLiteCacheStore, namespace, key, want string, found bool) {
	t.Helper()
	value, err := store.Adapter().Get(context.Background(), namespace, key)
	if err != nil || value == nil || value.Found() != found || value.Value() != want {
		t.Fatalf("get %q/%q = %#v, %v; want %q/%v", namespace, key, value, err, want, found)
	}
}

func cachePeer(t *testing.T, f sqliteCacheFixture, capacity int) *SQLiteCacheStore {
	t.Helper()
	db, err := openSQLDatabase(context.Background(), "sqlite", f.source)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store, err := createSQLiteCacheStoreWithClock(db, capacity, func() time.Time { return time.Unix(0, f.clock.Load()) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	return store
}

func TestSQLiteCacheLifecycleTTLAndCapacity(t *testing.T) {
	f := sqliteCache(t, 2)
	ctx := context.Background()
	if _, err := f.store.Get(ctx, "profiles", "missing"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("unconfigured read hid missing settings", err)
	}
	if err := f.store.Configure(ctx); err != nil {
		t.Fatal(err)
	}
	cachedValue(t, f.store, "profiles", "missing", "", false)
	cache := f.store.Adapter()
	if err := cache.Put(ctx, "profiles", "Alice", "", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := cache.Put(ctx, "profiles", "alice", "lowercase", 2*time.Minute); err != nil {
		t.Fatal(err)
	}
	peer := cachePeer(t, f, 2)
	cachedValue(t, peer, "profiles", "Alice", "", true)
	cachedValue(t, peer, "profiles", "alice", "lowercase", true)
	cachedValue(t, peer, "Profiles", "Alice", "", false)
	if err := peer.Put(ctx, "other", "Alice", "full", time.Minute); err == nil {
		t.Fatal("capacity bypassed")
	}
	if err := peer.Put(ctx, "profiles", "Alice", "renewed", 3*time.Minute); err != nil {
		t.Fatal(err)
	}
	f.clock.Add(int64(2 * time.Minute))
	cachedValue(t, f.store, "profiles", "Alice", "renewed", true)
	cachedValue(t, f.store, "profiles", "alice", "", false)
	if err := peer.Put(ctx, "other", "' OR 1=1 --", "\x00\xffbytes", time.Minute); err != nil {
		t.Fatal(err)
	}
	cachedValue(t, f.store, "other", "' OR 1=1 --", "\x00\xffbytes", true)
	f.store.Close()
	f.store.Close()
	cachedValue(t, peer, "profiles", "Alice", "renewed", true)
	pool, _ := f.db.Native()
	if err := pool.Ping(); err != nil {
		t.Fatal("store closed borrowed pool", err)
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	// Reopening the file retains data; closing one wrapper does not remove it.
	restarted := cachePeer(t, f, 2)
	cachedValue(t, restarted, "profiles", "Alice", "renewed", true)
	f.clock.Add(int64(time.Minute))
	cachedValue(t, restarted, "profiles", "Alice", "", false)
	if err := restarted.Remove(ctx, "profiles", "Alice"); err != nil {
		t.Fatal(err)
	}
	if err := restarted.Remove(ctx, "profiles", "Alice"); err != nil {
		t.Fatal("remove was not idempotent", err)
	}
}

func TestSQLiteCacheReadOnlyHitsAndJSON(t *testing.T) {
	f := sqliteCache(t, 8)
	ctx := context.Background()
	want := feedbackRecord{Title: "shared", Notice: "value"}
	if err := putCachedJSON(f.store.Adapter(), ctx, "forms", "draft", want, time.Minute); err != nil {
		t.Fatal(err)
	}
	roSource := "file:" + filepath.ToSlash(strings.Split(f.source, "?")[0]) + "?mode=ro&_pragma=busy_timeout(5000)"
	db, err := openSQLDatabase(ctx, "sqlite", roSource)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ro, err := createSQLiteCacheStoreWithClock(db, 8, func() time.Time { return time.Unix(0, f.clock.Load()) })
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	got, err := testGetCachedJSON(ro.Adapter(), ctx, "forms", "draft", feedbackRecord{})
	if err != nil || got != want {
		t.Fatal("read-only shared JSON", got, err)
	}
	if err := ro.Put(ctx, "forms", "draft", "new", time.Second); err == nil {
		t.Fatal("read-only database allowed writes")
	}
	f.clock.Add(int64(time.Minute))
	cachedValue(t, ro, "forms", "draft", "", false)
	if err := f.store.Put(ctx, "raw", "limit", strings.Repeat("x", 65536), time.Second); err != nil {
		t.Fatal(err)
	}
	cachedValue(t, f.store, "raw", "limit", strings.Repeat("x", 65536), true)
}

func TestSQLiteCacheSharedCapacityAndReplacementConcurrency(t *testing.T) {
	for _, journal := range []string{"DELETE", "WAL"} {
		t.Run(journal, func(t *testing.T) {
			f := sqliteCache(t, 7)
			cacheSQL(t, f, "PRAGMA journal_mode="+journal)
			peers := []*SQLiteCacheStore{f.store, cachePeer(t, f, 7), cachePeer(t, f, 7), cachePeer(t, f, 7)}
			var workers sync.WaitGroup
			var accepted, full atomic.Int32
			for i := 0; i < 32; i++ {
				workers.Add(1)
				go func(i int) {
					defer workers.Done()
					err := peers[i%len(peers)].Put(context.Background(), "shared", fmt.Sprint(i), "value", time.Minute)
					if err == nil {
						accepted.Add(1)
					} else if strings.Contains(err.Error(), "capacity") {
						full.Add(1)
					} else {
						t.Error(err)
					}
				}(i)
			}
			workers.Wait()
			if accepted.Load() != 7 || full.Load() != 25 {
				t.Fatal("capacity raced", accepted.Load(), full.Load())
			}
			pool, _ := f.db.Native()
			var total int
			var key string
			if err := pool.QueryRow("SELECT COUNT(*),MIN(cache_key) FROM kranbelk_cache_entries").Scan(&total, &key); err != nil || total != 7 {
				t.Fatal(total, err)
			}
			for i := 0; i < 32; i++ {
				workers.Add(1)
				go func(i int) {
					defer workers.Done()
					if err := peers[i%len(peers)].Put(context.Background(), "shared", key, fmt.Sprint(i), time.Minute); err != nil {
						t.Error(err)
					}
				}(i)
			}
			workers.Wait()
			if err := pool.QueryRow("SELECT COUNT(*) FROM kranbelk_cache_entries").Scan(&total); err != nil || total != 7 {
				t.Fatal("replacement changed capacity", total, err)
			}
		})
	}
}

func TestSQLiteCacheConfigurationValidationAndOwnership(t *testing.T) {
	f := sqliteCache(t, 2)
	ctx := context.Background()
	wall, err := createSQLiteCacheStore(f.db, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := wall.Put(ctx, "wall", "key", "clock", time.Hour); err != nil {
		t.Fatal(err)
	}
	cachedValue(t, wall, "wall", "key", "clock", true)
	if err := wall.Remove(ctx, "wall", "key"); err != nil {
		t.Fatal(err)
	}
	wall.Close()
	for _, input := range []struct {
		db       *SQLDatabase
		capacity int
		clock    func() time.Time
	}{{nil, 2, time.Now}, {f.db, 0, time.Now}, {f.db, 1000001, time.Now}, {f.db, 2, nil}} {
		if _, err := createSQLiteCacheStoreWithClock(input.db, input.capacity, input.clock); err == nil {
			t.Fatal("invalid constructor input")
		}
	}
	if err := f.store.Put(ctx, "ns", "key", "kept", time.Minute); err != nil {
		t.Fatal(err)
	}
	mismatch := cachePeer(t, f, 3)
	for _, operation := range []func() error{
		func() error { return mismatch.Configure(ctx) }, func() error { _, err := mismatch.Get(ctx, "ns", "key"); return err },
		func() error { return mismatch.Put(ctx, "ns", "key", "bad", time.Minute) }, func() error { return mismatch.Remove(ctx, "ns", "key") },
	} {
		if err := operation(); err == nil || !strings.Contains(err.Error(), "configuration conflicts") {
			t.Fatal("configuration fork accepted", err)
		}
	}
	cachedValue(t, f.store, "ns", "key", "kept", true)
	for _, pair := range [][2]string{{"", "key"}, {"ns", ""}, {"ns", " padded"}, {"1bad", "key"}} {
		if _, err := f.store.Get(ctx, pair[0], pair[1]); err == nil {
			t.Fatal("invalid get input")
		}
		if err := f.store.Put(ctx, pair[0], pair[1], "v", time.Second); err == nil {
			t.Fatal("invalid put input")
		}
		if err := f.store.Remove(ctx, pair[0], pair[1]); err == nil {
			t.Fatal("invalid remove input")
		}
	}
	for _, ttl := range []time.Duration{0, -1} {
		if err := f.store.Put(ctx, "ns", "key", "v", ttl); err == nil {
			t.Fatal("invalid TTL")
		}
	}
	if err := f.store.Put(ctx, "ns", "key", strings.Repeat("x", 65537), time.Second); err == nil {
		t.Fatal("oversized value")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, bad := range []context.Context{nil, canceled} {
		for _, operation := range []func() error{func() error { return f.store.Configure(bad) }, func() error { _, err := f.store.Get(bad, "ns", "key"); return err }, func() error { return f.store.Put(bad, "ns", "key", "v", time.Second) }, func() error { return f.store.Remove(bad, "ns", "key") }} {
			if err := operation(); err == nil || bad != nil && !errors.Is(err, context.Canceled) {
				t.Fatal("context error lost", err)
			}
		}
	}
	f.store.Close()
	for _, operation := range []func() error{func() error { return f.store.Configure(ctx) }, func() error { _, err := f.store.Get(ctx, "ns", "key"); return err }, func() error { return f.store.Put(ctx, "ns", "key", "v", time.Second) }, func() error { return f.store.Remove(ctx, "ns", "key") }} {
		if err := operation(); err == nil {
			t.Fatal("closed store accepted work")
		}
	}
}

func TestSQLiteCacheClockBoundsAndPostLockTime(t *testing.T) {
	f := sqliteCache(t, 2)
	ctx := context.Background()
	if err := f.store.Configure(ctx); err != nil {
		t.Fatal(err)
	}
	for _, at := range []time.Time{time.Unix(-1, 0), time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)} {
		store, _ := createSQLiteCacheStoreWithClock(f.db, 2, func() time.Time { return at })
		if err := store.Put(ctx, "ns", "key", "value", time.Second); err == nil {
			t.Fatal("invalid write clock")
		}
		if _, err := store.Get(ctx, "ns", "missing"); err == nil {
			t.Fatal("invalid read clock")
		}
	}
	overflow, _ := createSQLiteCacheStoreWithClock(f.db, 2, func() time.Time { return time.Unix(0, math.MaxInt64) })
	if err := overflow.Put(ctx, "ns", "key", "v", time.Nanosecond); err == nil {
		t.Fatal("overflowing expiry")
	}
	pool, _ := f.db.Native()
	hold, err := pool.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Rollback()
	if _, err := hold.Exec("UPDATE kranbelk_cache_settings SET capacity=capacity"); err != nil {
		t.Fatal(err)
	}
	called := make(chan struct{}, 1)
	store, _ := createSQLiteCacheStoreWithClock(f.db, 2, func() time.Time { called <- struct{}{}; return time.Unix(0, f.clock.Load()) })
	done := make(chan error, 1)
	go func() { done <- store.Put(ctx, "ns", "waited", "v", time.Second) }()
	select {
	case <-called:
		t.Fatal("clock sampled before writer lock")
	case <-time.After(30 * time.Millisecond):
	}
	f.clock.Add(int64(time.Minute))
	if err := hold.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	cachedValue(t, f.store, "ns", "waited", "v", true)
	f.clock.Add(int64(time.Second))
	cachedValue(t, f.store, "ns", "waited", "", false)
}

func TestSQLiteCacheCanceledWriterWaitDoesNotMutate(t *testing.T) {
	f := sqliteCache(t, 2)
	ctx := context.Background()
	if err := f.store.Put(ctx, "ns", "expired", "kept", time.Second); err != nil {
		t.Fatal(err)
	}
	pool, _ := f.db.Native()
	hold, err := pool.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Rollback()
	if _, err := hold.Exec("UPDATE kranbelk_cache_settings SET capacity=capacity"); err != nil {
		t.Fatal(err)
	}
	called := make(chan struct{}, 1)
	store, _ := createSQLiteCacheStoreWithClock(f.db, 2, func() time.Time { called <- struct{}{}; return time.Unix(0, f.clock.Load()) })
	waiting, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- store.Put(waiting, "ns", "new", "uncommitted", time.Second) }()
	select {
	case <-called:
		t.Fatal("clock sampled before lock")
	case <-time.After(30 * time.Millisecond):
	}
	f.clock.Add(int64(time.Second))
	cancel()
	if err := hold.Rollback(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("writer cancellation lost", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("canceled writer did not stop")
	}
	var total int
	if err := pool.QueryRow("SELECT COUNT(*) FROM kranbelk_cache_entries WHERE cache_key='expired' AND value='kept'").Scan(&total); err != nil || total != 1 {
		t.Fatal("cancellation pruned or changed data", total, err)
	}
}

func TestSQLiteCacheStorageFailuresAndCorruptRows(t *testing.T) {
	f := sqliteCache(t, 4)
	ctx := context.Background()
	if err := f.store.Put(ctx, "ns", "key", "kept", time.Minute); err != nil {
		t.Fatal(err)
	}
	for _, operation := range []string{"INSERT", "UPDATE", "DELETE"} {
		for _, behavior := range []string{"ABORT,'unavailable'", "IGNORE"} {
			cacheSQL(t, f, "CREATE TRIGGER refuse_cache BEFORE "+operation+" ON kranbelk_cache_entries BEGIN SELECT RAISE("+behavior+"); END")
			var err error
			switch operation {
			case "INSERT":
				err = f.store.Put(ctx, "ns", "new", "v", time.Minute)
			case "UPDATE":
				err = f.store.Put(ctx, "ns", "key", "changed", time.Minute)
			case "DELETE":
				err = f.store.Remove(ctx, "ns", "key")
			}
			if err == nil {
				t.Fatal("failed/suppressed write succeeded", operation, behavior)
			}
			cacheSQL(t, f, "DROP TRIGGER refuse_cache")
			cachedValue(t, f.store, "ns", "key", "kept", true)
		}
	}
	f.clock.Add(int64(time.Minute))
	cacheSQL(t, f, "CREATE TRIGGER refuse_prune BEFORE DELETE ON kranbelk_cache_entries BEGIN SELECT RAISE(ABORT,'unavailable'); END")
	if err := f.store.Put(ctx, "ns", "new", "v", time.Minute); err == nil {
		t.Fatal("prune error hidden")
	}
	cacheSQL(t, f, "DROP TRIGGER refuse_prune")
	pool, _ := f.db.Native()
	pool.SetMaxOpenConns(1)
	cacheSQL(t, f, "PRAGMA ignore_check_constraints=ON")
	for _, value := range []any{0, "malformed"} {
		cacheSQL(t, f, "UPDATE kranbelk_cache_entries SET expires_ns=?", value)
		if _, err := f.store.Get(ctx, "ns", "key"); err == nil {
			t.Fatal("corrupt expiry returned", value)
		}
	}
	cacheSQL(t, f, "UPDATE kranbelk_cache_entries SET expires_ns=?,value=?", f.clock.Load()+int64(time.Minute), strings.Repeat("x", 65537))
	if _, err := f.store.Get(ctx, "ns", "key"); err == nil {
		t.Fatal("oversized persisted value returned")
	}
	cacheSQL(t, f, "UPDATE kranbelk_cache_settings SET capacity='malformed'")
	if _, err := f.store.Get(ctx, "ns", "key"); err == nil {
		t.Fatal("malformed settings returned")
	}
	cacheSQL(t, f, "DELETE FROM kranbelk_cache_settings")
	cacheSQL(t, f, "CREATE TRIGGER ignore_settings BEFORE INSERT ON kranbelk_cache_settings BEGIN SELECT RAISE(IGNORE); END")
	if err := f.store.Configure(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("missing settings ignored", err)
	}
	cacheSQL(t, f, "DROP TRIGGER ignore_settings")
	cacheSQL(t, f, "DROP TABLE kranbelk_cache_entries")
	if err := f.store.Configure(ctx); err != nil {
		t.Fatal(err)
	}
	for _, operation := range []func() error{func() error { _, err := f.store.Get(ctx, "ns", "key"); return err }, func() error { return f.store.Put(ctx, "ns", "key", "v", time.Second) }, func() error { return f.store.Remove(ctx, "ns", "key") }} {
		if err := operation(); err == nil {
			t.Fatal("missing entries schema hidden")
		}
	}
	cacheSQL(t, f, "DROP TABLE kranbelk_cache_settings")
	if err := f.store.Configure(ctx); err == nil {
		t.Fatal("missing settings schema hidden")
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Get(ctx, "ns", "key"); err == nil {
		t.Fatal("closed database accepted read")
	}
	if err := f.store.Put(ctx, "ns", "key", "v", time.Second); err == nil {
		t.Fatal("closed database accepted write")
	}
}
