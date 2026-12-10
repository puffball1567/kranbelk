package kranbelk

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func sharedFeedTestOptions() SharedLiveFeedOptions {
	options := defaultSharedLiveFeedOptions("report-run-42", "progress")
	options.PollInterval = 100 * time.Millisecond
	return options
}

func TestSharedLiveFeedAcrossProcesses(t *testing.T) {
	const childAction = "KRANBELK_LIVE_FEED_TEST_CHILD"
	const childDB = "KRANBELK_LIVE_FEED_TEST_DB"
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	options := sharedFeedTestOptions()
	if action := os.Getenv(childAction); action != "" {
		db, err := openSQLDatabase(ctx, "sqlite", os.Getenv(childDB))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		store, err := createSQLiteCacheStoreWithClock(db, 8, func() time.Time { return time.Unix(1000, 0) })
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		feed, err := testCreateSharedLiveTextFeed(store.Adapter(), options)
		if err != nil {
			t.Fatal(err)
		}
		defer feed.Close()
		switch action {
		case "publish":
			err = testPublishSharedLiveText(feed, ctx, "half")
		case "finish":
			err = testFinishSharedLiveText(feed, ctx, "done")
		default:
			t.Fatalf("unknown child action %q", action)
		}
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	fixture := sqliteCache(t, 8)
	// Let the relay read the last committed snapshot while a child writes.
	cacheSQL(t, fixture, "PRAGMA journal_mode=WAL")
	if err := fixture.store.Configure(ctx); err != nil {
		t.Fatal(err)
	}
	feed, err := testCreateSharedLiveTextFeed(fixture.store.Adapter(), options)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	relay := make(chan error, 1)
	go func() { relay <- feed.Relay(ctx) }()
	app := NewApplication()
	streamOptions := defaultEventStreamOptions()
	streamOptions.HeartbeatInterval = 0
	app.GetResult("/", func(c *Context) error { return feed.Stream(c, streamOptions) })
	server := httptest.NewServer(app.Native())
	defer server.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("stream status = %d", response.StatusCode)
	}
	reader := bufio.NewReader(response.Body)
	readUntil := func(want string) {
		t.Helper()
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatalf("reading %q: %v", want, err)
			}
			if line == want {
				return
			}
		}
	}
	readUntil(": connected\n")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runChild := func(action string) {
		t.Helper()
		command := exec.CommandContext(ctx, executable, "-test.run=^TestSharedLiveFeedAcrossProcesses$")
		command.Env = append(os.Environ(), childAction+"="+action, childDB+"="+fixture.source)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("child %s: %v\n%s", action, err, output)
		}
	}
	runChild("publish")
	readUntil("data: \"half\"\n")
	runChild("finish")
	remaining, err := io.ReadAll(reader)
	if err != nil || string(remaining) != "\nevent: progress\ndata: \"done\"\n\n" {
		select {
		case relayErr := <-relay:
			t.Fatalf("terminal stream = %q, error %v, relay result %v", remaining, err, relayErr)
		default:
			t.Fatalf("terminal stream = %q, error %v while relay still running", remaining, err)
		}
	}
	expectFeedStopped(t, relay, nil)
	closed := httptest.NewRecorder()
	app.Native().ServeHTTP(closed, httptest.NewRequest(http.MethodGet, "/", nil))
	if closed.Code != http.StatusNoContent {
		t.Fatalf("reconnection after finish: %d", closed.Code)
	}
}

