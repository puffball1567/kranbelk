package kranbelk

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestNamedRouteMetadataSnapshotsAndMethodIdentity(t *testing.T) {
	app := createApplication()
	noop := func(c *Context) { c.Status(204) }
	if err := app.GetNamed("items.show", "/items/:id", noop); err != nil {
		t.Fatal(err)
	}
	if err := app.PostNamedResult("items.store", "/items/:id", func(c *Context) error { c.Status(201); return nil }); err != nil {
		t.Fatal(err)
	}
	group := app.Group("/orgs/:org").Group("/v1")
	if err := group.HandleNamed("files.report", "REPORT", "/files/*path", noop); err != nil {
		t.Fatal(err)
	}
	if err := group.GetNamedResult("files.show", "/files/*path", func(c *Context) error { c.Status(204); return nil }); err != nil {
		t.Fatal(err)
	}
	app.Get("/anonymous", noop)
	app.Native().GET("/native", func(c *gin.Context) { c.Status(204) })
	want := map[string]string{"GET /items/:id": "items.show", "POST /items/:id": "items.store", "REPORT /orgs/:org/v1/files/*path": "files.report", "GET /orgs/:org/v1/files/*path": "files.show", "GET /anonymous": "", "GET /native": ""}
	for _, route := range app.Routes() {
		name, found := want[route.Method+" "+route.Path]
		if !found || route.Name != name || route.Handler == "" {
			t.Fatal("route descriptor changed identity", route)
		}
		delete(want, route.Method+" "+route.Path)
	}
	if len(want) != 0 {
		t.Fatal("route descriptors missing", want)
	}
	snapshot := app.Routes()
	for i := range snapshot {
		snapshot[i].Name = "changed"
		snapshot[i].Path = "/changed"
	}
	for _, route := range app.Routes() {
		if route.Name == "changed" || route.Path == "/changed" {
			t.Fatal("snapshot mutated route registry")
		}
	}
	other := createApplication()
	other.Get("/items/:id", noop)
	if other.Routes()[0].Name != "" {
		t.Fatal("names crossed applications")
	}
}

