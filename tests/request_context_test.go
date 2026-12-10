package kranbelk

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type requestContextKey struct{}

func TestRequestTimeoutScopeErrorOutcomeMatrix(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		for _, custom := range []bool{false, true} {
			for _, outcome := range []string{"success", "deadline", "business", "canceled", "expired"} {
				t.Run(fmt.Sprintf("group=%t/custom=%t/%s", grouped, custom, outcome), func(t *testing.T) {
					app := NewApplication()
					errorCalls, handlerCalls := 0, 0
					business := errors.New("private business error")
					if custom {
						app.OnError(func(ctx *Context, err error) {
							errorCalls++
							want := business
							if outcome == "canceled" {
								want = context.Canceled
							}
							if !errors.Is(err, want) {
								t.Errorf("error = %v, want %v", err, want)
							}
							ctx.Text(409, "handled")
						})
					}
					handler := func(ctx *Context) error {
						handlerCalls++
						if ctx.RequestContext().Value(requestContextKey{}) != "value" {
							t.Error("parent value lost")
						}
						if ctx.CheckCanceled() != nil {
							t.Error("fresh context canceled")
						}
						switch outcome {
						case "deadline":
							<-ctx.RequestContext().Done()
							ctx.Status(202) // Status alone has not committed the response.
							return ctx.CheckCanceled()
						case "business":
							return business
						default:
							ctx.Status(204)
							return nil
						}
					}
					path := "/inside"
					if grouped {
						group := app.Group("/api")
						if err := group.RequestTimeout(10 * time.Millisecond); err != nil {
							t.Fatal(err)
						}
						group.GetResult(path, handler)
						path = "/api" + path
						app.Get("/outside", func(ctx *Context) {
							if _, ok := ctx.RequestContext().Deadline(); ok {
								t.Error("group leaked deadline")
							}
							ctx.Status(204)
						})
					} else {
						if err := app.RequestTimeout(10 * time.Millisecond); err != nil {
							t.Fatal(err)
						}
						app.GetResult(path, handler)
					}
					parent := context.WithValue(context.Background(), requestContextKey{}, "value")
					if outcome == "canceled" {
						var cancel context.CancelFunc
						parent, cancel = context.WithCancel(parent)
						cancel()
					}
					if outcome == "expired" {
						var cancel context.CancelFunc
						parent, cancel = context.WithDeadline(parent, time.Now().Add(-time.Second))
						defer cancel()
					}
					response := httptest.NewRecorder()
					app.Native().ServeHTTP(response, httptest.NewRequest("GET", path, nil).WithContext(parent))
					wantStatus, wantBody, wantErrors, wantCalls := 204, "", 0, 1
					switch outcome {
					case "deadline", "expired":
						wantStatus, wantBody = 504, `{"error":"request_timeout"}`
					case "business", "canceled":
						wantStatus, wantBody = 500, `{"error":"internal_server_error"}`
						if custom {
							wantStatus, wantBody, wantErrors = 409, "handled", 1
						}
					}
					if outcome == "canceled" || outcome == "expired" {
						wantCalls = 0
					}
					if response.Code != wantStatus || response.Body.String() != wantBody || errorCalls != wantErrors || handlerCalls != wantCalls {
						t.Fatalf("response=%d %q errors=%d calls=%d, want=%d %q errors=%d calls=%d", response.Code, response.Body.String(), errorCalls, handlerCalls, wantStatus, wantBody, wantErrors, wantCalls)
					}
					if grouped && performRequest(app, "GET", "/outside", "", nil).Code != 204 {
						t.Fatal("outside route affected")
					}
				})
			}
		}
	}
}

func TestRequestTimeoutConfigurationAndCleanup(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		for _, duration := range []time.Duration{-1, 0, time.Hour} {
			t.Run(fmt.Sprintf("group=%t/duration=%s", grouped, duration), func(t *testing.T) {
				app := NewApplication()
				var captured context.Context
				handler := func(ctx *Context) { captured = ctx.RequestContext(); ctx.Status(204) }
				var err error
				path := "/"
				if grouped {
					group := app.Group("/api")
					err = group.RequestTimeout(duration)
					group.Get("/", handler)
					path = "/api/"
				} else {
					err = app.RequestTimeout(duration)
					app.Get("/", handler)
				}
				if (err != nil) != (duration <= 0) {
					t.Fatalf("configuration error=%v", err)
				}
				parent, cancel := context.WithCancel(context.Background())
				defer cancel()
				recorder := httptest.NewRecorder()
				app.Native().ServeHTTP(recorder, httptest.NewRequest("GET", path, nil).WithContext(parent))
				if recorder.Code != 204 || parent.Err() != nil {
					t.Fatal("request or parent changed")
				}
				if duration > 0 {
					if captured.Err() != context.Canceled {
						t.Fatal("timer context not released")
					}
				} else if captured != parent {
					t.Fatal("invalid configuration registered middleware")
				}
			})
		}
	}
}

func TestCheckCanceledDoesNotWriteOrAbort(t *testing.T) {
	for _, state := range []string{"active", "canceled", "expired"} {
		t.Run(state, func(t *testing.T) {
			parent := context.Background()
			var want error
			if state == "canceled" {
				var cancel context.CancelFunc
				parent, cancel = context.WithCancel(parent)
				cancel()
				want = context.Canceled
			}
			if state == "expired" {
				var cancel context.CancelFunc
				parent, cancel = context.WithDeadline(parent, time.Now().Add(-time.Second))
				defer cancel()
				want = context.DeadlineExceeded
			}
			native, _ := gin.CreateTestContext(httptest.NewRecorder())
			native.Request = httptest.NewRequest("GET", "/", nil).WithContext(parent)
			ctx := NewContext(native)
			if ctx.RequestContext() != parent || ctx.CheckCanceled() != want || native.Writer.Written() || native.IsAborted() {
				t.Fatal("context identity, error or response changed")
			}
		})
	}
}

