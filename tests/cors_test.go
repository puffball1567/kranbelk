package kranbelk

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func corsRequest(app *Application, method, path string, headers http.Header) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, nil)
	request.Header = headers.Clone()
	response := httptest.NewRecorder()
	app.Native().ServeHTTP(response, request)
	return response
}
func hasVary(header http.Header, want string) bool {
	for _, line := range header.Values("Vary") {
		for _, value := range strings.Split(line, ",") {
			if strings.EqualFold(strings.TrimSpace(value), want) {
				return true
			}
		}
	}
	return false
}

func TestCORSActualScopeMatrix(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		for _, credentials := range []bool{false, true} {
			for _, origin := range []string{"", "https://web.example", "https://other.example", "https://denied.example", "null", "https://web.example/", "https://WEB.example", "https://web.example, https://other.example"} {
				t.Run(fmt.Sprintf("group=%v/credentials=%v/origin=%q", grouped, credentials, origin), func(t *testing.T) {
					app := createApplication()
					options := defaultCORSOptions([]string{"https://web.example", "https://other.example"})
					options.AllowCredentials = credentials
					calls := 0
					handler := func(c *Context) { calls++; c.Text(200, "ok") }
					if grouped {
						group := app.Group("/api")
						if err := group.Cors(options); err != nil {
							t.Fatal(err)
						}
						group.Get("/resource", handler)
					} else {
						if err := app.Cors(options); err != nil {
							t.Fatal(err)
						}
						app.Get("/api/resource", handler)
					}
					app.Get("/outside", handler)
					headers := http.Header{}
					if origin != "" {
						headers.Set("Origin", origin)
					}
					response := corsRequest(app, "GET", "/api/resource", headers)
					allowed := origin == "https://web.example" || origin == "https://other.example"
					if allowed || origin == "" {
						if response.Code != 200 || calls != 1 {
							t.Fatalf("response = %d; calls=%d", response.Code, calls)
						}
					} else {
						if response.Code != 403 || calls != 0 || response.Body.String() != `{"error":"cors_forbidden"}` {
							t.Fatalf("response = %d %s; calls=%d", response.Code, response.Body.String(), calls)
						}
					}
					if !hasVary(response.Header(), "Origin") {
						t.Fatal("missing cache variation")
					}
					if allowed {
						if response.Header().Get("Access-Control-Allow-Origin") != origin {
							t.Fatal(response.Header())
						}
						if (response.Header().Get("Access-Control-Allow-Credentials") == "true") != credentials {
							t.Fatal(response.Header())
						}
						if !strings.EqualFold(response.Header().Get("Access-Control-Expose-Headers"), "X-Request-ID") {
							t.Fatal(response.Header())
						}
					} else if response.Header().Get("Access-Control-Allow-Origin") != "" {
						t.Fatal("origin granted for rejected/non-CORS request")
					}
					outside := corsRequest(app, "GET", "/outside", http.Header{"Origin": {"https://denied.example"}})
					if grouped {
						if outside.Code != 200 || hasVary(outside.Header(), "Origin") {
							t.Fatal("group policy leaked")
						}
					} else if outside.Code != 403 {
						t.Fatal("application policy missing")
					}
				})
			}
		}
	}
}