func TestCurrentRouteNameMiddlewareErrorsAndFallbacks(t *testing.T) {
	app := createApplication()
	var entries []RequestLog
	app.OnRequestLog(func(entry RequestLog) { entries = append(entries, entry) })
	app.Use(func(c *Context) {
		if err := c.SetRequestString("route_name", "forged"); err != nil {
			t.Error(err)
		}
		c.SetHeader("X-Route-Name", c.RouteName())
		c.Next()
	})
	if err := app.GetNamed("items.show", "/items/:id", func(c *Context) { c.Text(200, c.RouteName()) }); err != nil {
		t.Fatal(err)
	}
	if err := app.PostNamedResult("items.store", "/items/:id", func(c *Context) error { c.Text(201, c.RouteName()); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := app.GetNamedResult("items.error", "/error", func(c *Context) error { return errors.New("private-result-error") }); err != nil {
		t.Fatal(err)
	}
	if err := app.GetNamed("items.panic", "/panic", func(c *Context) { panic("private-panic") }); err != nil {
		t.Fatal(err)
	}
	app.Get("/anonymous", func(c *Context) { c.Text(200, c.RouteName()) })
	app.OnError(func(c *Context, err error) { c.Text(500, c.RouteName()) })
	for _, test := range []struct {
		method, path, name string
		status             int
	}{
		{"GET", "/items/private-id?route_name=forged", "items.show", 200},
		{"POST", "/items/private-id", "items.store", 201},
		{"GET", "/error", "items.error", 500}, {"GET", "/panic", "items.panic", 500},
		{"GET", "/anonymous", "", 200}, {"GET", "/missing", "", 404}, {"PUT", "/items/private-id", "", 405},
	} {
		before := len(entries)
		response := performRequest(app, test.method, test.path, "", map[string]string{"X-Route-Name": "forged", "Cookie": "route_name=forged"})
		if response.Code != test.status || response.Header().Get("X-Route-Name") != test.name || len(entries) != before+1 {
			t.Fatal("route name not ready before middleware", test, response.Code, response.Header())
		}
		entry := entries[len(entries)-1]
		if entry.RouteName != test.name || strings.Contains(entry.Route, "private-id") || strings.Contains(entry.RouteName, "forged") {
			t.Fatal("request data chose route metadata", entry)
		}
		if test.path != "/panic" && test.status != 404 && test.status != 405 && response.Body.String() != test.name {
			t.Fatal("handler/error renderer lost route name", test, response.Body.String())
		}
	}
}

func TestRouteMetadataAbortedChainAndPreflight(t *testing.T) {
	app := createApplication()
	var entry RequestLog
	app.OnRequestLog(func(value RequestLog) { entry = value })
	if err := app.Cors(defaultCORSOptions([]string{"https://web.example"})); err != nil {
		t.Fatal(err)
	}
	if err := app.HandleNamed("items.options", "OPTIONS", "/items", func(c *Context) { t.Error("preflight ran controller") }); err != nil {
		t.Fatal(err)
	}
	if err := app.GetNamed("items.redirect", "/canonical/", func(c *Context) { c.Status(204) }); err != nil {
		t.Fatal(err)
	}
	response := performRequest(app, "OPTIONS", "/items", "", map[string]string{"Origin": "https://web.example", "Access-Control-Request-Method": "GET"})
	if response.Code != 204 || entry.RouteName != "items.options" {
		t.Fatal("aborted named chain lost name", response.Code, entry)
	}
	previous := entry
	response = performRequest(app, "GET", "/canonical", "", nil)
	if response.Code != 301 || entry != previous {
		t.Fatal("automatic redirect entered route logging", response.Code, entry)
	}
}

func TestNativeRouteConflictDoesNotPublishPhantomMetadata(t *testing.T) {
	for _, named := range []bool{false, true} {
		app := createApplication()
		handler := func(c *Context) { c.Text(200, c.RouteName()) }
		name := ""
		if named {
			name = "original"
			if err := app.GetNamed(name, "/existing", handler); err != nil {
				t.Fatal(err)
			}
		} else {
			app.Get("/existing", handler)
		}
		panicked := false
		func() {
			defer func() { panicked = recover() != nil }()
			_ = app.GetNamed("unregistered", "/existing", handler)
		}()
		if !panicked {
			t.Fatal("expected native duplicate-route panic")
		}
		if routes := app.Routes(); len(routes) != 1 || routes[0].Name != name {
			t.Fatal("failed native registration changed metadata", routes)
		}
		if response := performRequest(app, "GET", "/existing", "", nil); response.Body.String() != name {
			t.Fatal("failed route captured existing handler", response.Body.String())
		}
	}
}

func TestRouteNamesConcurrentRequestsAndDescriptors(t *testing.T) {
	app := createApplication()
	var mutex sync.Mutex
	var entries []RequestLog
	app.OnRequestLog(func(entry RequestLog) { mutex.Lock(); defer mutex.Unlock(); entries = append(entries, entry) })
	if err := app.GetNamed("items.show", "/items/:id", func(c *Context) { c.Text(200, c.RouteName()) }); err != nil {
		t.Fatal(err)
	}
	app.Get("/anonymous", func(c *Context) { c.Text(200, c.RouteName()) })
	var workers sync.WaitGroup
	for i := 0; i < 64; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			path := "/anonymous"
			want := ""
			if i%2 == 0 {
				path = fmt.Sprintf("/items/private-%d?route_name=forged", i)
				want = "items.show"
			}
			response, err := app.TestClient().Get(path)
			if err != nil || response.Status() != http.StatusOK || response.Body() != want {
				t.Error("names crossed requests", response, err)
			}
			for _, route := range app.Routes() {
				if route.Path == "/anonymous" && route.Name != "" || route.Path == "/items/:id" && route.Name != "items.show" {
					t.Error("descriptor name changed", route)
				}
			}
		}(i)
	}
	workers.Wait()
	if len(entries) != 64 {
		t.Fatal("request logs missing", len(entries))
	}
	for _, entry := range entries {
		if strings.Contains(entry.Route, "private-") || entry.RouteName != "" && entry.RouteName != "items.show" {
			t.Fatal("unsafe route name metadata", entry)
		}
	}
}
