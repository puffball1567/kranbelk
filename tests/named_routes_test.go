package kranbelk

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestNamedRoutesGenerateAndServe(t *testing.T) {
	app := NewApplication()
	if err := app.GetNamed("home", "/", func(ctx *Context) { ctx.Text(200, "home") }); err != nil {
		t.Fatal(err)
	}
	api := app.Group("/api")
	v1 := api.Group("/v1")
	if err := v1.GetNamedResult("notes.show", "/notes/:id", func(ctx *Context) error {
		ctx.Text(200, ctx.Param("id"))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := v1.GetNamed("notes.language", "/lang/:code/", func(ctx *Context) {
		ctx.Text(200, ctx.Param("code"))
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PostNamedResult("notes.create", "/notes", func(ctx *Context) error {
		ctx.Status(201)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.HandleNamed("reports.export", "REPORT", "/reports/:id", func(ctx *Context) {
		ctx.Text(200, ctx.Param("id"))
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.GetNamedResult("notes.redirect", "/go/:id", func(ctx *Context) error {
		location, err := app.UrlFor("notes.show", map[string]string{"id": ctx.Param("id")})
		if err != nil {
			return err
		}
		ctx.Redirect(http.StatusSeeOther, location)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if got, err := app.UrlFor("home", nil); err != nil || got != "/" {
		t.Fatalf("home URL = %q, %v", got, err)
	}
	value := "雪 and ?#%"
	wantPath := "/api/v1/notes/%E9%9B%AA%20and%20%3F%23%25"
	path, err := app.UrlFor("notes.show", map[string]string{"id": value})
	if err != nil || path != wantPath {
		t.Fatalf("note URL = %q, %v, want %q", path, err, wantPath)
	}
	if fromGroup, err := api.UrlFor("notes.show", map[string]string{"id": value}); err != nil || fromGroup != path {
		t.Fatalf("group URL = %q, %v", fromGroup, err)
	}
	if response := performRequest(app, http.MethodGet, path, "", nil); response.Code != 200 || response.Body.String() != value {
		t.Fatalf("generated URL did not reach the route: %d %q", response.Code, response.Body.String())
	}
	if path, err := app.UrlFor("notes.language", map[string]string{"code": "ja"}); err != nil || path != "/api/v1/lang/ja/" {
		t.Fatalf("trailing slash URL = %q, %v", path, err)
	}
	if path, err := app.UrlFor("notes.create", nil); err != nil || path != "/notes" || performRequest(app, http.MethodPost, path, "", nil).Code != 201 {
		t.Fatalf("named POST route = %q, %v", path, err)
	}
	if path, err := app.UrlFor("reports.export", map[string]string{"id": "42"}); err != nil || path != "/reports/42" || performRequest(app, "REPORT", path, "", nil).Body.String() != "42" {
		t.Fatalf("named custom method route = %q, %v", path, err)
	}
	if response := performRequest(app, http.MethodGet, "/go/42", "", nil); response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/api/v1/notes/42" {
		t.Fatalf("named redirect = %d %q", response.Code, response.Header().Get("Location"))
	}
}

func TestNamedRoutesRejectInvalidRegistrationAndValues(t *testing.T) {
	app := NewApplication()
	handler := func(ctx *Context) { ctx.Status(204) }
	if _, err := app.UrlFor("missing", nil); err == nil {
		t.Fatal("unknown route name accepted")
	}
	for _, test := range []struct{ name, method, path string }{
		{"", "GET", "/a"},
		{"bad name", "GET", "/a"},
		{strings.Repeat("a", 129), "GET", "/a"},
		{"relative", "GET", "relative"},
		{"host-like", "GET", "//example.test/path"},
		{"double-slash", "GET", "/a//b"},
		{"dot-segment", "GET", "/a/../b"},
		{"backslash", "GET", "/a\\b"},
		{"query", "GET", "/items?sort=new"},
		{"nonterminal-wildcard", "GET", "/files/*path/extra"},
		{"partial", "GET", "/items/:id.json"},
		{"duplicate-param", "GET", "/items/:id/:id"},
		{"bad-param", "GET", "/items/:1id"},
		{"method", "get", "/a"},
	} {
		if err := app.HandleNamed(test.name, test.method, test.path, handler); err == nil {
			t.Fatalf("invalid named route %q %q %q accepted", test.name, test.method, test.path)
		}
	}
	if err := app.HandleNamed("nil-handler", "GET", "/nil", nil); err == nil {
		t.Fatal("nil named handler accepted")
	}
	if got := len(app.Routes()); got != 0 {
		t.Fatalf("invalid registration installed %d routes", got)
	}
	if err := app.GetNamed("items.show", "/items/:id", handler); err != nil {
		t.Fatal(err)
	}
	group := app.Group("/admin")
	if err := group.GetNamed("items.show", "/items/:id", handler); err == nil {
		t.Fatal("duplicate name across groups accepted")
	}
	if len(app.Routes()) != 1 {
		t.Fatal("duplicate name installed another route")
	}
	for _, value := range []string{"", ".", "..", "a/b", "a\\b", "a\n"} {
		if _, err := app.UrlFor("items.show", map[string]string{"id": value}); err == nil {
			t.Fatalf("unsafe path value %q accepted", value)
		}
	}
	if _, err := app.UrlFor("items.show", nil); err == nil {
		t.Fatal("missing path value accepted")
	}
	if _, err := app.UrlFor("items.show", map[string]string{"id": "7", "extra": "x"}); err == nil {
		t.Fatal("unexpected path value accepted")
	}
	if path, err := app.UrlFor("items.show", map[string]string{"id": "7"}); err != nil || path != "/items/7" {
		t.Fatalf("valid route was damaged by invalid inputs: %q %v", path, err)
	}
	detached := NewRouteGroup(app.Native().Group("/detached"))
	if err := detached.GetNamed("detached", "/path", handler); err == nil {
		t.Fatal("detached route group registered an unowned name")
	}
	if _, err := detached.UrlFor("items.show", nil); err == nil {
		t.Fatal("detached route group resolved an application name")
	}
}

func TestNamedRoutesConcurrentURLGeneration(t *testing.T) {
	app := NewApplication()
	if err := app.GetNamed("notes.show", "/notes/:id", func(ctx *Context) { ctx.Status(204) }); err != nil {
		t.Fatal(err)
	}
	var wait sync.WaitGroup
	results := make(chan error, 64)
	for index := 0; index < 64; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			path, err := app.UrlFor("notes.show", map[string]string{"id": "42"})
			if err != nil {
				results <- err
			} else if path != "/notes/42" {
				results <- errors.New("concurrent URL generation returned the wrong path")
			}
		}()
	}
	wait.Wait()
	close(results)
	for err := range results {
		t.Fatal(err)
	}
}