func TestCORSPreflightMatrix(t *testing.T) {
	cases := []struct {
		name             string
		methods, headers []string
		status           int
	}{
		{"allowed", []string{"POST"}, []string{"authorization, CONTENT-TYPE"}, 204},
		{"no-headers", []string{"GET"}, nil, 204},
		{"duplicates", []string{"POST"}, []string{"authorization, Authorization", "content-type"}, 204},
		{"denied-method", []string{"DELETE"}, nil, 403},
		{"lowercase-method", []string{"post"}, nil, 403},
		{"empty-method", []string{""}, nil, 403},
		{"multiple-methods", []string{"GET", "POST"}, nil, 403},
		{"method-list", []string{"GET, POST"}, nil, 403},
		{"method-whitespace", []string{" POST"}, nil, 403},
		{"denied-header", []string{"POST"}, []string{"x-secret"}, 403},
		{"empty-header", []string{"POST"}, []string{""}, 403},
		{"empty-list-item", []string{"POST"}, []string{"content-type,"}, 403},
		{"invalid-header", []string{"POST"}, []string{"x invalid"}, 403},
	}
	for _, grouped := range []bool{false, true} {
		for _, test := range cases {
			t.Run(fmt.Sprintf("group=%v/%s", grouped, test.name), func(t *testing.T) {
				app := createApplication()
				options := defaultCORSOptions([]string{"https://web.example"})
				options.AllowedMethods = []string{"GET", "POST"}
				options.AllowCredentials = true
				options.MaxAge = 600 * time.Second
				calls := 0
				auth := 0
				handler := func(c *Context) { calls++; c.Text(200, "controller") }
				authenticate := func(c *Context) { auth++; c.Next() }
				if grouped {
					group := app.Group("/api")
					if err := group.Cors(options); err != nil {
						t.Fatal(err)
					}
					group.Use(authenticate)
					group.Options("/resource", handler)
					group.Post("/resource", handler)
				} else {
					if err := app.Cors(options); err != nil {
						t.Fatal(err)
					}
					app.Use(authenticate)
					app.Options("/api/resource", handler)
					app.Post("/api/resource", handler)
				}
				headers := http.Header{"Origin": {"https://web.example"}, "Access-Control-Request-Method": test.methods, "Access-Control-Request-Headers": test.headers}
				response := corsRequest(app, "OPTIONS", "/api/resource", headers)
				if response.Code != test.status || calls != 0 || auth != 0 {
					t.Fatalf("response = %d; handler=%d auth=%d", response.Code, calls, auth)
				}
				for _, name := range []string{"Origin", "Access-Control-Request-Method", "Access-Control-Request-Headers"} {
					if !hasVary(response.Header(), name) {
						t.Fatalf("missing Vary: %s", name)
					}
				}
				if test.status == 204 {
					if response.Body.Len() != 0 || response.Header().Get("Access-Control-Allow-Origin") != "https://web.example" || response.Header().Get("Access-Control-Allow-Credentials") != "true" || response.Header().Get("Access-Control-Allow-Methods") != "GET, POST" || response.Header().Get("Access-Control-Allow-Headers") != "Content-Type, Authorization" || response.Header().Get("Access-Control-Max-Age") != "600" || response.Header().Get("Access-Control-Expose-Headers") != "" {
						t.Fatal(response.Header(), response.Body.String())
					}
				} else {
					if response.Header().Get("Access-Control-Allow-Origin") != "" || response.Header().Get("Access-Control-Allow-Methods") != "" {
						t.Fatal("failed preflight granted headers")
					}
				}
			})
		}
	}
}

