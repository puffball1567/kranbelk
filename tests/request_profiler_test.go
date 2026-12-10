package kranbelk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"
)

func profilerOptions(capacity int) RequestProfilerOptions {
	return RequestProfilerOptions{Enabled: true, Environment: "development", Capacity: capacity}
}

func profilerEntry() RequestLog {
	return RequestLog{RequestID: "private-correlation", Method: "GET", Route: "/items/:id", RouteName: "items.show", Status: 200, Bytes: 7, Duration: time.Millisecond, ErrorCount: 1, DeadlineExceeded: true, Canceled: true}
}

func TestRequestProfilerIsExplicitlyDevelopmentOnly(t *testing.T) {
	options := defaultRequestProfilerOptions()
	if options.Enabled || options.Environment != "production" || options.Capacity != 100 {
		t.Fatal(options)
	}
	disabled, err := createRequestProfiler(options)
	if err != nil || disabled.Enabled() {
		t.Fatal(disabled, err)
	}
	disabled.Record(profilerEntry())
	if len(disabled.Snapshot()) != 0 {
		t.Fatal("disabled profiler retained data")
	}
	for _, environment := range []string{"", "production", "test", "staging", "Development", "development ", "private-environment"} {
		options := profilerOptions(1)
		options.Environment = environment
		if _, err := createRequestProfiler(options); err == nil || strings.Contains(err.Error(), "private-environment") {
			t.Fatal(environment, err)
		}
		direct := NewRequestProfiler(options)
		direct.Record(profilerEntry())
		if direct.Enabled() || len(direct.Snapshot()) != 0 {
			t.Fatal("direct construction bypassed development guard")
		}
	}
	for _, capacity := range []int{-1, 0, 4097} {
		options := profilerOptions(capacity)
		if _, err := createRequestProfiler(options); err == nil {
			t.Fatal("invalid capacity accepted", capacity)
		}
		direct := NewRequestProfiler(options)
		direct.Record(profilerEntry())
		if direct.Enabled() || len(direct.Snapshot()) != 0 {
			t.Fatal("invalid direct capacity recorded data", capacity)
		}
	}
	for _, capacity := range []int{1, 4096} {
		options := profilerOptions(capacity)
		profiler, err := createRequestProfiler(options)
		if err != nil || !profiler.Enabled() {
			t.Fatal(profiler, err)
		}
		options.Enabled = false
		options.Environment = "production"
		options.Capacity = 0
		profiler.Record(profilerEntry())
		if len(profiler.Snapshot()) != 1 {
			t.Fatal("options were not copied")
		}
		if capacity == 4096 {
			for i := 0; i < 4096; i++ {
				profiler.Record(profilerEntry())
			}
			rows := profiler.Snapshot()
			if len(rows) != 4096 || rows[0].Sequence != 2 || rows[4095].Sequence != 4097 {
				t.Fatal("maximum ring capacity or eviction was not enforced")
			}
		}
		profiler.Close()
		profiler.Close()
		profiler.Clear()
		profiler.Record(profilerEntry())
		if profiler.Enabled() || len(profiler.Snapshot()) != 0 {
			t.Fatal("closed profiler reopened or retained data")
		}
	}
}

