package kranbelk

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func memoryCache(t *testing.T, capacity int) *MemoryCacheStore {
	t.Helper()
	store, err := createMemoryCacheStore(capacity)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestMemoryCacheExpiryCapacityAndNamespaces(t *testing.T) {
	ctx := context.Background()
	store := memoryCache(t, 2)
	defer store.Close()
	now := time.Date(2026, 10, 3, 0, 0, 0, 0, time.UTC)
	store.clock = func() time.Time { return now }

	if err := store.Put(ctx, "users", "42", "", time.Minute); err != nil {
		t.Fatal(err)
	}
	read, err := store.Get(ctx, "users", "42")
	if err != nil || !read.Found() || read.Value() != "" {
		t.Fatalf("cached empty value lost: %#v, %v", read, err)
	}
	read, err = store.Get(ctx, "orders", "42")
	if err != nil || read.Found() {
		t.Fatalf("namespace crossed: %#v, %v", read, err)
	}
	if err := store.Put(ctx, "orders", "42", "order", 2*time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "users", "43", "full", time.Minute); err == nil {
		t.Fatal("capacity was not enforced")
	}
	if err := store.Put(ctx, "users", "42", "updated", 2*time.Minute); err != nil {
		t.Fatal("replacement at capacity failed:", err)
	}
	now = now.Add(time.Minute)
	read, err = store.Get(ctx, "users", "42")
	if err != nil || !read.Found() || read.Value() != "updated" {
		t.Fatalf("replacement expired too early: %#v, %v", read, err)
	}
	now = now.Add(time.Minute)
	read, err = store.Get(ctx, "users", "42")
	if err != nil || read.Found() {
		t.Fatalf("entry remained at expiry boundary: %#v, %v", read, err)
	}
	if err := store.Put(ctx, "users", "43", "free", time.Minute); err != nil {
		t.Fatal("expired entries did not free capacity:", err)
	}
	if err := store.Remove(ctx, "users", "43"); err != nil {
		t.Fatal(err)
	}
	if err := store.Remove(ctx, "users", "43"); err != nil {
		t.Fatal("removing absent key should succeed:", err)
	}
	read, err = store.Get(ctx, "users", "43")
	if err != nil || read.Found() {
		t.Fatalf("removed entry remained: %#v, %v", read, err)
	}
}

func TestMemoryCacheRejectsInvalidInputAndClosedStore(t *testing.T) {
	for _, capacity := range []int{0, -1} {
		if _, err := createMemoryCacheStore(capacity); err == nil {
			t.Fatal("invalid capacity accepted", capacity)
		}
	}
	ctx := context.Background()
	store := memoryCache(t, 1)
	for _, namespace := range []string{"", "1users", "users/name", strings.Repeat("a", 129)} {
		if err := store.Put(ctx, namespace, "key", "value", time.Second); err == nil {
			t.Fatal("invalid namespace accepted", namespace)
		}
	}
	for _, key := range []string{"", " spaced", "line\nbreak", strings.Repeat("x", 513)} {
		if _, err := store.Get(ctx, "users", key); err == nil {
			t.Fatal("invalid key accepted", key)
		}
	}
	for _, ttl := range []time.Duration{0, -time.Second} {
		if err := store.Put(ctx, "users", "key", "value", ttl); err == nil {
			t.Fatal("invalid TTL accepted", ttl)
		}
	}
	if err := store.Put(ctx, "users", "key", strings.Repeat("x", 65537), time.Second); err == nil {
		t.Fatal("oversized value accepted")
	}
	if err := store.Put(nil, "users", "key", "value", time.Second); err == nil {
		t.Fatal("nil context accepted")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := store.Get(canceled, "users", "key"); !errors.Is(err, context.Canceled) {
		t.Fatal("get lost cancellation:", err)
	}
	if err := store.Put(canceled, "users", "key", "value", time.Second); !errors.Is(err, context.Canceled) {
		t.Fatal("put lost cancellation:", err)
	}
	if err := store.Remove(canceled, "users", "key"); !errors.Is(err, context.Canceled) {
		t.Fatal("remove lost cancellation:", err)
	}
	store.Close()
	store.Close()
	if _, err := store.Get(ctx, "users", "key"); err == nil {
		t.Fatal("closed store allowed get")
	}
	if err := store.Put(ctx, "users", "key", "value", time.Second); err == nil {
		t.Fatal("closed store allowed put")
	}
	if err := store.Remove(ctx, "users", "key"); err == nil {
		t.Fatal("closed store allowed remove")
	}
}

func TestCacheJSONAndAdapterErrors(t *testing.T) {
	ctx := context.Background()
	store := memoryCache(t, 2)
	defer store.Close()
	cache := store.Adapter()
	fallback := feedbackRecord{Notice: "fallback"}
	got, err := testGetCachedJSON(cache, ctx, "forms", "draft", fallback)
	if err != nil || got != fallback {
		t.Fatalf("cache miss: %+v, %v", got, err)
	}
	want := feedbackRecord{Title: "draft", Notice: "saved"}
	if err := putCachedJSON(cache, ctx, "forms", "draft", want, time.Minute); err != nil {
		t.Fatal(err)
	}
	got, err = testGetCachedJSON(cache, ctx, "forms", "draft", feedbackRecord{})
	if err != nil || got != want {
		t.Fatalf("JSON roundtrip: %+v, %v", got, err)
	}
	if err := cache.Remove(ctx, "forms", "draft"); err != nil {
		t.Fatal(err)
	}
	got, err = testGetCachedJSON(cache, ctx, "forms", "draft", fallback)
	if err != nil || got != fallback {
		t.Fatalf("removed entry returned: %+v, %v", got, err)
	}
	if err := store.Put(ctx, "forms", "broken", "not JSON", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := testGetCachedJSON(cache, ctx, "forms", "broken", feedbackRecord{}); err == nil {
		t.Fatal("malformed JSON accepted")
	}
	if err := putCachedJSON(cache, ctx, "forms", "bad", make(chan int), time.Second); err == nil {
		t.Fatal("unserializable value accepted")
	}
	if err := putCachedJSON(cache, ctx, "forms", "too-big", strings.Repeat("x", 65536), time.Second); err == nil {
		t.Fatal("oversized encoded value accepted")
	}
	if err := putCachedJSON(CacheStore{}, ctx, "forms", "draft", want, time.Second); err == nil {
		t.Fatal("missing put callback accepted")
	}
	if _, err := testGetCachedJSON(CacheStore{}, ctx, "forms", "draft", fallback); err == nil {
		t.Fatal("missing get callback accepted")
	}
	nilRead := CacheStore{Get: func(context.Context, string, string) (*CacheRead, error) { return nil, nil }}
	if _, err := testGetCachedJSON(nilRead, ctx, "forms", "draft", fallback); err == nil {
		t.Fatal("nil callback result accepted")
	}
	backendFailure := errors.New("cache backend failed")
	failing := CacheStore{
		Get: func(context.Context, string, string) (*CacheRead, error) { return nil, backendFailure },
		Put: func(context.Context, string, string, string, time.Duration) error { return backendFailure },
	}
	if _, err := testGetCachedJSON(failing, ctx, "forms", "draft", fallback); !errors.Is(err, backendFailure) {
		t.Fatal("get error was lost:", err)
	}
	if err := putCachedJSON(failing, ctx, "forms", "draft", want, time.Second); !errors.Is(err, backendFailure) {
		t.Fatal("put error was lost:", err)
	}
}

func TestMemoryCacheConcurrentAccess(t *testing.T) {
	store := memoryCache(t, 64)
	ctx := context.Background()
	var workers sync.WaitGroup
	for i := 0; i < 64; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			if err := store.Put(ctx, "workers", "shared", "value", time.Minute); err != nil {
				t.Error(err)
				return
			}
			read, err := store.Get(ctx, "workers", "shared")
			if err != nil || !read.Found() || read.Value() != "value" {
				t.Errorf("concurrent read: %#v, %v", read, err)
			}
		}()
	}
	workers.Wait()
	store.Close()
}

func TestCacheDescriptorAndDecoderFailuresDoNotBecomeMisses(t *testing.T) {
	ctx := context.Background()
	calls, decoded := 0, 0
	decode := func(payload []byte) (string, error) { decoded++; return "decoded:" + string(payload), nil }
	for _, tc := range []struct {
		name       string
		result     *CacheRead
		want       string
		wantDecode int
		wantError  bool
	}{
		{"invalid", nil, "", 0, true},
		{"miss", NewCacheRead("ignored", false), "fallback", 0, false},
		{"empty-hit", NewCacheRead("", true), "decoded:", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			decoded = 0
			cache := CacheStore{Get: func(context.Context, string, string) (*CacheRead, error) { calls++; return tc.result, nil }}
			value, err := getCachedJSON(cache, ctx, "records", "key", "fallback", decode)
			if (err != nil) != tc.wantError || value != tc.want || decoded != tc.wantDecode {
				t.Fatal("descriptor changed miss/decode behavior", value, err, decoded)
			}
			if tc.wantError && err.Error() != "cache store returned no result" {
				t.Fatal("invalid descriptor lost its error", err)
			}
		})
	}
	calls = 0
	cache := CacheStore{Get: func(context.Context, string, string) (*CacheRead, error) {
		calls++
		return NewCacheRead("", false), nil
	}}
	if _, err := getCachedJSON[string](cache, ctx, "records", "key", "fallback", nil); err == nil || err.Error() != "cache decoder must not be nil" {
		t.Fatal("missing decoder was accepted or changed error", err)
	}
	if calls != 0 {
		t.Fatal("missing decoder invoked the store", calls)
	}
}