func TestRequestTimeoutCooperativeCommittedMatrix(t *testing.T) {
	for _, committed := range []bool{false, true} {
		for _, returnedError := range []bool{false, true} {
			t.Run(fmt.Sprintf("committed=%t/error=%t", committed, returnedError), func(t *testing.T) {
				app := NewApplication()
				app.RequestTimeout(5 * time.Millisecond)
				app.GetResult("/", func(ctx *Context) error {
					if committed {
						ctx.Text(202, "accepted")
					}
					<-ctx.RequestContext().Done()
					if returnedError {
						return ctx.CheckCanceled()
					}
					return nil
				})
				response := performRequest(app, "GET", "/", "", nil)
				wantStatus, wantBody := 504, `{"error":"request_timeout"}`
				if committed {
					wantStatus, wantBody = 202, "accepted"
				}
				if response.Code != wantStatus || response.Body.String() != wantBody {
					t.Fatalf("response=%d %q", response.Code, response.Body.String())
				}
			})
		}
	}
}

func TestRequestTimeoutEarliestDeadline(t *testing.T) {
	for _, earlier := range []string{"application", "group", "parent"} {
		t.Run(earlier, func(t *testing.T) {
			app := NewApplication()
			appDuration, groupDuration, parentDuration := 3*time.Hour, 3*time.Hour, 3*time.Hour
			switch earlier {
			case "application":
				appDuration = time.Hour
			case "group":
				groupDuration = time.Hour
			case "parent":
				parentDuration = time.Hour
			}
			app.RequestTimeout(appDuration)
			group := app.Group("/api")
			group.RequestTimeout(groupDuration)
			parent, cancel := context.WithTimeout(context.Background(), parentDuration)
			defer cancel()
			start := time.Now()
			group.Get("/", func(ctx *Context) {
				deadline, ok := ctx.RequestContext().Deadline()
				if !ok || deadline.Before(start.Add(time.Hour-time.Second)) || deadline.After(time.Now().Add(time.Hour+time.Second)) {
					t.Errorf("deadline=%v", deadline)
				}
				if earlier == "parent" {
					expected, _ := parent.Deadline()
					if deadline != expected {
						t.Error("parent deadline changed")
					}
				}
				ctx.Status(204)
			})
			app.Native().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/", nil).WithContext(parent))
		})
	}
}

func TestRequestTimeoutConcurrentIsolation(t *testing.T) {
	app := NewApplication()
	app.RequestTimeout(time.Hour)
	app.Get("/", func(ctx *Context) { ctx.Text(200, ctx.RequestContext().Value(requestContextKey{}).(string)) })
	var workers sync.WaitGroup
	for index := 0; index < 32; index++ {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			value := fmt.Sprint(index)
			parent := context.WithValue(context.Background(), requestContextKey{}, value)
			response := httptest.NewRecorder()
			app.Native().ServeHTTP(response, httptest.NewRequest("GET", "/", nil).WithContext(parent))
			if response.Code != 200 || response.Body.String() != value || parent.Err() != nil {
				t.Errorf("request %d not isolated", index)
			}
		}(index)
	}
	workers.Wait()
}

func TestRequestContextClientDisconnect(t *testing.T) {
	app := NewApplication()
	app.RequestTimeout(3 * time.Second)
	entered, observed := make(chan struct{}), make(chan error, 1)
	app.GetResult("/", func(ctx *Context) error {
		close(entered)
		<-ctx.RequestContext().Done()
		err := ctx.CheckCanceled()
		observed <- err
		return err
	})
	server := httptest.NewServer(app.Native())
	defer server.Close()
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, _ := http.NewRequestWithContext(parent, "GET", server.URL, nil)
	finished := make(chan error, 1)
	go func() {
		response, err := server.Client().Do(request)
		if response != nil {
			response.Body.Close()
		}
		finished <- err
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("handler did not start")
	}
	cancel()
	select {
	case err := <-observed:
		if err != context.Canceled {
			t.Fatalf("service error=%v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("disconnect not propagated")
	}
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("client error=%v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("client did not stop")
	}
}

func TestRequestContextDownstreamHTTPDeadline(t *testing.T) {
	upstreamEntered, upstreamStopped := make(chan struct{}), make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		close(upstreamEntered)
		select {
		case <-request.Context().Done():
		case <-time.After(3 * time.Second):
			t.Error("upstream request did not cancel")
		}
		close(upstreamStopped)
	}))
	defer upstream.Close()
	upstream.Client().Timeout = 3 * time.Second
	app := NewApplication()
	app.RequestTimeout(100 * time.Millisecond)
	app.GetResult("/", func(ctx *Context) error {
		request, err := http.NewRequestWithContext(ctx.RequestContext(), "GET", upstream.URL, nil)
		if err != nil {
			return err
		}
		response, err := upstream.Client().Do(request)
		if response != nil {
			response.Body.Close()
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("downstream error=%v", err)
		}
		return err
	})
	response := performRequest(app, "GET", "/", "", nil)
	if response.Code != 504 {
		t.Fatalf("status=%d", response.Code)
	}
	for _, event := range []chan struct{}{upstreamEntered, upstreamStopped} {
		select {
		case <-event:
		case <-time.After(3 * time.Second):
			t.Fatal("downstream context not propagated")
		}
	}
}
