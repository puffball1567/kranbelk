package kranbelk

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestFakeCacheStoreIsolationClockAndFailures(t *testing.T) {
	now := time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC)
	if _, err := createFakeCacheStore(0, now); err == nil {
		t.Fatal("invalid capacity accepted")
	}
	one, err := createFakeCacheStore(2, now)
	if err != nil {
		t.Fatal(err)
	}
	two, err := createFakeCacheStore(2, now)
	if err != nil {
		t.Fatal(err)
	}
	defer one.Close()
	defer two.Close()
	ctx := context.Background()
	cache := one.Adapter()
	if err := putCachedJSON(cache, ctx, "users", "alice", "Alice", time.Minute); err != nil {
		t.Fatal(err)
	}
	if value, err := testGetCachedJSON(two.Adapter(), ctx, "users", "alice", "missing"); err != nil || value != "missing" {
		t.Fatal("fake stores shared state", value, err)
	}
	if err := one.Advance(time.Minute); err != nil {
		t.Fatal(err)
	}
	if value, err := testGetCachedJSON(cache, ctx, "users", "alice", "missing"); err != nil || value != "missing" {
		t.Fatal("entry survived deadline", value, err)
	}
	if err := one.Advance(-time.Second); err == nil {
		t.Fatal("negative time advance accepted")
	}
	if err := one.FailNext(nil); err == nil {
		t.Fatal("nil failure accepted")
	}
	injected := errors.New("cache unavailable")
	if err := one.FailNext(injected); err != nil {
		t.Fatal(err)
	}
	if err := cache.Put(ctx, "users", "alice", "value", time.Minute); !errors.Is(err, injected) {
		t.Fatal("put did not return injected failure", err)
	}
	if value, err := testGetCachedJSON(cache, ctx, "users", "alice", "missing"); err != nil || value != "missing" {
		t.Fatal("failed put changed state or failure persisted", value, err)
	}
	if err := cache.Put(ctx, "users", "alice", "value", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := one.FailNext(injected); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Get(ctx, "users", "alice"); !errors.Is(err, injected) {
		t.Fatal("get did not return injected failure", err)
	}
	if err := one.FailNext(injected); err != nil {
		t.Fatal(err)
	}
	if err := cache.Remove(ctx, "users", "alice"); !errors.Is(err, injected) {
		t.Fatal("remove did not return injected failure", err)
	}
	if got, err := cache.Get(ctx, "users", "alice"); err != nil || !got.Found() {
		t.Fatal("failed remove changed state", got, err)
	}
	if err := cache.Remove(ctx, "users", "alice"); err != nil {
		t.Fatal(err)
	}
	if err := cache.Put(ctx, "bad/name", "alice", "value", time.Minute); err == nil {
		t.Fatal("invalid namespace accepted")
	}
	if err := cache.Put(ctx, "users", "alice", "value", 0); err == nil {
		t.Fatal("invalid TTL accepted")
	}
	if _, err := cache.Get(nil, "users", "alice"); err == nil {
		t.Fatal("nil context accepted")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := cache.Get(canceled, "users", "alice"); !errors.Is(err, context.Canceled) {
		t.Fatal("get cancellation lost", err)
	}
	if err := cache.Put(canceled, "users", "alice", "value", time.Minute); !errors.Is(err, context.Canceled) {
		t.Fatal("put cancellation lost", err)
	}
	if err := cache.Remove(canceled, "users", "alice"); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost", err)
	}
	if err := one.backend.UseClock(nil); err == nil {
		t.Fatal("nil clock accepted")
	}
	one.Close()
	one.Close()
	if err := one.Advance(time.Second); err == nil {
		t.Fatal("closed fake advanced")
	}
	if err := one.FailNext(injected); err == nil {
		t.Fatal("closed fake accepted failure")
	}
	if err := one.backend.UseClock(time.Now); err == nil {
		t.Fatal("closed backend accepted clock")
	}
	if _, err := cache.Get(ctx, "users", "alice"); err == nil {
		t.Fatal("closed fake accepted read")
	}
	if err := cache.Put(ctx, "users", "alice", "value", time.Minute); err == nil {
		t.Fatal("closed fake accepted write")
	}
	if err := cache.Remove(ctx, "users", "alice"); err == nil {
		t.Fatal("closed fake accepted removal")
	}
}

