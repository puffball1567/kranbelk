package kranbelk

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type feedRecorder struct {
	*streamRecorder
	frames chan string
	block  <-chan struct{}
}

func (w *feedRecorder) WriteString(value string) (int, error) {
	select {
	case w.frames <- value:
	default:
		return 0, errors.New("unexpected backlog of writer calls")
	}
	if w.block != nil && strings.HasPrefix(value, "event:") {
		<-w.block
		w.block = nil
	}
	return w.streamRecorder.WriteString(value)
}

func expectFeedFrame(t *testing.T, frames <-chan string, want string) {
	t.Helper()
	select {
	case frame := <-frames:
		if frame != want {
			t.Fatalf("frame = %q, want %q", frame, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %q", want)
	}
}

func expectFeedStopped(t *testing.T, result <-chan error, want error) {
	t.Helper()
	select {
	case err := <-result:
		if !errors.Is(err, want) {
			t.Fatalf("feed stopped with %v, want %v", err, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("feed did not stop")
	}
}

func TestLiveFeedSlowSubscriberReceivesLatestWithoutHoldingPublisher(t *testing.T) {
	feed, err := testCreateLiveTextFeed("progress", 2)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	if err := testPublishLiveText(feed, "initial"); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	app := NewApplication()
	options := defaultEventStreamOptions()
	options.HeartbeatInterval = 0
	options.MaxDuration = 5 * time.Second
	results := make(chan error, 2)
	app.GetResult("/events", func(c *Context) error {
		err := feed.Stream(c, options)
		results <- err
		return err
	})
	slow := &feedRecorder{streamRecorder: newStreamRecorder(), frames: make(chan string, 4), block: release}
	fast := &feedRecorder{streamRecorder: newStreamRecorder(), frames: make(chan string, 4)}
	go app.Native().ServeHTTP(slow, httptest.NewRequest(http.MethodGet, "/events", nil))
	expectFeedFrame(t, slow.frames, ": connected\n\n")
	expectFeedFrame(t, slow.frames, "event: progress\ndata: \"initial\"\n\n")
	go app.Native().ServeHTTP(fast, httptest.NewRequest(http.MethodGet, "/events", nil))
	expectFeedFrame(t, fast.frames, ": connected\n\n")
	expectFeedFrame(t, fast.frames, "event: progress\ndata: \"initial\"\n\n")

	published := make(chan error, 1)
	go func() { published <- testPublishLiveText(feed, "middle") }()
	expectFeedStopped(t, published, nil)
	expectFeedFrame(t, fast.frames, "event: progress\ndata: \"middle\"\n\n")
	if err := testPublishLiveText(feed, "final"); err != nil {
		t.Fatal(err)
	}
	feed.Close()
	expectFeedFrame(t, fast.frames, "event: progress\ndata: \"final\"\n\n")
	expectFeedStopped(t, results, nil)
	unblock()
	expectFeedFrame(t, slow.frames, "event: progress\ndata: \"final\"\n\n")
	expectFeedStopped(t, results, nil)
	if err := testPublishLiveText(feed, "late"); err == nil {
		t.Fatal("published after close")
	}
	stopped := httptest.NewRecorder()
	app.Native().ServeHTTP(stopped, httptest.NewRequest(http.MethodGet, "/events", nil))
	if stopped.Code != http.StatusNoContent || stopped.Body.Len() != 0 || stopped.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("closed feed returned %d %s %v", stopped.Code, stopped.Body, stopped.Header())
	}
}

func TestLiveFeedCapacityReleasesOnCancellationAndSSERejection(t *testing.T) {
	feed, err := testCreateLiveTextFeed("", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	app := NewApplication()
	options := defaultEventStreamOptions()
	options.HeartbeatInterval = 0
	options.MaxDuration = 5 * time.Second
	ends := make(chan error, 4)
	app.GetResult("/", func(c *Context) error {
		err := feed.Stream(c, options)
		ends <- err
		return err
	})
	malformed := httptest.NewRequest(http.MethodGet, "/", nil)
	malformed.Header.Set("Last-Event-ID", "not,valid")
	refusal := httptest.NewRecorder()
	app.Native().ServeHTTP(refusal, malformed)
	if refusal.Code != http.StatusBadRequest {
		t.Fatalf("malformed EventSource request returned %d", refusal.Code)
	}
	expectFeedStopped(t, ends, nil)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	active := &feedRecorder{streamRecorder: newStreamRecorder(), frames: make(chan string, 2)}
	go app.Native().ServeHTTP(active, httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx))
	expectFeedFrame(t, active.frames, ": connected\n\n")
	atCapacity := httptest.NewRecorder()
	app.Native().ServeHTTP(atCapacity, httptest.NewRequest(http.MethodGet, "/", nil))
	if atCapacity.Code != http.StatusServiceUnavailable || atCapacity.Body.String() != `{"error":"live_feed_at_capacity"}` {
		t.Fatalf("capacity returned %d %s", atCapacity.Code, atCapacity.Body)
	}
	expectFeedStopped(t, ends, nil)
	cancel()
	expectFeedStopped(t, ends, context.Canceled)

	replacement := &feedRecorder{streamRecorder: newStreamRecorder(), frames: make(chan string, 2)}
	go app.Native().ServeHTTP(replacement, httptest.NewRequest(http.MethodGet, "/", nil))
	expectFeedFrame(t, replacement.frames, ": connected\n\n")
	feed.Close()
	expectFeedStopped(t, ends, nil)
}

func TestLiveFeedBounds(t *testing.T) {
	for _, options := range []struct {
		name string
		max  int
	}{{"progress", 0}, {"progress", 257}, {"progress\ndata: injected", 1}} {
		if _, err := testCreateLiveTextFeed(options.name, options.max); err == nil {
			t.Fatalf("accepted invalid feed configuration %+v", options)
		}
	}
	feed, err := testCreateLiveTextFeed("", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	// Each quoted string frame adds ten bytes for data framing and JSON quotes.
	if err := testPublishLiveText(feed, strings.Repeat("x", 65536-10)); err != nil {
		t.Fatalf("rejected exact 64 KiB frame: %v", err)
	}
	if err := testPublishLiveText(feed, strings.Repeat("x", 65536-9)); err == nil {
		t.Fatal("accepted oversized frame")
	}
	for _, id := range []string{"", "complete\ndata: injected"} {
		if err := testFinishLiveText(feed, "result", id); err == nil {
			t.Fatalf("accepted invalid final event ID %q", id)
		}
	}
	if err := testFinishLiveText(feed, strings.Repeat("x", 65536-10), "complete"); err == nil {
		t.Fatal("final frame limit ignored its event ID")
	}
	if err := testFinishLiveText(feed, "result", "complete"); err != nil {
		t.Fatalf("rejected valid terminal snapshot: %v", err)
	}
	if err := testFinishLiveText(feed, "replacement", "other"); err == nil {
		t.Fatal("replaced the terminal snapshot")
	}
	app := NewApplication()
	app.GetResult("/", func(c *Context) error { return feed.Stream(c, defaultEventStreamOptions()) })
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Add("Last-Event-ID", "complete")
	request.Header.Add("Last-Event-ID", "other")
	duplicate := httptest.NewRecorder()
	app.Native().ServeHTTP(duplicate, request)
	if duplicate.Code != http.StatusBadRequest {
		t.Fatalf("duplicate Last-Event-ID returned %d", duplicate.Code)
	}
}

func TestLiveFeedBatchProgressOverHTTP(t *testing.T) {
	feed, err := testCreateLiveProgressFeed(2)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	app := NewApplication()
	options := defaultEventStreamOptions()
	options.HeartbeatInterval = 0
	app.GetResult("/events", func(c *Context) error { return feed.Stream(c, options) })
	server := httptest.NewServer(app.Native())
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var streams []*bufio.Reader
	for i := 0; i < 2; i++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/events", nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "text/event-stream" {
			t.Fatalf("subscriber returned %d %v", response.StatusCode, response.Header)
		}
		streams = append(streams, bufio.NewReader(response.Body))
	}
	issued := 0
	err = testRunLiveIntBatch(ctx, BatchOptions{ChunkSize: 1, Parallelism: 4}, func(context.Context, int) ([]int, error) {
		if issued == 32 {
			return nil, nil
		}
		issued++
		return []int{issued}, nil
	}, func(context.Context, []int) error { return nil }, feed)
	if err != nil {
		t.Fatal(err)
	}
	feed.Close()
	for _, stream := range streams {
		payload, err := io.ReadAll(stream)
		if err != nil {
			t.Fatal(err)
		}
		want := "event: progress\ndata: {\"completedChunks\":32,\"completedItems\":32}\n\n"
		if !strings.HasSuffix(string(payload), want) || strings.Count(string(payload), want) != 1 {
			t.Fatalf("subscriber lost or repeated final progress in %q", payload)
		}
	}
}
