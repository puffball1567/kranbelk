package kranbelk

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRequestIDScopeAndTrustMatrix(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		for _, trust := range []bool{false, true} {
			for _, values := range [][]string{nil, {""}, {"upstream.id-123"}, {strings.Repeat("a", 128)}, {strings.Repeat("a", 129)}, {"日本語"}, {"spaces are invalid"}, {"comma,separated"}, {"first", "second"}} {
				t.Run(fmt.Sprintf("group=%v/trust=%v/%q", grouped, trust, values), func(t *testing.T) {
					app := NewApplication()
					var observed string
					handler := func(c *Context) { observed = c.RequestID(); c.Text(200, observed) }
					if grouped {
						group := app.Group("/api")
						if group.RequestIDs(trust) != group {
							t.Fatal("group fluent identity lost")
						}
						group.Get("/id", handler)
					} else {
						if app.RequestIDs(trust) != app {
							t.Fatal("application fluent identity lost")
						}
						app.Get("/api/id", handler)
					}
					request := httptest.NewRequest("GET", "/api/id", nil)
					for _, value := range values {
						request.Header.Add("X-Request-ID", value)
					}
					response := httptest.NewRecorder()
					app.Native().ServeHTTP(response, request)
					if observed == "" || response.Header().Get("X-Request-ID") != observed || response.Body.String() != observed {
						t.Fatalf("ID not shared: %q, %v, %q", observed, response.Header(), response.Body.String())
					}
					accepted := trust && len(values) == 1 && (values[0] == "upstream.id-123" || len(values[0]) == 128)
					if accepted && observed != values[0] {
						t.Fatal("valid trusted ID not preserved")
					}
					if !accepted {
						for _, value := range values {
							if observed == value {
								t.Fatal("untrusted or invalid ID accepted")
							}
						}
					}
					app.Get("/outside", handler)
					outside, err := app.TestClient().Get("/outside")
					if err != nil || (outside.Header("X-Request-ID") == "") != grouped {
						t.Fatalf("scope isolation failed: %v", err)
					}
				})
			}
		}
	}
}

func TestRequestLogFinalResponseMatrix(t *testing.T) {
	for _, test := range []struct {
		name, path, route     string
		status, bytes, errors int
		register              func(*Application)
	}{
		{"success", "/users/private-value?token=private-query", "/users/:id", 200, 2, 0, func(a *Application) { a.Get("/users/:id", func(c *Context) { c.Text(200, "ok") }) }},
		{"empty", "/empty", "/empty", 204, 0, 0, func(a *Application) { a.Get("/empty", func(c *Context) { c.Status(204) }) }},
		{"result error", "/error", "/error", 500, len(`{"error":"internal_server_error"}`), 1, func(a *Application) {
			a.GetResult("/error", func(c *Context) error { return errors.New("private-business-error") })
		}},
		{"mapped error", "/error", "/error", 409, 8, 1, func(a *Application) {
			a.OnError(func(c *Context, err error) { c.Text(409, "conflict") })
			a.GetResult("/error", func(c *Context) error { return errors.New("private-business-error") })
		}},
		{"panic", "/panic", "/panic", 500, 0, 0, func(a *Application) { a.Get("/panic", func(c *Context) { panic("private-panic") }) }},
		{"late error", "/late", "/late", 202, 8, 1, func(a *Application) {
			a.GetResult("/late", func(c *Context) error { c.Text(202, "accepted"); return errors.New("private-late-error") })
		}},
		{"missing", "/private-missing?token=private-query", "", 404, 0, 0, func(a *Application) {}},
		{"wrong method", "/get", "", 405, 0, 0, func(a *Application) { a.Post("/get", func(c *Context) { c.Text(200, "unused") }) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			app := NewApplication().RequestIDs(false)
			var entries []RequestLog
			if app.OnRequestLog(func(entry RequestLog) { entries = append(entries, entry) }) != app {
				t.Fatal("logger fluent identity lost")
			}
			test.register(app)
			response, err := app.TestClient().Get(test.path)
			if err != nil || len(entries) != 1 {
				t.Fatalf("request = %v; log count = %d", err, len(entries))
			}
			entry := entries[0]
			if entry.Status != test.status || entry.Bytes != test.bytes || entry.ErrorCount != test.errors || entry.Route != test.route || entry.Method != "GET" || entry.Duration < 0 || entry.RequestID != response.Header("X-Request-ID") || entry.RequestID == "" || entry.Canceled || entry.DeadlineExceeded {
				t.Fatalf("log = %+v", entry)
			}
			if strings.Contains(fmt.Sprint(entry), "private-") {
				t.Fatal("log snapshot leaked input or error details")
			}
			app.OnRequestLog(nil)
			_, err = app.TestClient().Get(test.path)
			if err != nil || len(entries) != 1 {
				t.Fatal("nil logger did not disable logging")
			}
			app.OnRequestLog(func(entry RequestLog) { entries = append(entries, entry) })
			if app.ClearRequestLog().ClearRequestLog() != app {
				t.Fatal("clearing the logger lost fluent identity")
			}
			_, err = app.TestClient().Get(test.path)
			if err != nil || len(entries) != 1 {
				t.Fatal("cleared logger received a request")
			}
		})
	}
}