func TestRequestProfilerRingOwnershipAndClear(t *testing.T) {
	profiler, _ := createRequestProfiler(profilerOptions(3))
	if len(profiler.Snapshot()) != 0 {
		t.Fatal("new profiler was not empty")
	}
	for i := 1; i <= 5; i++ {
		entry := profilerEntry()
		entry.Route = fmt.Sprintf("/route/%d", i)
		profiler.Record(entry)
	}
	rows := profiler.Snapshot()
	if len(rows) != 3 {
		t.Fatal(rows)
	}
	for i, row := range rows {
		if row.Sequence != uint64(i+3) || row.Route != fmt.Sprintf("/route/%d", i+3) || row.Method != "GET" || row.RouteName != "items.show" || row.Status != 200 || row.Bytes != 7 || row.Duration != time.Millisecond || row.ErrorCount != 1 || !row.DeadlineExceeded || !row.Canceled {
			t.Fatal(row)
		}
	}
	rows[0].Route = "mutated"
	if profiler.Snapshot()[0].Route != "/route/3" {
		t.Fatal("snapshot shared mutable rows")
	}
	encoded, err := json.Marshal(rows)
	if err != nil || strings.Contains(string(encoded), "private-correlation") || strings.Contains(string(encoded), "RequestID") {
		t.Fatal(string(encoded), err)
	}
	profiler.Clear()
	if !profiler.Enabled() || len(profiler.Snapshot()) != 0 {
		t.Fatal("clear disabled profiler or retained rows")
	}
	entry := profilerEntry()
	// A short substring must not retain a potentially huge request-line buffer.
	entry.Method = strings.Repeat("G", 1024*1024)[:3]
	entry.Route = strings.Repeat("r", 1024*1024)[:32]
	entry.RouteName = strings.Repeat("n", 1024*1024)[:16]
	profiler.Record(entry)
	row := profiler.Snapshot()[0]
	if row.Sequence != 1 || row.Method != entry.Method || row.Route != entry.Route || row.RouteName != entry.RouteName {
		t.Fatal(row)
	}
	if unsafe.StringData(row.Method) == unsafe.StringData(entry.Method) || unsafe.StringData(row.Route) == unsafe.StringData(entry.Route) || unsafe.StringData(row.RouteName) == unsafe.StringData(entry.RouteName) {
		t.Fatal("profile retained caller backing storage")
	}
	other, _ := createRequestProfiler(profilerOptions(3))
	if len(other.Snapshot()) != 0 {
		t.Fatal("profiler instances shared state")
	}
}

func TestRequestProfilerMetadataBounds(t *testing.T) {
	profiler, _ := createRequestProfiler(profilerOptions(2))
	entry := profilerEntry()
	entry.Method, entry.Route, entry.RouteName = strings.Repeat("A", 32), strings.Repeat("r", 512), strings.Repeat("n", 128)
	entry.Status, entry.Bytes, entry.Duration, entry.ErrorCount = 100, 0, 0, 0
	profiler.Record(entry)
	entry.Status = 999
	profiler.Record(entry)
	if rows := profiler.Snapshot(); len(rows) != 2 || rows[1].Status != 999 {
		t.Fatal("exact bounds were rejected", rows)
	}
	for _, mutate := range []func(*RequestLog){
		func(e *RequestLog) { e.Method = "" },
		func(e *RequestLog) { e.Method = strings.Repeat("A", 33) },
		func(e *RequestLog) { e.Method = "GET\nprivate-input" },
		func(e *RequestLog) { e.Route = strings.Repeat("r", 513) },
		func(e *RequestLog) { e.RouteName = strings.Repeat("n", 129) },
		func(e *RequestLog) { e.Status = 99 },
		func(e *RequestLog) { e.Status = 1000 },
		func(e *RequestLog) { e.Bytes = -1 },
		func(e *RequestLog) { e.Duration = -1 },
		func(e *RequestLog) { e.ErrorCount = -1 },
	} {
		bad := profilerEntry()
		mutate(&bad)
		profiler.Record(bad)
		if rows := profiler.Snapshot(); len(rows) != 2 || rows[1].Sequence != 2 {
			t.Fatal("invalid metadata entered the ring", rows)
		}
	}
}

