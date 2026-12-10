package kranbelk

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func queryRouteApp(t *testing.T) (*Application, *RouteGroup) {
	t.Helper()
	app := createApplication()
	group := app.Group("/api").Group("/v1")
	if err := group.GetNamed("items.show", "/items/:id", func(c *Context) {
		tags := c.QueryAll("tag")
		if len(tags) > 0 {
			tags[0] = "mutated"
			if c.Query("tag") == "mutated" || c.QueryAll("tag")[0] == "mutated" {
				t.Error("queryAll exposed the parser's slice")
			}
		}
		if missing := c.QueryAll("absent"); missing == nil || len(missing) != 0 {
			t.Error("absent queryAll is not an empty array")
		}
		c.Text(200, c.Param("id")+"|"+c.Query("q")+"|"+strings.Join(c.QueryAll("tag"), ","))
	}); err != nil {
		t.Fatal(err)
	}
	return app, group
}

func TestNamedRouteQueryEscapingOrderAndHTTP(t *testing.T) {
	app, group := queryRouteApp(t)
	values := map[string]string{"id": "path value"}
	query := map[string][]string{"tag": {"first", "", "first"}, "q": {"x&y=#?%+"}, "empty": {""}, "omitted": nil}
	want := "/api/v1/items/path%20value?empty=&q=x%26y%3D%23%3F%25%2B&tag=first&tag=&tag=first"
	app.Get("/go", func(c *Context) { c.Redirect(303, want) })
	for _, generate := range []func(string, map[string]string, map[string][]string) (string, error){app.UrlForQuery, group.UrlForQuery} {
		got, err := generate("items.show", values, query)
		if err != nil || got != want {
			t.Fatal("generated query URL", got, err)
		}
	}
	response, err := app.TestClient().Get(want)
	if err != nil || response.Status() != 200 || response.Body() != "path value|x&y=#?%+|first,,first" {
		t.Fatal("generated URL did not roundtrip", response, err)
	}
	server := httptest.NewServer(app.Handler())
	defer server.Close()
	wire, err := server.Client().Get(server.URL + want)
	if err != nil {
		t.Fatal(err)
	}
	defer wire.Body.Close()
	body, err := io.ReadAll(wire.Body)
	if err != nil || wire.StatusCode != 200 || string(body) != response.Body() {
		t.Fatal("wire URL did not roundtrip", wire.StatusCode, string(body), err)
	}
	redirect := performRequest(app, "GET", "/go", "", nil)
	if redirect.Code != 303 || redirect.Header().Get("Location") != want {
		t.Fatal("generated redirect changed query", redirect.Code, redirect.Header())
	}
	// Returned URLs do not retain references to caller maps or slices.
	query["tag"][0] = "changed"
	values["id"] = "changed"
	if response, err := app.TestClient().Get(want); err != nil || response.Body() != "path value|x&y=#?%+|first,,first" {
		t.Fatal("caller mutation changed prior URL", err)
	}
}

func TestNamedRouteQueryRawValuesAndLiteralKeys(t *testing.T) {
	app, group := queryRouteApp(t)
	query := map[string][]string{
		"id": {"query id"}, "filter[tag][]": {"金木犀", "a;b", "https://evil.example/a?b#c"},
		"raw": {"\xff\xfe"}, " spaces ": {"  keep  "}, "%&=+#?": {"", "one", "one"},
	}
	generated, err := group.UrlForQuery("items.show", map[string]string{"id": "path id"}, query)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(generated)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.Fragment != "" || parsed.Path != "/api/v1/items/path id" {
		t.Fatal("query changed URL structure", generated, err)
	}
	decoded, err := url.ParseQuery(parsed.RawQuery)
	if err != nil || !reflect.DeepEqual(map[string][]string(decoded), query) {
		t.Fatal("query values were interpreted or lost", decoded, err)
	}
	if err := app.GetNamed("home.query", "/", func(c *Context) { c.Status(204) }); err != nil {
		t.Fatal(err)
	}
	for _, empty := range []map[string][]string{nil, {}, {"omitted": {}, "also": nil}} {
		if got, err := app.UrlForQuery("home.query", nil, empty); err != nil || got != "/" {
			t.Fatal("empty query added delimiter", got, err)
		}
	}
	if err := group.GetNamed("trailing.query", "/trailing/", func(c *Context) { c.Status(204) }); err != nil {
		t.Fatal(err)
	}
	if got, err := app.UrlForQuery("trailing.query", nil, map[string][]string{"q": {""}}); err != nil || got != "/api/v1/trailing/?q=" {
		t.Fatal("trailing slash or empty string lost", got, err)
	}
}

