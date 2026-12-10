package kranbelk

import (
	"io"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestNamedCatchAllGenerateAndServeHierarchy(t *testing.T) {
	app := createApplication()
	group := app.Group("/orgs/:org").Group("/files")
	if err := group.GetNamedResult("files.show", "/*path", func(c *Context) error {
		c.Text(200, c.Param("org")+"|"+c.Param("path"))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ value, suffix, parameter string }{
		{"", "", "/"}, {"/", "", "/"},
		{"docs/read me.txt", "docs/read%20me.txt", "/docs/read me.txt"},
		{"/docs/read me.txt", "docs/read%20me.txt", "/docs/read me.txt"},
		{"docs/", "docs/", "/docs/"}, {"/docs/", "docs/", "/docs/"},
		{"金木犀/雪 ?#%.txt", "%E9%87%91%E6%9C%A8%E7%8A%80/%E9%9B%AA%20%3F%23%25.txt", "/金木犀/雪 ?#%.txt"},
		{"docs/%2e%2e/%2F/%5c", "docs/%252e%252e/%252F/%255c", "/docs/%2e%2e/%2F/%5c"},
		{"raw/\xff\xfe", "raw/%FF%FE", "/raw/\xff\xfe"},
	} {
		values := map[string]string{"org": "team A", "path": test.value}
		want := "/orgs/team%20A/files/" + test.suffix
		for _, generate := range []func(string, map[string]string) (string, error){app.UrlFor, group.UrlFor} {
			got, err := generate("files.show", values)
			if err != nil || got != want {
				t.Fatalf("catch-all %q = %q, %v; want %q", test.value, got, err, want)
			}
		}
		response, err := app.TestClient().Get(want)
		if err != nil || response.Status() != 200 || response.Body() != "team A|"+test.parameter {
			t.Fatal("catch-all did not roundtrip", test.value, response, err)
		}
		// Native catch-all values can be passed back without manually trimming '/'.
		values["path"] = test.parameter
		if got, err := group.UrlFor("files.show", values); err != nil || got != want {
			t.Fatal("native catch-all value could not regenerate URL", got, err)
		}
	}
}

func TestNamedCatchAllQueryRedirectAndWireHTTP(t *testing.T) {
	app := createApplication()
	if err := app.GetNamed("files.show", "/files/*path", func(c *Context) { c.Text(200, c.Param("path")+"|"+strings.Join(c.QueryAll("tag"), ",")) }); err != nil {
		t.Fatal(err)
	}
	values := map[string]string{"path": "reports/金木犀 +#.txt"}
	destination, err := app.UrlForQuery("files.show", values, map[string][]string{"tag": {"a+b", "x&y"}})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(destination)
	if err != nil || parsed.Host != "" || parsed.IsAbs() || parsed.Fragment != "" || parsed.Query().Get("tag") != "a+b" {
		t.Fatal("catch-all changed query structure", destination, err)
	}
	app.Get("/go", func(c *Context) { c.Redirect(303, destination) })
	redirect, err := app.TestClient().Get("/go")
	if err != nil || redirect.Status() != 303 || redirect.Header("Location") != destination {
		t.Fatal("catch-all redirect changed destination", redirect, err)
	}
	server := httptest.NewServer(app.Handler())
	defer server.Close()
	response, err := server.Client().Get(server.URL + destination)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != 200 || string(body) != "/reports/金木犀 +#.txt|a+b,x&y" {
		t.Fatal("wire catch-all/query did not roundtrip", string(body), err)
	}
	// Query composition also works for an explicitly empty catch-all.
	root, err := app.UrlForQuery("files.show", map[string]string{"path": ""}, map[string][]string{"tag": {""}})
	if err != nil || root != "/files/?tag=" {
		t.Fatal("empty catch-all/query", root, err)
	}
}

func TestNamedCatchAllRejectsAmbiguousPatternsBeforeRegistration(t *testing.T) {
	app := createApplication()
	for _, pattern := range []string{
		"/files/*", "/files/**path", "/files/*bad-name", "/files/a*path", "/files/*path/next", "/files/*path/",
		"/files/*one/*two", "/files/:path/*path", "/files/*bad:name", "/files//*path",
	} {
		if err := app.GetNamed("invalid", pattern, func(c *Context) { c.Status(204) }); err == nil {
			t.Fatal("invalid catch-all pattern registered", pattern)
		}
	}
	if len(app.Routes()) != 0 {
		t.Fatal("invalid pattern installed a route")
	}
	// Failed validation must not reserve the route name.
	if err := app.GetNamed("invalid", "/files/*path", func(c *Context) { c.Status(204) }); err != nil {
		t.Fatal(err)
	}
	if err := app.GetNamed("invalid", "/other/*path", func(c *Context) { c.Status(204) }); err == nil || len(app.Routes()) != 1 {
		t.Fatal("duplicate catch-all name accepted")
	}
}

func TestNamedCatchAllRejectsUnsafeAndOversizedValues(t *testing.T) {
	app := createApplication()
	if err := app.GetNamed("root", "/*path", func(c *Context) { c.Status(204) }); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{
		"//evil.example", "//", "a//b", "a//", "a\\b", "\\evil.example", ".", "..", "a/../b", "a/./b", "/./", "/../",
		"secret\r\nInjected:value", "a\x00b", "a\x7fb", strings.Repeat("x", 4097), "/" + strings.Repeat("x", 4097), strings.Repeat("a/", 65),
		strings.Repeat("%", 2049) + strings.Repeat("a", 2046),
	} {
		got, err := app.UrlFor("root", map[string]string{"path": value})
		if err == nil || got != "" || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "Injected") {
			t.Fatal("unsafe catch-all accepted or reflected", value, got, err)
		}
	}
	for _, values := range []map[string]string{nil, {}, {"path": "ok", "extra": "x"}} {
		if _, err := app.UrlFor("root", values); err == nil {
			t.Fatal("missing or extra catch-all parameter accepted")
		}
	}
	for _, value := range []string{"", "/", "/one", "one", "one/", "https:example.test"} {
		generated, err := app.UrlFor("root", map[string]string{"path": value})
		if err != nil || !strings.HasPrefix(generated, "/") || strings.HasPrefix(generated, "//") {
			t.Fatal("root catch-all produced non-root-relative URL", generated, err)
		}
		parsed, err := url.Parse(generated)
		if err != nil || parsed.IsAbs() || parsed.Host != "" {
			t.Fatal("root catch-all produced authority", generated, err)
		}
	}
}

func TestNamedCatchAllExactBoundsAndConcurrentGeneration(t *testing.T) {
	app := createApplication()
	if err := app.GetNamed("files", "/files/*path", func(c *Context) { c.Status(204) }); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{
		strings.Repeat("a", 4096), strings.TrimSuffix(strings.Repeat("a/", 64), "/"), strings.Repeat("a/", 64),
		strings.Repeat("%", 2048) + strings.Repeat("a", 2048),
	} {
		got, err := app.UrlFor("files", map[string]string{"path": value})
		if err != nil || len(strings.TrimPrefix(got, "/files/")) > 8192 {
			t.Fatal("valid catch-all boundary refused", len(value), err)
		}
		decoded, err := url.PathUnescape(strings.TrimPrefix(got, "/files/"))
		if err != nil || decoded != value {
			t.Fatal("catch-all boundary changed data", err)
		}
		if native, err := app.UrlFor("files", map[string]string{"path": "/" + value}); err != nil || native != got {
			t.Fatal("native catch-all prefix changed boundary behavior", err)
		}
	}
	var workers sync.WaitGroup
	for i := 0; i < 64; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			got, err := app.UrlForQuery("files", map[string]string{"path": "/docs/a b"}, map[string][]string{"page": {"2"}})
			if err != nil || got != "/files/docs/a%20b?page=2" {
				t.Error("concurrent catch-all generation changed", got, err)
			}
		}()
	}
	workers.Wait()
}