func TestFakeStorageStoreIsolationCopiesAndFailures(t *testing.T) {
	for _, prefix := range []string{"uploads", "//host", "/bad/"} {
		if _, err := createFakeStorageStore(prefix); err == nil {
			t.Fatal("invalid prefix accepted", prefix)
		}
	}
	one, err := createFakeStorageStore("/uploads")
	if err != nil {
		t.Fatal(err)
	}
	two, err := createFakeStorageStore("/uploads")
	if err != nil {
		t.Fatal(err)
	}
	defer one.Close()
	defer two.Close()
	ctx := context.Background()
	storage := one.Adapter()
	input := []byte("original")
	if err := storage.Put(ctx, "notes/file.txt", input); err != nil {
		t.Fatal(err)
	}
	input[0] = 'X'
	read, err := storage.Get(ctx, "notes/file.txt")
	if err != nil || !read.Found() || string(read.Bytes()) != "original" {
		t.Fatal("stored bytes aliased input", read, err)
	}
	read.Bytes()[0] = 'Y'
	read, err = storage.Get(ctx, "notes/file.txt")
	if err != nil || string(read.Bytes()) != "original" {
		t.Fatal("stored bytes aliased result", read, err)
	}
	if other, err := two.Get(ctx, "notes/file.txt"); err != nil || other.Found() {
		t.Fatal("fake stores shared contents", other, err)
	}
	if target, err := storage.Url("notes/file.txt"); err != nil || target != "/uploads/notes/file.txt" {
		t.Fatal("bad URL", target, err)
	}
	root, err := createFakeStorageStore("/")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if target, err := root.Url("file"); err != nil || target != "/file" {
		t.Fatal("bad root URL", target, err)
	}
	private, err := createFakeStorageStore("")
	if err != nil {
		t.Fatal(err)
	}
	defer private.Close()
	if _, err := private.Url("file"); err == nil {
		t.Fatal("private store returned URL")
	}
	if err := storage.Put(ctx, "empty", nil); err != nil {
		t.Fatal(err)
	}
	if empty, err := storage.Get(ctx, "empty"); err != nil || !empty.Found() || len(empty.Bytes()) != 0 {
		t.Fatal("empty file treated as missing", empty, err)
	}
	injected := errors.New("storage unavailable")
	if err := one.FailNext(nil); err == nil {
		t.Fatal("nil failure accepted")
	}
	for _, operation := range []func() error{
		func() error { _, err := storage.Get(ctx, "notes/file.txt"); return err },
		func() error { return storage.Put(ctx, "notes/file.txt", []byte("new")) },
		func() error { return storage.Remove(ctx, "notes/file.txt") },
		func() error { _, err := storage.Url("notes/file.txt"); return err },
	} {
		if err := one.FailNext(injected); err != nil {
			t.Fatal(err)
		}
		if err := operation(); !errors.Is(err, injected) {
			t.Fatal("injected failure lost", err)
		}
	}
	if read, err := storage.Get(ctx, "notes/file.txt"); err != nil || string(read.Bytes()) != "original" {
		t.Fatal("failed operation mutated storage", read, err)
	}
	if err := storage.Remove(ctx, "notes/file.txt"); err != nil {
		t.Fatal(err)
	}
	if err := storage.Remove(ctx, "notes/file.txt"); err != nil {
		t.Fatal("remove was not idempotent", err)
	}
	if read, err := storage.Get(ctx, "notes/file.txt"); err != nil || read.Found() {
		t.Fatal("removed file remained", read, err)
	}
	for _, key := range []string{"../escape", "x//y", strings.Repeat("x", 513)} {
		if err := storage.Put(ctx, key, nil); err == nil {
			t.Fatal("invalid key accepted", key)
		}
		if _, err := storage.Get(ctx, key); err == nil {
			t.Fatal("invalid get key accepted", key)
		}
		if err := storage.Remove(ctx, key); err == nil {
			t.Fatal("invalid remove key accepted", key)
		}
		if _, err := storage.Url(key); err == nil {
			t.Fatal("invalid URL key accepted", key)
		}
	}
	if err := storage.Put(ctx, "large", make([]byte, maximumStoredFileBytes+1)); err == nil {
		t.Fatal("oversized contents accepted")
	}
	if _, err := storage.Get(nil, "empty"); err == nil {
		t.Fatal("nil context accepted")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := storage.Get(canceled, "empty"); !errors.Is(err, context.Canceled) {
		t.Fatal("get cancellation lost", err)
	}
	if err := storage.Put(canceled, "empty", nil); !errors.Is(err, context.Canceled) {
		t.Fatal("put cancellation lost", err)
	}
	if err := storage.Remove(canceled, "empty"); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost", err)
	}
	if _, err := storage.Get(&cancelAfterChecks{cancelAt: 2}, "empty"); !errors.Is(err, context.Canceled) {
		t.Fatal("get cancellation after lock lost", err)
	}
	if err := storage.Put(&cancelAfterChecks{cancelAt: 2}, "empty", nil); !errors.Is(err, context.Canceled) {
		t.Fatal("put cancellation after lock lost", err)
	}
	if err := storage.Remove(&cancelAfterChecks{cancelAt: 2}, "empty"); !errors.Is(err, context.Canceled) {
		t.Fatal("remove cancellation after lock lost", err)
	}
	if err := one.Close(); err != nil {
		t.Fatal(err)
	}
	if err := one.Close(); err != nil {
		t.Fatal(err)
	}
	if err := one.FailNext(injected); err == nil {
		t.Fatal("closed fake accepted failure")
	}
	if _, err := storage.Get(ctx, "empty"); err == nil {
		t.Fatal("closed fake accepted read")
	}
	if err := storage.Put(ctx, "empty", nil); err == nil {
		t.Fatal("closed fake accepted write")
	}
	if err := storage.Remove(ctx, "empty"); err == nil {
		t.Fatal("closed fake accepted removal")
	}
	if _, err := storage.Url("empty"); err == nil {
		t.Fatal("closed fake accepted URL")
	}
}

