package kranbelk

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestOriginProtectionConfigurationAndSnapshots(t *testing.T) {
	defaults := defaultOriginProtectionOptions([]string{"https://app.example"})
	if defaults.AllowMissing {
		t.Fatal("origin evidence is optional by default")
	}
	invalid := [][]string{nil, {}, {"*"}, {"null"}, {"https://app.example/"}, {"https://APP.example"}, {"https://user@app.example"}, {"https://app.example:443"}, {strings.Repeat("x", 2049)}}
	many := make([]string, 129)
	for i := range many {
		many[i] = "https://app.example"
	}
	invalid = append(invalid, many)
	for _, grouped := range []bool{false, true} {
		for i, origins := range invalid {
			t.Run(fmt.Sprintf("group=%v/invalid=%d", grouped, i), func(t *testing.T) {
				app := createApplication()
				options := defaultOriginProtectionOptions(origins)
				var err error
				if grouped {
					g := app.Group("/")
					err = g.OriginProtection(options)
					g.Post("/", func(c *Context) { c.Status(204) })
				} else {
					err = app.OriginProtection(options)
					app.Post("/", func(c *Context) { c.Status(204) })
				}
				r := corsRequest(app, "POST", "/", nil)
				if err == nil || r.Code != 204 || r.Header().Get("Vary") != "" {
					t.Fatal("invalid origin configuration changed middleware", err, r.Code, r.Header())
				}
			})
		}
	}
	app := createApplication()
	options := defaultOriginProtectionOptions([]string{"https://app.example", "https://app.example", "http://localhost:5173", "https://[2001:db8::1]:8443"})
	if err := app.OriginProtection(options); err != nil {
		t.Fatal(err)
	}
	options.AllowedOrigins[0] = "https://evil.example"
	options.AllowMissing = true
	app.Post("/", func(c *Context) { c.Status(204) })
	for _, origin := range []string{"https://app.example", "http://localhost:5173", "https://[2001:db8::1]:8443"} {
		if r := corsRequest(app, "POST", "/", http.Header{"Origin": {origin}}); r.Code != 204 {
			t.Fatal("valid captured origin refused", origin, r.Code)
		}
	}
	if corsRequest(app, "POST", "/", http.Header{"Origin": {"https://evil.example"}}).Code != 403 || corsRequest(app, "POST", "/", nil).Code != 403 {
		t.Fatal("origin options were not captured")
	}
}