func TestRequestProfilerHTTPAndExistingLogger(t *testing.T) {
	for _, withLogger := range []bool{false, true} {
		t.Run(fmt.Sprint(withLogger), func(t *testing.T) {
			app := createApplication()
			profiler, _ := createRequestProfiler(profilerOptions(16))
			defer profiler.Close()
			if err := app.ProfileRequests(nil); err == nil {
				t.Fatal("nil profiler accepted")
			}
			if err := app.ProfileRequests(profiler); err != nil {
				t.Fatal(err)
			}
			other, _ := createRequestProfiler(profilerOptions(1))
			if err := app.ProfileRequests(other); err == nil {
				t.Fatal("duplicate profiler accepted")
			}
			var logs []RequestLog
			if withLogger {
				app.OnRequestLog(func(entry RequestLog) { logs = append(logs, entry) })
			}
			app.RequestIDs(true)
			if err := app.GetNamed("items.show", "/items/:id", func(c *Context) { c.Text(200, "private-response") }); err != nil {
				t.Fatal(err)
			}
			app.GetResult("/error", func(*Context) error { return errors.New("private-error") })
			app.Get("/panic", func(*Context) { panic("private-panic") })
			app.Get("/abort", func(c *Context) { c.AbortWithStatus(403) })
			app.Post("/body", func(c *Context) { c.Status(204) })
			client := app.TestClient()
			if _, err := client.Request("GET", "/items/private-path?secret=private-query", "", map[string]string{"Authorization": "private-authorization", "Cookie": "session=private-cookie", "X-Request-ID": "private-request-id"}); err != nil {
				t.Fatal(err)
			}
			client.PostJSON("/body", `{"secret":"private-body"}`)
			for _, path := range []string{"/error", "/panic", "/abort", "/unknown-private-url", "/_profiler"} {
				client.Get(path)
			}
			client.Request("POST", "/items/private-path", "", nil)
			rows := profiler.Snapshot()
			if len(rows) != 8 || rows[0].Route != "/items/:id" || rows[0].RouteName != "items.show" || rows[2].Status != 500 || rows[2].ErrorCount != 1 || rows[3].Status != 500 || rows[4].Status != 403 || rows[5].Route != "" || rows[5].Status != 404 || rows[6].Status != 404 || rows[7].Status != 405 {
				t.Fatal(rows)
			}
			encoded, _ := json.Marshal(rows)
			if strings.Contains(string(encoded), "private-") {
				t.Fatal("profiler retained private request data", string(encoded))
			}
			report, err := profiler.RenderHTML()
			if err != nil || strings.Contains(report, "private-") {
				t.Fatal("HTML report retained private HTTP data", err)
			}
			if withLogger && (len(logs) != len(rows) || logs[0].RequestID != "private-request-id" || logs[0].Duration != rows[0].Duration || logs[0].Bytes != rows[0].Bytes) {
				t.Fatal("profiler changed or replaced request logging", logs, rows)
			}
			if len(other.Snapshot()) != 0 || len(app.Routes()) != 5 {
				t.Fatal("duplicate registration changed collectors or added diagnostic routes")
			}
		})
	}
}

func TestRequestProfilerCancellationRedirectsAndDisabledApplication(t *testing.T) {
	app := createApplication()
	profiler, _ := createRequestProfiler(profilerOptions(4))
	app.ProfileRequests(profiler)
	app.Get("/route/", func(c *Context) { c.Status(204) })
	for _, parent := range []context.Context{func() context.Context { c, cancel := context.WithCancel(context.Background()); cancel(); return c }(), func() context.Context {
		c, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()
		return c
	}()} {
		app.Handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/route/", nil).WithContext(parent))
	}
	rows := profiler.Snapshot()
	if len(rows) != 2 || !rows[0].Canceled || rows[0].DeadlineExceeded || rows[1].Canceled || !rows[1].DeadlineExceeded {
		t.Fatal(rows)
	}
	app.TestClient().Get("/route")
	if len(profiler.Snapshot()) != 2 {
		t.Fatal("native automatic redirect unexpectedly entered middleware profiler")
	}
	disabled, _ := createRequestProfiler(defaultRequestProfilerOptions())
	other := createApplication()
	other.ProfileRequests(disabled)
	other.Get("/", func(c *Context) { c.Status(204) })
	other.TestClient().Get("/")
	if disabled.Enabled() || len(disabled.Snapshot()) != 0 {
		t.Fatal("default application profiler recorded data")
	}
}

func TestRequestProfilerConcurrentRecordingSnapshotsAndClose(t *testing.T) {
	profiler, _ := createRequestProfiler(profilerOptions(32))
	var workers sync.WaitGroup
	for i := 0; i < 32; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for j := 0; j < 20; j++ {
				profiler.Record(profilerEntry())
				rows := profiler.Snapshot()
				for k := 1; k < len(rows); k++ {
					if rows[k].Sequence <= rows[k-1].Sequence {
						t.Error("unordered snapshot", rows)
					}
				}
			}
		}()
	}
	workers.Wait()
	if rows := profiler.Snapshot(); len(rows) != 32 || rows[31].Sequence != 640 {
		t.Fatal(rows)
	}
	for i := 0; i < 32; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			switch i % 4 {
			case 0:
				profiler.Close()
			case 1:
				profiler.Clear()
			case 2:
				profiler.Record(profilerEntry())
			case 3:
				profiler.Snapshot()
			}
		}(i)
	}
	workers.Wait()
	if profiler.Enabled() || len(profiler.Snapshot()) != 0 {
		t.Fatal("close was not permanent")
	}
}