func TestRequestLogCancellationAndNestedIDs(t *testing.T) {
	app := NewApplication().RequestIDs(true)
	var entries []RequestLog
	app.OnRequestLog(func(entry RequestLog) { entries = append(entries, entry) })
	group := app.Group("/api").RequestIDs(false)
	if err := group.RequestTimeout(time.Second); err != nil {
		t.Fatal(err)
	}
	group.Get("/success", func(c *Context) { c.Text(200, c.RequestID()) })
	app.Get("/canceled", func(c *Context) { c.Text(200, "done") })
	slow := app.Group("/deadline")
	if err := slow.RequestTimeout(time.Millisecond); err != nil {
		t.Fatal(err)
	}
	slow.Get("", func(c *Context) { <-c.RequestContext().Done() })
	request := httptest.NewRequest("GET", "/api/success", nil)
	request.Header.Set("X-Request-ID", "trusted-id")
	response := httptest.NewRecorder()
	app.Native().ServeHTTP(response, request)
	if entries[0].RequestID != "trusted-id" || entries[0].Canceled || entries[0].DeadlineExceeded {
		t.Fatalf("nested ID or timer cleanup misclassified: %+v", entries[0])
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	app.Native().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/canceled", nil).WithContext(ctx))
	if !entries[1].Canceled || entries[1].DeadlineExceeded {
		t.Fatalf("cancel log = %+v", entries[1])
	}
	app.Native().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/deadline", nil))
	if !entries[2].DeadlineExceeded || entries[2].Canceled || entries[2].Status != 504 {
		t.Fatalf("deadline log = %+v", entries[2])
	}
}

func TestRequestIDAndLogConcurrentIsolation(t *testing.T) {
	app := NewApplication().RequestIDs(false)
	var mutex sync.Mutex
	var entries []RequestLog
	app.OnRequestLog(func(entry RequestLog) { mutex.Lock(); defer mutex.Unlock(); entries = append(entries, entry) })
	app.Get("/id", func(c *Context) { c.Text(200, c.RequestID()) })
	var workers sync.WaitGroup
	for i := 0; i < 32; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			response, err := app.TestClient().Get("/id")
			if err != nil || response.Body() != response.Header("X-Request-ID") {
				t.Errorf("response ID mismatch: %v", err)
			}
		}()
	}
	workers.Wait()
	ids := make(map[string]bool)
	for _, entry := range entries {
		if entry.RequestID == "" || ids[entry.RequestID] {
			t.Fatal("missing or duplicated generated ID")
		}
		ids[entry.RequestID] = true
	}
	if len(ids) != 32 {
		t.Fatalf("received %d isolated entries", len(ids))
	}
	appWithoutIDs := NewApplication()
	appWithoutIDs.Get("/id", func(c *Context) {
		if c.RequestID() != "" {
			t.Error("disabled IDs returned a value")
		}
	})
	_, err := appWithoutIDs.TestClient().Get("/id")
	if err != nil {
		t.Fatal(err)
	}
}
