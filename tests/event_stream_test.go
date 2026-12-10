package kranbelk

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type streamRecorder struct {
	*httptest.ResponseRecorder
	deadlines     []time.Time
	deadlineError error
	resetError    error
	flushError    error
	writeError    error
	flushes       int
	failOnFlush   int
	shortWrite    bool
}

func newStreamRecorder() *streamRecorder {
	return &streamRecorder{ResponseRecorder: httptest.NewRecorder()}
}

func (w *streamRecorder) SetWriteDeadline(deadline time.Time) error {
	w.deadlines = append(w.deadlines, deadline)
	if deadline.IsZero() {
		return w.resetError
	}
	return w.deadlineError
}

func (w *streamRecorder) FlushError() error {
	w.flushes++
	if w.flushes == w.failOnFlush {
		return w.flushError
	}
	w.ResponseRecorder.Flush()
	return nil
}

func (w *streamRecorder) WriteString(value string) (int, error) {
	if w.writeError != nil {
		return 0, w.writeError
	}
	if w.shortWrite {
		return len(value) - 1, nil
	}
	return w.ResponseRecorder.WriteString(value)
}

func TestEventStreamFramesAndResponseOwnership(t *testing.T) {
	app := NewApplication()
	options := defaultEventStreamOptions()
	options.HeartbeatInterval = 0
	var retained *EventStream
	var failure error
	app.GetResult("/events", func(c *Context) error {
		c.SetHeader("Content-Type", "application/json")
		c.SetHeader("Content-Length", "42")
		failure = c.StreamEvents(options, func(stream *EventStream) error {
			retained = stream
			if stream.LastEventID() != "job:17" {
				return errors.New("lost resume ID")
			}
			if err := testSendEventProgress(stream, "progress", "job:18"); err != nil {
				return err
			}
			return testSendEventText(stream, "", "done")
		})
		return failure
	})
	req := httptest.NewRequest(http.MethodGet, "/events", nil)
	req.Header.Set("Last-Event-ID", "job:17")
	ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	writer := newStreamRecorder()
	app.Native().ServeHTTP(writer, req.WithContext(ctx))
	if failure != nil || retained == nil {
		t.Fatalf("opening stream = %v", failure)
	}
	want := ": connected\n\nid: job:18\nevent: progress\ndata: {\"processed\":2,\"note\":\"完了\\n\\rid: fake\"}\n\ndata: \"done\"\n\n"
	if writer.Code != 200 || writer.Body.String() != want || writer.flushes != 3 {
		t.Fatalf("status = %d, flushes = %d, stream = %q", writer.Code, writer.flushes, writer.Body)
	}
	for key, value := range map[string]string{
		"Content-Type": "text/event-stream", "Content-Length": "", "Connection": "",
		"Cache-Control": "no-store, no-transform", "X-Accel-Buffering": "no",
	} {
		if got := writer.Header().Get(key); got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}
	}
	if len(writer.deadlines) != 6 {
		t.Fatalf("deadline calls = %v", writer.deadlines)
	}
	for index := 0; index < len(writer.deadlines); index += 2 {
		if !writer.deadlines[index].Equal(deadline) || !writer.deadlines[index+1].IsZero() {
			t.Fatalf("frame did not use or release parent deadline: %v", writer.deadlines)
		}
	}
	if err := testSendEventText(retained, "", "late"); !errors.Is(err, context.Canceled) {
		t.Fatalf("retained stream = %v", err)
	}
}

func TestEventStreamRejectsAmbiguousIDsAndInvalidFrames(t *testing.T) {
	app := NewApplication()
	options := defaultEventStreamOptions()
	options.HeartbeatInterval = 0
	calls := 0
	var frameErr error
	app.GetResult("/events", func(c *Context) error {
		return c.StreamEvents(options, func(stream *EventStream) error {
			calls++
			switch c.Query("case") {
			case "name":
				frameErr = testSendEventText(stream, "progress\nid: forged", "hidden")
			case "id":
				frameErr = testSendEventProgress(stream, "progress", "id\r\ndata: forged")
			case "size":
				frameErr = testSendEventText(stream, "", strings.Repeat("x", 1048575))
			case "json":
				frameErr = testSendEventRawJSON(stream, []byte("not json"))
			}
			return frameErr
		})
	})
	for _, values := range [][]string{{"one", "two"}, {"one,two"}, {""}, {strings.Repeat("x", 129)}} {
		req := httptest.NewRequest(http.MethodGet, "/events", nil)
		req.Header["Last-Event-Id"] = values
		writer := newStreamRecorder()
		app.Native().ServeHTTP(writer, req)
		if writer.Code != 400 || writer.Body.String() != `{"error":"invalid_last_event_id"}` || calls != 0 || writer.flushes != 0 {
			t.Fatalf("invalid resume values %q reached stream: %d %s", values, writer.Code, writer.Body)
		}
	}
	for _, name := range []string{"name", "id", "size", "json"} {
		writer := newStreamRecorder()
		app.Native().ServeHTTP(writer, httptest.NewRequest(http.MethodGet, "/events?case="+name, nil))
		if frameErr == nil || writer.Code != 200 || writer.Body.String() != ": connected\n\n" {
			t.Fatalf("invalid %s escaped: %d %q %v", name, writer.Code, writer.Body, frameErr)
		}
	}
}