func TestCORSConfigurationAndOriginBoundaries(t *testing.T) {
	valid := []string{"https://example.com", "http://localhost", "http://localhost:5173", "http://127.0.0.1:8080", "https://[::1]:8443", "https://[::1]", "https://[::ffff:192.0.2.1]", "https://sub_domain.example", "https://xn--r8jz45g.example", "https://example.com.", "http://example.com:0", "https://example.com:65535", "null"}
	invalid := []string{"", " ", "https://EXAMPLE.com", "HTTPS://example.com", "https://example.com/", "https://example.com/path", "https://example.com?", "https://example.com?query=1", "https://example.com#fragment", "https://user:pass@example.com", "https://例.example", "ftp://example.com", "file:///tmp/index.html", "https://*.example.com", "https://example.com:", "https://example.com:abc", "https://example.com:65536", "https://example.com:00443", "https://example.com:443", "http://example.com:80", "https://example.com:-1", "https://[not-ip]", "https://[127.0.0.1]", "https://example.com\r\nInjected: true", "https://exa mple.com", "https://"}
	for _, origin := range valid {
		if !validCORSOrigin(origin) {
			t.Errorf("valid origin rejected: %q", origin)
		}
	}
	for _, origin := range invalid {
		if validCORSOrigin(origin) {
			t.Errorf("invalid origin accepted: %q", origin)
		}
	}
	cases := []struct {
		name   string
		update func(*CORSOptions)
	}{
		{"origins", func(o *CORSOptions) { o.AllowedOrigins = nil }}, {"methods", func(o *CORSOptions) { o.AllowedMethods = nil }},
		{"bad-origin", func(o *CORSOptions) { o.AllowedOrigins = []string{"https://example.com/"} }},
		{"wildcard-credentials", func(o *CORSOptions) { o.AllowedOrigins = []string{"*"}; o.AllowCredentials = true }},
		{"mixed-wildcard", func(o *CORSOptions) { o.AllowedOrigins = []string{"*", "https://web.example"} }},
		{"negative-age", func(o *CORSOptions) { o.MaxAge = -time.Second }}, {"fractional-age", func(o *CORSOptions) { o.MaxAge = time.Millisecond }},
		{"bad-method", func(o *CORSOptions) { o.AllowedMethods = []string{"GET\r\n"} }}, {"method-wildcard", func(o *CORSOptions) { o.AllowedMethods = []string{"*"} }},
		{"bad-header", func(o *CORSOptions) { o.AllowedHeaders = []string{"Bad Header"} }}, {"header-wildcard", func(o *CORSOptions) { o.AllowedHeaders = []string{"*"} }},
		{"bad-exposed", func(o *CORSOptions) { o.ExposedHeaders = []string{"X-Header\n"} }}, {"exposed-wildcard", func(o *CORSOptions) { o.ExposedHeaders = []string{"*"} }},
	}
	for _, grouped := range []bool{false, true} {
		for _, test := range cases {
			t.Run(fmt.Sprintf("group=%v/%s", grouped, test.name), func(t *testing.T) {
				app := createApplication()
				options := defaultCORSOptions([]string{"https://web.example"})
				test.update(&options)
				var err error
				if grouped {
					group := app.Group("/api")
					err = group.Cors(options)
					group.Get("/resource", func(c *Context) { c.Text(200, "ok") })
				} else {
					err = app.Cors(options)
					app.Get("/api/resource", func(c *Context) { c.Text(200, "ok") })
				}
				if err == nil {
					t.Fatal("invalid options accepted")
				}
				response := corsRequest(app, "GET", "/api/resource", http.Header{"Origin": {"https://denied.example"}})
				if response.Code != 200 || len(app.Routes()) != 1 || response.Header().Get("Vary") != "" {
					t.Fatal("invalid configuration changed router")
				}
			})
		}
	}
	options := defaultCORSOptions([]string{"https://web.example", "https://web.example"})
	options.AllowedMethods = []string{"GET", "GET", "CUSTOM"}
	options.AllowedHeaders = []string{"authorization", "Authorization"}
	options.ExposedHeaders = []string{"x-foo", "X-Foo"}
	checked, err := checkedCORSOptions(options)
	if err != nil || !reflect.DeepEqual(checked.AllowedOrigins, []string{"https://web.example"}) || !reflect.DeepEqual(checked.AllowedMethods, []string{"GET", "CUSTOM"}) || !reflect.DeepEqual(checked.AllowedHeaders, []string{"Authorization"}) || !reflect.DeepEqual(checked.ExposedHeaders, []string{"X-Foo"}) {
		t.Fatal(checked, err)
	}
}

func TestCORSWildcardNullMalformedAndSnapshots(t *testing.T) {
	for _, allowed := range []string{"*", "null"} {
		app := createApplication()
		options := defaultCORSOptions([]string{allowed})
		options.AllowedMethods = []string{"GET", "CUSTOM"}
		options.AllowedHeaders = nil
		options.ExposedHeaders = nil
		options.MaxAge = 0
		if err := app.Cors(options); err != nil {
			t.Fatal(err)
		}
		app.Get("/", func(c *Context) { c.Text(200, "ok") })
		app.Handle("CUSTOM", "/", func(c *Context) { c.Status(204) })
		for _, origin := range []string{"null", "https://web.example"} {
			response := corsRequest(app, "GET", "/", http.Header{"Origin": {origin}})
			if allowed == "*" || origin == "null" {
				if response.Code != 200 || response.Header().Get("Access-Control-Allow-Origin") != allowed || response.Header().Get("Access-Control-Allow-Credentials") != "" || response.Header().Get("Access-Control-Expose-Headers") != "" {
					t.Fatal(response.Code, response.Header())
				}
			} else if response.Code != 403 {
				t.Fatal(response.Code)
			}
		}
		response := corsRequest(app, "OPTIONS", "/", http.Header{"Origin": {"null"}, "Access-Control-Request-Method": {"CUSTOM"}})
		if response.Code != 204 || response.Header().Get("Access-Control-Max-Age") != "0" || response.Header().Get("Access-Control-Allow-Headers") != "" {
			t.Fatal(response.Code, response.Header())
		}
		response = corsRequest(app, "CUSTOM", "/", http.Header{"Origin": {"null"}})
		if response.Code != 204 {
			t.Fatal(response.Code)
		}
	}
	app := createApplication()
	options := defaultCORSOptions([]string{"https://web.example"})
	options.AllowedMethods = []string{"GET"}
	if err := app.Cors(options); err != nil {
		t.Fatal(err)
	}
	options.AllowedOrigins[0] = "https://changed.example"
	options.AllowedMethods[0] = "POST"
	options.AllowedHeaders[0] = "X-Changed"
	options.ExposedHeaders[0] = "X-Changed"
	options.AllowCredentials = true
	app.Get("/", func(c *Context) { c.Text(200, "ok") })
	response := corsRequest(app, "GET", "/", http.Header{"Origin": {"https://web.example"}})
	if response.Code != 200 || response.Header().Get("Access-Control-Allow-Credentials") != "" || strings.EqualFold(response.Header().Get("Access-Control-Expose-Headers"), "X-Changed") {
		t.Fatal("mutable options changed policy")
	}
	response = corsRequest(app, "OPTIONS", "/", http.Header{"Origin": {"https://web.example"}, "Access-Control-Request-Method": {"GET"}, "Access-Control-Request-Headers": {"content-type"}})
	if response.Code != 204 {
		t.Fatal("header snapshot lost")
	}
	for _, origins := range [][]string{{""}, {"https://web.example", "https://web.example"}, {"https://web.example,https://web.example"}} {
		response = corsRequest(app, "GET", "/", http.Header{"Origin": origins})
		if response.Code != 403 {
			t.Fatal("malformed origin accepted")
		}
	}
}