func TestFakeEventDispatcherRecordsAndInjectsListenerFailure(t *testing.T) {
	one := createFakeEventDispatcher()
	two := createFakeEventDispatcher()
	defer one.Close()
	defer two.Close()
	key := EventKey[eventRecord]{Name: "notes.created"}
	if err := testFakeEventDispatcherWatch(one, key); err != nil {
		t.Fatal(err)
	}
	if err := testFakeEventDispatcherWatch(two, key); err != nil {
		t.Fatal(err)
	}
	if err := testFakeEventDispatcherWatch(one, key); err == nil {
		t.Fatal("duplicate watch accepted")
	}
	if err := testFakeEventDispatcherWatch(one, EventKey[eventRecord]{Name: "bad/name"}); err == nil {
		t.Fatal("invalid key accepted")
	}
	if _, err := testFakeEventDispatcherReceived(one, EventKey[string]{Name: key.Name}); err == nil {
		t.Fatal("wrong recorded type accepted")
	}
	if _, err := testFakeEventDispatcherReceived(one, EventKey[eventRecord]{Name: "unwatched"}); err == nil {
		t.Fatal("unwatched key accepted")
	}
	if err := testFakeEventDispatcherFailNext(one, key, nil); err == nil {
		t.Fatal("nil failure accepted")
	}
	if err := testFakeEventDispatcherFailNext(one, EventKey[string]{Name: key.Name}, errors.New("wrong type")); err == nil {
		t.Fatal("wrong failure type accepted")
	}
	listenerError := errors.New("listener failed")
	if err := testFakeEventDispatcherFailNext(one, key, listenerError); err != nil {
		t.Fatal(err)
	}
	if err := testEventDispatcherDispatch(one.Dispatcher(), context.Background(), key, eventRecord{ID: 1}); !errors.Is(err, listenerError) {
		t.Fatal("failure not propagated", err)
	}
	if err := testEventDispatcherDispatch(one.Dispatcher(), context.Background(), key, eventRecord{ID: 2}); err != nil {
		t.Fatal("one-shot failure persisted", err)
	}
	received, err := testFakeEventDispatcherReceived(one, key)
	if err != nil || !reflect.DeepEqual(received, []eventRecord{{ID: 1}, {ID: 2}}) {
		t.Fatal("recorded events differ", received, err)
	}
	if received, err := testFakeEventDispatcherReceived(two, key); err != nil || len(received) != 0 {
		t.Fatal("fake dispatchers shared events", received, err)
	}
	name, state := registerSQLProbe()
	db, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	workError := errors.New("rollback")
	if err := db.WithTransactionEvents(context.Background(), nil, func(_ *sql.Tx, events *SQLAfterCommitEvents) error {
		if err := testSQLAfterCommitEventsDispatch(events, one.Dispatcher(), key, eventRecord{ID: 99}); err != nil {
			return err
		}
		return workError
	}); !errors.Is(err, workError) {
		t.Fatal(err)
	}
	if state.commit != 0 {
		t.Fatal("failed transaction committed")
	}
	if received, err := testFakeEventDispatcherReceived(one, key); err != nil || len(received) != 2 {
		t.Fatal("rolled-back event was recorded", received, err)
	}
	if err := db.WithTransactionEvents(context.Background(), nil, func(_ *sql.Tx, events *SQLAfterCommitEvents) error {
		return testSQLAfterCommitEventsDispatch(events, one.Dispatcher(), key, eventRecord{ID: 3})
	}); err != nil {
		t.Fatal(err)
	}
	received, err = testFakeEventDispatcherReceived(one, key)
	if err != nil || !reflect.DeepEqual(received, []eventRecord{{ID: 1}, {ID: 2}, {ID: 3}}) {
		t.Fatal("commit event missing", received, err)
	}
	one.Close()
	one.Close()
	if err := testFakeEventDispatcherWatch(one, key); err == nil {
		t.Fatal("closed fake accepted watch")
	}
	if err := testFakeEventDispatcherFailNext(one, key, listenerError); err == nil {
		t.Fatal("closed fake accepted failure")
	}
	if _, err := testFakeEventDispatcherReceived(one, key); err == nil {
		t.Fatal("closed fake returned events")
	}
}