func TestOriginProtectionEvidenceAndMetadataMatrix(t *testing.T) {
	cases := []struct {
		name             string
		headers          http.Header
		trusted, missing bool
	}{
		{"absent", nil, false, true},
		{"origin", http.Header{"Origin": {"https://app.example"}}, true, false},
		{"referrer", http.Header{"Referer": {"https://app.example/path?private=query"}}, true, false},
		{"referrer-root", http.Header{"Referer": {"https://app.example"}}, true, false},
		{"origin-precedence", http.Header{"Origin": {"https://app.example"}, "Referer": {"https://evil.example/"}}, true, false},
		{"origin-no-fallback", http.Header{"Origin": {"https://evil.example"}, "Referer": {"https://app.example/"}}, false, false},
		{"opaque-no-fallback", http.Header{"Origin": {"null"}, "Referer": {"https://app.example/"}}, false, false},
		{"duplicate-origin", http.Header{"Origin": {"https://app.example", "https://app.example"}}, false, false},
		{"origin-list", http.Header{"Origin": {"https://app.example https://evil.example"}}, false, false},
		{"empty-origin", http.Header{"Origin": {""}}, false, false},
		{"origin-path", http.Header{"Origin": {"https://app.example/"}}, false, false},
		{"suffix-origin", http.Header{"Origin": {"https://app.example.evil.example"}}, false, false},
		{"wrong-referrer", http.Header{"Referer": {"https://evil.example/path"}}, false, false},
		{"empty-referrer", http.Header{"Referer": {""}}, false, false},
		{"duplicate-referrer", http.Header{"Referer": {"https://app.example/", "https://app.example/"}}, false, false},
		{"userinfo-referrer", http.Header{"Referer": {"https://evil@app.example/path"}}, false, false},
		{"reverse-userinfo", http.Header{"Referer": {"https://app.example@evil.example/path"}}, false, false},
		{"suffix-referrer", http.Header{"Referer": {"https://app.example.evil.example/path"}}, false, false},
		{"relative-referrer", http.Header{"Referer": {"/path"}}, false, false},
		{"fragment-referrer", http.Header{"Referer": {"https://app.example/path#fragment"}}, false, false},
		{"empty-fragment", http.Header{"Referer": {"https://app.example/path#"}}, false, false},
		{"whitespace-referrer", http.Header{"Referer": {"https://app.example/path with spaces"}}, false, false},
		{"opaque-referrer", http.Header{"Referer": {"https:app.example/path"}}, false, false},
		{"malformed-referrer", http.Header{"Referer": {"https://app.example/%zz"}}, false, false},
		{"oversize-origin", http.Header{"Origin": {"https://app.example" + strings.Repeat("x", 2048)}}, false, false},
		{"oversize-referrer", http.Header{"Referer": {"https://app.example/" + strings.Repeat("x", 8192)}}, false, false},
		{"forwarding-spoof", http.Header{"X-Forwarded-Host": {"app.example"}, "X-Forwarded-Proto": {"https"}}, false, true},
	}
	for _, allowMissing := range []bool{false, true} {
		for _, grouped := range []bool{false, true} {
			for _, site := range []string{"", "same-origin", "same-site", "cross-site", "none"} {
				for _, test := range cases {
					t.Run(fmt.Sprintf("missing=%v/group=%v/site=%s/%s", allowMissing, grouped, site, test.name), func(t *testing.T) {
						app := createApplication()
						options := defaultOriginProtectionOptions([]string{"https://app.example"})
						options.AllowMissing = allowMissing
						calls := 0
						handler := func(c *Context) { calls++; c.Status(204) }
						if grouped {
							g := app.Group("/api").Group("/v1")
							if err := g.OriginProtection(options); err != nil {
								t.Fatal(err)
							}
							g.Post("/", handler)
						} else {
							if err := app.OriginProtection(options); err != nil {
								t.Fatal(err)
							}
							app.Post("/api/v1/", handler)
						}
						headers := test.headers.Clone()
						if headers == nil {
							headers = http.Header{}
						}
						if site != "" {
							headers.Set("Sec-Fetch-Site", site)
						}
						request := httptest.NewRequest("POST", "/api/v1/", nil)
						request.Host = "app.example"
						request.URL.Scheme = "https"
						request.Header = headers
						body := &observedBody{reader: strings.NewReader("must remain unread")}
						request.Body = body
						response := httptest.NewRecorder()
						app.Native().ServeHTTP(response, request)
						accepted := test.trusted || (test.missing && allowMissing && site != "cross-site" && site != "same-site")
						want, wantCalls := 403, 0
						if accepted {
							want, wantCalls = 204, 1
						}
						if response.Code != want || calls != wantCalls || body.reads != 0 || body.closes != 0 {
							t.Fatal(response.Code, response.Body.String(), calls, body)
						}
						for _, name := range []string{"Origin", "Referer", "Sec-Fetch-Site"} {
							if !hasVary(response.Header(), name) {
								t.Error("missing cache variation", name)
							}
						}
						if !accepted && (response.Body.String() != `{"error":"origin_forbidden"}` || response.Header().Get("Cache-Control") != "no-store") {
							t.Fatal("origin refusal leaked metadata", response.Body.String(), response.Header())
						}
					})
				}
			}
		}
	}
}

func TestOriginProtectionMalformedFetchMetadataAndSafeMethods(t *testing.T) {
	for _, site := range [][]string{{""}, {"SAME-ORIGIN"}, {"same-origin "}, {"same-origin, cross-site"}, {"future-value"}, {"same-origin", "same-origin"}} {
		app := createApplication()
		o := defaultOriginProtectionOptions([]string{"https://app.example"})
		o.AllowMissing = true
		app.OriginProtection(o)
		app.Post("/", func(c *Context) { t.Error("invalid Fetch Metadata reached handler"); c.Status(204) })
		r := corsRequest(app, "POST", "/", http.Header{"Origin": {"https://app.example"}, "Sec-Fetch-Site": site})
		if r.Code != 403 {
			t.Fatal("ambiguous metadata accepted", site, r.Code)
		}
	}
	for _, method := range []string{"GET", "HEAD", "OPTIONS", "POST", "PUT", "PATCH", "DELETE", "TRACE", "CUSTOM"} {
		app := createApplication()
		app.OriginProtection(defaultOriginProtectionOptions([]string{"https://app.example"}))
		app.Handle(method, "/", func(c *Context) { c.Status(204) })
		r := corsRequest(app, method, "/", http.Header{"Origin": {"null"}, "Sec-Fetch-Site": {"bad", "bad"}})
		want := 403
		if method == "GET" || method == "HEAD" || method == "OPTIONS" {
			want = 204
		}
		if r.Code != want {
			t.Fatal("method scope", method, r.Code)
		}
	}
}