func TestCORSRoutingOrderingAndCommittedResponses(t *testing.T) {
	// Global CORS can answer preflight on 404/405 without an OPTIONS route.
	app := createApplication()
	app.Cors(defaultCORSOptions([]string{"https://web.example"}))
	app.Get("/", func(c *Context) { c.Text(200, "ok") })
	preflight := http.Header{"Origin": {"https://web.example"}, "Access-Control-Request-Method": {"POST"}}
	for _, path := range []string{"/", "/missing"} {
		response := corsRequest(app, "OPTIONS", path, preflight)
		if response.Code != 204 {
			t.Fatal(response.Code)
		}
	}
	for _, test := range []struct {
		method, path string
		status       int
	}{{"GET", "/missing", 404}, {"POST", "/", 405}} {
		response := corsRequest(app, test.method, test.path, http.Header{"Origin": {"https://web.example"}})
		if response.Code != test.status || response.Header().Get("Access-Control-Allow-Origin") == "" {
			t.Fatal(response.Code, response.Header())
		}
	}
	// Group policies need a matching OPTIONS route and do not alter fallback routes.
	app = createApplication()
	group := app.Group("/api")
	group.Cors(defaultCORSOptions([]string{"https://web.example"}))
	group.Get("/resource", func(c *Context) { c.Status(204) })
	for _, test := range []struct {
		path   string
		status int
	}{{"/api/resource", 405}, {"/api/missing", 404}} {
		response := corsRequest(app, "OPTIONS", test.path, preflight)
		if response.Code != test.status || response.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatal(response.Code, response.Header())
		}
	}
	group.Options("/resource", func(c *Context) { t.Fatal("preflight reached controller") })
	response := corsRequest(app, "OPTIONS", "/api/resource", preflight)
	if response.Code != 204 {
		t.Fatal(response.Code)
	}
	nested := group.Group("/nested")
	nested.Get("/resource", func(c *Context) { c.Status(204) })
	response = corsRequest(app, "GET", "/api/nested/resource", http.Header{"Origin": {"https://denied.example"}})
	if response.Code != 403 {
		t.Fatal("nested group did not inherit policy")
	}
	// OPTIONS without a preflight method remains an ordinary request.
	app = createApplication()
	app.Cors(defaultCORSOptions([]string{"https://web.example"}))
	calls := 0
	app.Options("/", func(c *Context) { calls++; c.Text(200, "ordinary") })
	for _, headers := range []http.Header{{"Origin": {"https://web.example"}}, {"Access-Control-Request-Method": {"GET"}}} {
		response = corsRequest(app, "OPTIONS", "/", headers)
		if response.Code != 200 || response.Body.String() != "ordinary" || !hasVary(response.Header(), "Access-Control-Request-Method") {
			t.Fatal(response.Code, response.Header())
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	// Early CORS grants remain on mapped errors and panic recovery.
	app = createApplication()
	app.Cors(defaultCORSOptions([]string{"https://web.example"}))
	app.GetResult("/error", func(*Context) error { return errors.New("private error") })
	app.Get("/panic", func(*Context) { panic("private error") })
	for _, path := range []string{"/error", "/panic"} {
		response = corsRequest(app, "GET", path, http.Header{"Origin": {"https://web.example"}})
		if response.Code != 500 || response.Header().Get("Access-Control-Allow-Origin") != "https://web.example" {
			t.Fatal(response.Code, response.Header())
		}
	}
	// A policy never overwrites a body committed by earlier middleware.
	for _, method := range []string{"GET", "OPTIONS"} {
		for _, origin := range []string{"https://web.example", "https://denied.example"} {
			app = createApplication()
			app.Use(func(c *Context) { c.Text(202, "committed") })
			app.Cors(defaultCORSOptions([]string{"https://web.example"}))
			app.Get("/", func(c *Context) { t.Fatal("rejected/preflight request reached controller") })
			headers := http.Header{"Origin": {origin}, "Access-Control-Request-Method": {"GET"}}
			if method == "GET" && origin == "https://web.example" {
				continue
			}
			response = corsRequest(app, method, "/", headers)
			if response.Code != 202 || response.Body.String() != "committed" {
				t.Fatal(response.Code, response.Body.String())
			}
		}
	}
}

func TestCORSVaryAndNestedCredentials(t *testing.T) {
	for _, vary := range [][]string{{"Accept-Encoding"}, {"origin, ACCEPT-ENCODING"}, {"*"}, {"Origin", "Access-Control-Request-Method, Access-Control-Request-Headers"}} {
		app := createApplication()
		app.Use(func(c *Context) {
			for _, line := range vary {
				c.Native().Writer.Header().Add("Vary", line)
			}
		})
		app.Cors(defaultCORSOptions([]string{"https://web.example"}))
		app.Get("/", func(c *Context) { c.Status(204) })
		response := corsRequest(app, "OPTIONS", "/", http.Header{"Origin": {"https://web.example"}, "Access-Control-Request-Method": {"GET"}})
		if response.Code != 204 {
			t.Fatal(response.Code)
		}
		if vary[0] == "*" {
			if len(response.Header().Values("Vary")) != 1 {
				t.Fatal("Vary wildcard was changed")
			}
		} else {
			for _, name := range []string{"Origin", "Access-Control-Request-Method", "Access-Control-Request-Headers"} {
				if !hasVary(response.Header(), name) {
					t.Fatal(response.Header())
				}
			}
			if !hasVary(response.Header(), "Accept-Encoding") && len(vary) == 1 {
				t.Fatal("Vary was overwritten")
			}
		}
	}
	// The inner policy clears broader credentials/exposure on actual requests.
	app := createApplication()
	outer := defaultCORSOptions([]string{"https://web.example"})
	outer.AllowCredentials = true
	outer.ExposedHeaders = []string{"X-Private"}
	app.Cors(outer)
	group := app.Group("/api")
	inner := defaultCORSOptions([]string{"https://web.example"})
	inner.ExposedHeaders = nil
	group.Cors(inner)
	group.Get("/", func(c *Context) { c.Status(204) })
	response := corsRequest(app, "GET", "/api/", http.Header{"Origin": {"https://web.example"}})
	if response.Code != 204 || response.Header().Get("Access-Control-Allow-Credentials") != "" || response.Header().Get("Access-Control-Expose-Headers") != "" {
		t.Fatal(response.Code, response.Header())
	}
	response = corsRequest(app, "GET", "/api/", http.Header{"Origin": {"https://denied.example"}})
	if response.Code != 403 || response.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal(response.Code, response.Header())
	}
}