func TestSharedLiveFeedValidatesSharedRecordsAndOptions(t *testing.T) {
	ctx := context.Background()
	store, err := createMemoryCacheStore(8)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cache := store.Adapter()
	options := sharedFeedTestOptions()
	if _, err := testCreateSharedLiveTextFeed(CacheStore{}, options); err == nil {
		t.Fatal("accepted missing cache callbacks")
	}
	for _, invalid := range []SharedLiveFeedOptions{
		{Key: "bad\nkey", PollInterval: time.Second, Ttl: time.Minute},
		{Key: "job", PollInterval: time.Millisecond, Ttl: time.Minute},
		{Key: "job", PollInterval: time.Second, Ttl: time.Second},
		{Key: "job", PollInterval: time.Second, Ttl: time.Minute, MaxSubscribers: 257},
	} {
		if _, err := testCreateSharedLiveTextFeed(cache, invalid); err == nil {
			t.Fatalf("accepted invalid options %+v", invalid)
		}
	}
	for _, record := range []string{
		"", "v2:open:null", "v1:open:" + strings.Repeat("x", 65001), "v1:open:{]",
		"v1:open:{\n\"a\":2}", "v1:open:\"\xff\"",
	} {
		if err := cache.Put(ctx, "kranbelk.live-feed", options.Key, record, options.Ttl); err != nil {
			t.Fatal(err)
		}
		feed, err := testCreateSharedLiveTextFeed(cache, options)
		if err != nil {
			t.Fatal(err)
		}
		if err := feed.Relay(ctx); err == nil {
			t.Fatalf("relay accepted malformed record of %d bytes", len(record))
		}
		feed.Close()
	}
	cache.Get = func(context.Context, string, string) (*CacheRead, error) { return nil, nil }
	feed, err := testCreateSharedLiveTextFeed(cache, options)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	if err := feed.Relay(ctx); err == nil || !strings.Contains(err.Error(), "no result") {
		t.Fatalf("missing cache descriptor: %v", err)
	}
	if err := testPublishSharedLiveText(feed, ctx, strings.Repeat("x", 64999)); err == nil {
		t.Fatal("accepted oversized JSON")
	}
	if err := testPublishSharedLiveText(feed, ctx, strings.Repeat("x", 64998)); err != nil {
		t.Fatalf("rejected exact 65000 byte JSON: %v", err)
	}
	if err := testPublishSharedRawJSON(cache, options, ctx, []byte("invalid JSON\n")); err == nil {
		t.Fatal("invalid publisher input reached the shared cache")
	}
}

func TestSharedLiveFeedRelayAndWriterLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	options := sharedFeedTestOptions()
	options.PollInterval = time.Second
	entered := make(chan struct{}, 1)
	relays := make(chan error, 1)
	storageError := errors.New("shared cache unavailable")
	var saved string
	var allowWrite bool
	cache := CacheStore{
		Get: func(ctx context.Context, namespace, key string) (*CacheRead, error) {
			entered <- struct{}{}
			<-ctx.Done()
			return nil, ctx.Err()
		},
		Put: func(ctx context.Context, namespace, key, value string, ttl time.Duration) error {
			if !allowWrite {
				return storageError
			}
			saved = value
			return nil
		},
	}
	feed, err := testCreateSharedLiveTextFeed(cache, options)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	if err := testFinishSharedLiveText(feed, ctx, "end"); !errors.Is(err, storageError) {
		t.Fatalf("finish failure = %v", err)
	}
	allowWrite = true
	if err := testFinishSharedLiveText(feed, ctx, "end"); err != nil {
		t.Fatal(err)
	}
	if err := testPublishSharedLiveText(feed, ctx, "late"); err == nil || saved != `v1:final:"end"` {
		t.Fatalf("post-finish write = %v, stored %q", err, saved)
	}
	go func() { relays <- feed.Relay(ctx) }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("relay did not try to read")
	}
	if err := feed.Relay(ctx); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("second relay = %v", err)
	}
	expectFeedStopped(t, relays, context.DeadlineExceeded)
	go func() { relays <- feed.Relay(ctx) }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("retry did not try to read")
	}
	feed.Close()
	expectFeedStopped(t, relays, nil)
	if err := feed.Relay(ctx); err != nil {
		t.Fatalf("closed feed started a new relay: %v", err)
	}
}