func TestOriginProtectionScopesResponsesAndCancellation(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		app := createApplication()
		app.SecurityHeaders(defaultSecurityHeadersOptions())
		app.Cors(defaultCORSOptions([]string{"https://app.example"}))
		o := defaultOriginProtectionOptions([]string{"https://app.example"})
		if grouped {
			g := app.Group("/api")
			g.OriginProtection(o)
			g.Post("/", func(c *Context) { c.Status(204) })
		} else {
			app.OriginProtection(o)
			app.Post("/api/", func(c *Context) { c.Status(204) })
		}
		app.Post("/outside", func(c *Context) { c.Status(204) })
		for _, test := range []struct {
			method, path string
			want         int
		}{{"POST", "/api/", 403}, {"POST", "/outside", 403}, {"POST", "/missing", 403}, {"PUT", "/api/", 403}} {
			want := test.want
			if grouped && test.path != "/api/" {
				if test.path == "/outside" {
					want = 204
				} else {
					want = 404
				}
			}
			if grouped && test.method == "PUT" {
				want = 405
			}
			r := corsRequest(app, test.method, test.path, nil)
			if r.Code != want {
				t.Fatal("fallback scope", grouped, test, r.Code)
			}
		}
		headers := http.Header{"Origin": {"https://app.example"}, "Access-Control-Request-Method": {"POST"}}
		if r := corsRequest(app, "OPTIONS", "/api/", headers); r.Code != 204 || r.Header().Get("Access-Control-Allow-Origin") == "" {
			t.Fatal("preflight blocked", r.Code, r.Header())
		}
		r := corsRequest(app, "POST", "/api/", http.Header{"Sec-Fetch-Site": {"cross-site"}})
		if r.Code != 403 || r.Header().Get("X-Frame-Options") != "DENY" {
			t.Fatal("refusal lost preceding security headers", r.Code, r.Header())
		}
	}
	for _, mode := range []string{"canceled", "committed", "aborted"} {
		app := createApplication()
		app.Use(func(c *Context) {
			switch mode {
			case "canceled":
				ctx, cancel := context.WithCancel(c.RequestContext())
				cancel()
				c.Native().Request = c.Native().Request.WithContext(ctx)
			case "committed":
				c.Text(202, "already sent")
			case "aborted":
				c.Abort()
			}
			c.Next()
		})
		app.OriginProtection(defaultOriginProtectionOptions([]string{"https://app.example"}))
		app.Post("/", func(c *Context) { t.Error("response state ignored"); c.Status(204) })
		r := corsRequest(app, "POST", "/", http.Header{"Origin": {"https://app.example"}})
		want := 500
		if mode == "committed" {
			want = 202
		}
		if mode == "aborted" {
			want = 200
		}
		if r.Code != want {
			t.Fatal(mode, r.Code, r.Body.String())
		}
	}
}

func TestOriginProtectionCSRFCompositionAndConcurrentRequests(t *testing.T) {
	token := createCSRFToken()
	app := createApplication()
	app.OriginProtection(defaultOriginProtectionOptions([]string{"https://app.example"}))
	lookups := 0
	app.Csrf(defaultCSRFOptions(), func(*Context) (string, error) { lookups++; return token, nil })
	app.Post("/", func(c *Context) { c.Status(204) })
	for _, test := range []struct {
		origin, proof string
		want          int
	}{{"https://evil.example", token, 403}, {"https://app.example", "", 403}, {"https://app.example", token, 204}} {
		r := corsRequest(app, "POST", "/", http.Header{"Origin": {test.origin}, "X-Csrf-Token": {test.proof}})
		if r.Code != test.want {
			t.Fatal(r.Code, r.Body.String())
		}
	}
	if lookups != 1 {
		t.Fatal("rejected origin/absent token reached lookup", lookups)
	}
	app = createApplication()
	app.OriginProtection(defaultOriginProtectionOptions([]string{"https://app.example"}))
	app.Post("/", func(c *Context) { c.Status(204) })
	var group sync.WaitGroup
	for i := 0; i < 64; i++ {
		group.Add(1)
		go func(allowed bool) {
			defer group.Done()
			origin := "https://evil.example"
			want := 403
			if allowed {
				origin = "https://app.example"
				want = 204
			}
			if r := corsRequest(app, "POST", "/", http.Header{"Origin": {origin}, "Sec-Fetch-Site": {"cross-site"}}); r.Code != want {
				t.Error("concurrent policy state mixed", r.Code)
			}
		}(i%2 == 0)
	}
	group.Wait()
}

func TestOriginProtectionRealHTTPAndVaryMerging(t *testing.T) {
	app := createApplication()
	app.Use(func(c *Context) { c.SetHeader("Vary", "Accept-Encoding, origin"); c.Next() })
	app.OriginProtection(defaultOriginProtectionOptions([]string{"https://app.example"}))
	app.Post("/", func(c *Context) { c.Status(204) })
	server := httptest.NewServer(app.Native())
	defer server.Close()
	for _, origin := range []string{"https://app.example", "https://app.example.evil.example"} {
		request, err := http.NewRequest("POST", server.URL+"/", strings.NewReader("unread by policy"))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Origin", origin)
		request.Header.Set("Sec-Fetch-Site", "cross-site")
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
		want := 403
		if origin == "https://app.example" {
			want = 204
		}
		if response.StatusCode != want || !hasVary(response.Header, "Accept-Encoding") || !hasVary(response.Header, "Referer") || !hasVary(response.Header, "Sec-Fetch-Site") {
			t.Fatal(response.StatusCode, response.Header)
		}
	}
}