func TestCORSConcurrentIsolationAndLogs(t *testing.T) {
	app := createApplication()
	app.RequestIDs(false)
	var lock sync.Mutex
	var entries []RequestLog
	app.OnRequestLog(func(entry RequestLog) { lock.Lock(); defer lock.Unlock(); entries = append(entries, entry) })
	app.Cors(defaultCORSOptions([]string{"https://one.example", "https://two.example"}))
	app.Get("/", func(c *Context) { c.Status(204) })
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			origin := []string{"https://one.example", "https://two.example", "https://denied.example"}[i%3]
			response := corsRequest(app, "GET", "/", http.Header{"Origin": {origin}})
			status := 204
			if i%3 == 2 {
				status = 403
			} else if response.Header().Get("Access-Control-Allow-Origin") != origin {
				t.Error("origin leaked between requests")
			}
			if response.Code != status || response.Header().Get("X-Request-ID") == "" {
				t.Error("policy/log response mismatch")
			}
		}(i)
	}
	wg.Wait()
	if len(entries) != 32 {
		t.Fatal(len(entries))
	}
	for _, entry := range entries {
		if entry.RequestID == "" || entry.ErrorCount != 0 || (entry.Status != 204 && entry.Status != 403) {
			t.Fatal(entry)
		}
	}
}