func TestEventStreamWriteFailuresCancelProduction(t *testing.T) {
	cause := errors.New("underlying transport failure")
	for _, phase := range []string{"deadline", "short", "write", "flush", "reset", "heartbeat"} {
		t.Run(phase, func(t *testing.T) {
			writer := newStreamRecorder()
			want := cause
			options := defaultEventStreamOptions()
			options.HeartbeatInterval = 0
			options.MaxDuration = time.Second
			switch phase {
			case "deadline":
				writer.deadlineError = cause
			case "short":
				writer.shortWrite = true
				want = io.ErrShortWrite
			case "write":
				writer.writeError = cause
			case "flush":
				writer.flushError, writer.failOnFlush = cause, 1
			case "reset":
				writer.resetError = cause
			case "heartbeat":
				writer.flushError, writer.failOnFlush = cause, 2
				options.HeartbeatInterval = 10 * time.Millisecond
			}
			called := false
			var result error
			app := NewApplication()
			app.GetResult("/", func(c *Context) error {
				result = c.StreamEvents(options, func(stream *EventStream) error {
					called = true
					<-stream.Context().Done()
					return nil
				})
				return result
			})
			app.Native().ServeHTTP(writer, httptest.NewRequest(http.MethodGet, "/", nil))
			if !errors.Is(result, want) || called != (phase == "heartbeat") {
				t.Fatalf("failure = %v, producer entered = %v", result, called)
			}
			if phase == "deadline" && (writer.Code != 500 || writer.Header().Get("Content-Type") != "application/json; charset=utf-8") {
				t.Fatalf("preflight failure committed an event stream: %d %v", writer.Code, writer.Header())
			}
		})
	}
}

type nonUnwrappingStreamWriter struct{ gin.ResponseWriter }
type invalidUnwrappingStreamWriter struct{ gin.ResponseWriter }

func (invalidUnwrappingStreamWriter) Unwrap() int { return 0 }

func TestEventStreamPreflightAndLifetime(t *testing.T) {
	for _, scenario := range []string{"method", "callback", "limits", "started", "canceled", "no-unwrap", "bad-unwrap", "no-flush", "lifetime"} {
		t.Run(scenario, func(t *testing.T) {
			app := NewApplication()
			options := defaultEventStreamOptions()
			options.HeartbeatInterval = 0
			method := http.MethodGet
			if scenario == "method" {
				method = http.MethodPost
			}
			called := false
			produce := func(stream *EventStream) error {
				called = true
				<-stream.Context().Done()
				return context.Cause(stream.Context())
			}
			var failure error
			app.HandleResult(method, "/", func(c *Context) error {
				switch scenario {
				case "callback":
					produce = nil
				case "limits":
					options.HeartbeatInterval = -time.Second
				case "started":
					c.Text(409, "already sent")
				case "no-unwrap":
					c.Native().Writer = nonUnwrappingStreamWriter{c.Native().Writer}
				case "bad-unwrap":
					c.Native().Writer = invalidUnwrappingStreamWriter{c.Native().Writer}
				case "lifetime":
					options.MaxDuration = 20 * time.Millisecond
				}
				failure = c.StreamEvents(options, produce)
				return failure
			})
			req := httptest.NewRequest(method, "/", nil)
			if scenario == "canceled" {
				ctx, cancel := context.WithCancel(req.Context())
				cancel()
				req = req.WithContext(ctx)
			}
			var writer http.ResponseWriter = newStreamRecorder()
			if scenario == "no-flush" {
				writer = httptest.NewRecorder()
			}
			app.Native().ServeHTTP(writer, req)
			if failure == nil || called != (scenario == "lifetime") {
				t.Fatalf("unexpected stream opening: %v, called %v", failure, called)
			}
			if scenario == "lifetime" && !errors.Is(failure, context.DeadlineExceeded) {
				t.Fatalf("stream lifetime = %v", failure)
			}
		})
	}
}

func TestEventStreamRealHTTPLifetimeAndDisconnect(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		name := "http1"
		if h2 {
			name = "http2"
		}
		t.Run(name, func(t *testing.T) {
			app := NewApplication()
			options := defaultEventStreamOptions()
			options.HeartbeatInterval = 20 * time.Millisecond
			options.MaxDuration = 5 * time.Second
			gone := make(chan error, 1)
			app.GetResult("/", func(c *Context) error {
				return c.StreamEvents(options, func(stream *EventStream) error {
					timer := time.NewTimer(400 * time.Millisecond)
					defer timer.Stop()
					select {
					case <-stream.Context().Done():
						return stream.Context().Err()
					case <-timer.C:
					}
					if err := testSendEventText(stream, "", "finished"); err != nil {
						return err
					}
					<-stream.Context().Done()
					gone <- stream.Context().Err()
					return nil
				})
			})
			server := httptest.NewUnstartedServer(app.Native())
			server.Config.WriteTimeout = 250 * time.Millisecond
			if h2 {
				server.EnableHTTP2 = true
				server.StartTLS()
			} else {
				server.Start()
			}
			defer server.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != 200 || (resp.ProtoMajor == 2) != h2 {
				t.Fatalf("unexpected response %d over %s", resp.StatusCode, resp.Proto)
			}
			reader := bufio.NewReader(resp.Body)
			seenHeartbeat := false
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					t.Fatal(err)
				}
				if line == ": keep-alive\n" {
					seenHeartbeat = true
				}
				if line == "data: \"finished\"\n" {
					break
				}
			}
			if !seenHeartbeat {
				t.Fatal("no heartbeat while the producer was waiting")
			}
			cancel()
			select {
			case err := <-gone:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("disconnect = %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("client disconnected without stopping producer")
			}
		})
	}
}