func TestSharedLiveFeedCancellationBeforeAndDuringPoll(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	stopCause := errors.New("stop shared feed")
	defer cancel(stopCause)
	options := sharedFeedTestOptions()
	store, err := createMemoryCacheStore(4)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cache := store.Adapter()
	cache.Get = func(context.Context, string, string) (*CacheRead, error) {
		cancel(stopCause)
		return NewCacheRead(`v1:open:"stale"`, true), nil
	}
	feed, err := testCreateSharedLiveTextFeed(cache, options)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	if err := feed.Relay(ctx); !errors.Is(err, context.Canceled) || feed.last != "" {
		t.Fatalf("feed accepted a record after cancellation: %v, record %q", err, feed.last)
	}
	if err := feed.Relay(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled relay = %v", err)
	}
	if _, err := feed.refresh(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled read = %v", err)
	}
	if err := testPublishSharedLiveText(feed, ctx, "late"); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled publish = %v", err)
	}
}

func TestSharedLiveFeedWaitingRelayStops(t *testing.T) {
	for _, closed := range []bool{false, true} {
		deadline, stopDeadline := context.WithTimeout(context.Background(), 3*time.Second)
		ctx, cancel := context.WithCancelCause(deadline)
		options := sharedFeedTestOptions()
		options.PollInterval = time.Minute
		polled := make(chan struct{}, 1)
		cache := CacheStore{
			Get: func(query context.Context, namespace, key string) (*CacheRead, error) {
				context.AfterFunc(query, func() { polled <- struct{}{} })
				return NewCacheRead("", false), nil
			},
			Put: func(context.Context, string, string, string, time.Duration) error { return nil },
		}
		feed, err := testCreateSharedLiveTextFeed(cache, options)
		if err != nil {
			stopDeadline()
			t.Fatal(err)
		}
		result := make(chan error, 1)
		go func() { result <- feed.Relay(ctx) }()
		select {
		case <-polled:
		case <-deadline.Done():
			t.Fatal("relay did not finish the initial poll")
		}
		if closed {
			feed.Close()
			expectFeedStopped(t, result, nil)
		} else {
			cause := errors.New("stop waiting relay")
			cancel(cause)
			expectFeedStopped(t, result, cause)
			feed.Close()
		}
		cancel(nil)
		stopDeadline()
	}
}

func TestSharedLiveFeedRetiresOnExpiryOrIdenticalFinalState(t *testing.T) {
	for _, action := range []string{"expire", "finish"} {
		t.Run(action, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			store, err := createFakeCacheStore(4, time.Unix(1000, 0))
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			options := sharedFeedTestOptions()
			feed, err := testCreateSharedLiveTextFeed(store.Adapter(), options)
			if err != nil {
				t.Fatal(err)
			}
			defer feed.Close()
			if err := testPublishSharedLiveText(feed, ctx, "latest"); err != nil {
				t.Fatal(err)
			}
			relay := make(chan error, 1)
			go func() { relay <- feed.Relay(ctx) }()
			app := NewApplication()
			streamOptions := defaultEventStreamOptions()
			streamOptions.HeartbeatInterval = 0
			done := make(chan error, 1)
			app.GetResult("/", func(c *Context) error {
				err := feed.Stream(c, streamOptions)
				done <- err
				return err
			})
			writer := &feedRecorder{streamRecorder: newStreamRecorder(), frames: make(chan string, 3)}
			go app.Native().ServeHTTP(writer, httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx))
			expectFeedFrame(t, writer.frames, ": connected\n\n")
			expectFeedFrame(t, writer.frames, "event: progress\ndata: \"latest\"\n\n")
			if action == "expire" {
				if err := store.Advance(options.Ttl); err != nil {
					t.Fatal(err)
				}
			} else if err := testFinishSharedLiveText(feed, ctx, "latest"); err != nil {
				t.Fatal(err)
			}
			expectFeedStopped(t, relay, nil)
			expectFeedStopped(t, done, nil)
			select {
			case frame := <-writer.frames:
				t.Fatalf("shutdown repeated the last frame %q", frame)
			default:
			}
		})
	}
}