func TestNamedRouteQueryBoundsAndPrivateErrors(t *testing.T) {
	app, _ := queryRouteApp(t)
	path := map[string]string{"id": "42"}
	bad := []map[string][]string{
		{"": nil}, {strings.Repeat("k", 129): {"v"}}, {"bad\r\nkey": {"value"}}, {"key": {"secret\nvalue"}},
		{"key": {strings.Repeat("secret", 683)}}, {"key": make([]string, 513)},
		{"q": {strings.Repeat("a", 4096), strings.Repeat("b", 4092)}},
		{"q": {strings.Repeat("%", 1365), strings.Repeat("%", 1365)}},
	}
	tooMany := make(map[string][]string)
	for i := 0; i < 129; i++ {
		tooMany[fmt.Sprint(i)] = nil
	}
	bad = append(bad, tooMany)
	for _, query := range bad {
		if got, err := app.UrlForQuery("items.show", path, query); err == nil || got != "" || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "\r") || strings.Contains(err.Error(), "\n") {
			t.Fatal("invalid query accepted or reflected", got, err)
		}
	}
	// Both total value count and the serialized byte bound include every key.
	if got, err := app.UrlForQuery("items.show", path, map[string][]string{"a": make([]string, 256), "b": make([]string, 257)}); err == nil || got != "" {
		t.Fatal("split value count bypassed bound")
	}
	for _, query := range []map[string][]string{
		{strings.Repeat("k", 128): {""}}, {"q": {strings.Repeat("a", 4096)}}, {"q": make([]string, 512)},
		{"q": {strings.Repeat("a", 4096), strings.Repeat("b", 4091)}},
		{"q": {strings.Repeat("%", 1365), strings.Repeat("%", 1364)}},
	} {
		generated, err := app.UrlForQuery("items.show", path, query)
		if err != nil {
			t.Fatal("valid query boundary refused", err)
		}
		parsed, _ := url.Parse(generated)
		decoded, err := url.ParseQuery(parsed.RawQuery)
		if err != nil || len(parsed.RawQuery) > 8192 || !reflect.DeepEqual(map[string][]string(decoded), query) {
			t.Fatal("valid query boundary changed", len(parsed.RawQuery), err)
		}
	}
	keys := make(map[string][]string)
	for i := 0; i < 128; i++ {
		keys[fmt.Sprint(i)] = []string{"v"}
	}
	if _, err := app.UrlForQuery("items.show", path, keys); err != nil {
		t.Fatal("128 query keys refused", err)
	}
	if _, err := app.UrlForQuery("missing", nil, nil); err == nil {
		t.Fatal("unknown route accepted")
	}
	for _, values := range []map[string]string{nil, {"id": "a/b"}, {"id": "42", "extra": "v"}} {
		if _, err := app.UrlForQuery("items.show", values, nil); err == nil {
			t.Fatal("query bypassed path validation")
		}
	}
	detached := NewRouteGroup(app.Native().Group("/detached"))
	if _, err := detached.UrlForQuery("items.show", path, nil); err == nil {
		t.Fatal("detached group used application route table")
	}
}

func TestNamedRouteQueryConcurrentGeneration(t *testing.T) {
	app, group := queryRouteApp(t)
	path := map[string]string{"id": "42"}
	query := map[string][]string{"tag": {"b", "a"}, "q": {"x y"}}
	var workers sync.WaitGroup
	for i := 0; i < 64; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			generate := app.UrlForQuery
			if i%2 != 0 {
				generate = group.UrlForQuery
			}
			got, err := generate("items.show", path, query)
			if err != nil || got != "/api/v1/items/42?q=x+y&tag=b&tag=a" {
				t.Error("concurrent URL changed", got, err)
			}
		}(i)
	}
	workers.Wait()
}

func TestQueryAllRequestIsolationAndEmptyValues(t *testing.T) {
	app := createApplication()
	app.Get("/", func(c *Context) {
		want := []string{"", "two words", "a+b"}
		if got := c.QueryAll("tag"); !reflect.DeepEqual(got, want) {
			t.Error("repeated values changed", got)
		}
		if c.Query("tag") != "" || c.QueryOr("tag", "fallback") != "" {
			t.Error("single query semantics changed")
		}
		if c.QueryOr("missing", "fallback") != "fallback" {
			t.Error("missing query fallback changed")
		}
		all := c.QueryAll("tag")
		all[0] = "mutation"
		if !reflect.DeepEqual(c.QueryAll("tag"), want) {
			t.Error("array mutation changed request cache")
		}
		c.Status(204)
	})
	var workers sync.WaitGroup
	for i := 0; i < 32; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			response, err := app.TestClient().Get("/?tag=&tag=two+words&tag=a%2Bb")
			if err != nil || response.Status() != http.StatusNoContent {
				t.Error(response, err)
			}
		}()
	}
	workers.Wait()
}
