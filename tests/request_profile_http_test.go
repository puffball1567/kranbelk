package kranbelk

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
)

func profileHTTPApp(t *testing.T, verify func(*Context) (bool, error)) (*Application, *RequestProfiler) {
	t.Helper()
	profiler, err := createRequestProfiler(profilerOptions(4))
	if err != nil {
		t.Fatal(err)
	}
	app := createApplication()
	if err := app.ProfileRequests(profiler); err != nil {
		t.Fatal(err)
	}
	handler, err := profiler.Handler(verify)
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		app.HandleResult(method, "/_profiler", handler)
	}
	app.GetNamed("orders.show", "/orders/:id", func(c *Context) { c.Text(200, "private-response") })
	return app, profiler
}

func profileHTTPRequest(app *Application, peer, host, method string, headers http.Header, secure bool) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "http://"+host+"/_profiler", nil)
	request.RemoteAddr, request.Host, request.Header = peer, host, headers.Clone()
	if secure {
		request.TLS = &tls.ConnectionState{}
	}
	response := httptest.NewRecorder()
	app.Native().ServeHTTP(response, request)
	return response
}

func assertProfilePrivateHeaders(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	h := response.Header()
	if h.Get("Cache-Control") != "no-store" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" || h.Get("Referrer-Policy") != "no-referrer" || h.Get("Cross-Origin-Resource-Policy") != "same-origin" || !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'; sandbox") {
		t.Fatal("inspector response policy missing", h)
	}
	for _, name := range []string{"Access-Control-Allow-Origin", "Access-Control-Allow-Credentials", "Access-Control-Expose-Headers", "ETag", "Last-Modified", "Refresh"} {
		if h.Get(name) != "" {
			t.Fatal("inspector inherited unsafe headers", name)
		}
	}
}

func TestProfileHTTPRequiresEnabledCollectorAndAuthorization(t *testing.T) {
	for _, options := range []RequestProfilerOptions{defaultRequestProfilerOptions(), {Enabled: true, Environment: "production", Capacity: 1}} {
		profiler := NewRequestProfiler(options)
		if _, err := profiler.Handler(func(*Context) (bool, error) { return true, nil }); err == nil {
			t.Fatal("disabled inspector handler created")
		}
	}
	profiler, _ := createRequestProfiler(profilerOptions(1))
	if _, err := profiler.Handler(nil); err == nil {
		t.Fatal("missing authorization accepted")
	}
	profiler.Close()
	if _, err := profiler.Handler(func(*Context) (bool, error) { return true, nil }); err == nil {
		t.Fatal("closed inspector handler created")
	}
}

func TestProfileHTTPGuardsNetworkHostAndBrowserContextBeforeAuthorization(t *testing.T) {
	tests := []struct {
		name, peer, host, method string
		headers                  http.Header
		secure                   bool
		status                   int
	}{
		{"v4", "127.0.0.1:3456", "127.0.0.1:8080", "GET", nil, false, 200},
		{"localhost", "127.4.5.6:3456", "localhost", "GET", nil, false, 200},
		{"v6", "[::1]:3456", "[::1]:8080", "GET", nil, false, 200},
		{"mapped", "[::ffff:127.0.0.1]:3456", "[::ffff:127.0.0.2]", "GET", nil, false, 200},
		{"same-origin", "127.0.0.1:3456", "localhost:8080", "GET", http.Header{"Origin": {"http://localhost:8080"}, "Sec-Fetch-Site": {"same-origin"}}, false, 200},
		{"navigation", "127.0.0.1:3456", "localhost", "GET", http.Header{"Sec-Fetch-Site": {"none"}}, false, 200},
		{"tls", "[::1]:3456", "localhost", "GET", http.Header{"Origin": {"https://localhost"}}, true, 200},
		{"remote", "192.0.2.1:3456", "localhost", "GET", http.Header{"X-Forwarded-For": {"127.0.0.1"}, "Forwarded": {"for=127.0.0.1"}}, false, 404},
		{"malformed-peer", "127.0.0.1", "localhost", "GET", nil, false, 404},
		{"unix-peer", "@local", "localhost", "GET", nil, false, 404},
		{"zone", "[::1%lo]:3456", "localhost", "GET", nil, false, 404},
		{"rebound-host", "127.0.0.1:3456", "attacker.example", "GET", http.Header{"X-Forwarded-Host": {"localhost"}}, false, 404},
		{"remote-host", "127.0.0.1:3456", "192.0.2.1", "GET", nil, false, 404},
		{"similar-host", "127.0.0.1:3456", "localhost.attacker.example", "GET", nil, false, 404},
		{"cross-site", "127.0.0.1:3456", "localhost", "GET", http.Header{"Sec-Fetch-Site": {"cross-site"}}, false, 404},
		{"same-site", "127.0.0.1:3456", "localhost", "GET", http.Header{"Sec-Fetch-Site": {"same-site"}}, false, 404},
		{"unknown-site", "127.0.0.1:3456", "localhost", "GET", http.Header{"Sec-Fetch-Site": {""}}, false, 404},
		{"duplicate-site", "127.0.0.1:3456", "localhost", "GET", http.Header{"Sec-Fetch-Site": {"none", "same-origin"}}, false, 404},
		{"foreign-origin", "127.0.0.1:3456", "localhost", "GET", http.Header{"Origin": {"http://attacker.example"}}, false, 404},
		{"null-origin", "127.0.0.1:3456", "localhost", "GET", http.Header{"Origin": {"null"}}, false, 404},
		{"duplicate-origin", "127.0.0.1:3456", "localhost", "GET", http.Header{"Origin": {"http://localhost", "http://localhost"}}, false, 404},
		{"forwarded-scheme", "127.0.0.1:3456", "localhost", "GET", http.Header{"Origin": {"https://localhost"}, "X-Forwarded-Proto": {"https"}}, false, 404},
	}
	for _, method := range []string{"HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		tests = append(tests, struct {
			name, peer, host, method string
			headers                  http.Header
			secure                   bool
			status                   int
		}{method, "127.0.0.1:3456", "localhost", method, nil, false, 404})
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			app, profiler := profileHTTPApp(t, func(*Context) (bool, error) { calls++; return true, nil })
			app.TrustedProxies([]string{"0.0.0.0/0", "::/0"})
			response := profileHTTPRequest(app, test.peer, test.host, test.method, test.headers, test.secure)
			if response.Code != test.status {
				t.Fatal(response.Code, response.Body.String())
			}
			if (test.status == 200 && calls != 1) || (test.status != 200 && calls != 0) {
				t.Fatal("network/browser denial reached authorization", calls)
			}
			if test.status == 404 && response.Body.Len() != 0 {
				t.Fatal("denial leaked profile data")
			}
			if len(profiler.Snapshot()) != 0 {
				t.Fatal("inspector recorded itself")
			}
			assertProfilePrivateHeaders(t, response)
		})
	}
}

func TestProfileHTTPRejectsMalformedOrDisagreeingAuthority(t *testing.T) {
	app, _ := profileHTTPApp(t, func(*Context) (bool, error) { t.Fatal("invalid authority reached authorization"); return false, nil })
	for _, host := range []string{"", "localhost:0", "localhost:080", "localhost:65536", "localhost@attacker.example", "[::1%lo]", "127.1", " localhost", "localhost\n"} {
		request := httptest.NewRequest("GET", "http://localhost/_profiler", nil)
		request.RemoteAddr, request.Host = "127.0.0.1:1", host
		response := httptest.NewRecorder()
		app.Native().ServeHTTP(response, request)
		if response.Code != 404 {
			t.Fatal(host, response.Code)
		}
	}
	request := httptest.NewRequest("GET", "http://attacker.example/_profiler", nil)
	request.RemoteAddr, request.Host = "127.0.0.1:1", "localhost"
	response := httptest.NewRecorder()
	app.Native().ServeHTTP(response, request)
	if response.Code != 404 {
		t.Fatal("absolute request authority bypassed host guard")
	}
}

func TestProfileHTTPAuthorizationErrorsCloseAndCanceledRequests(t *testing.T) {
	for _, mode := range []string{"denied", "error", "closed-before", "closed-during", "canceled", "written", "aborted"} {
		t.Run(mode, func(t *testing.T) {
			var profiler *RequestProfiler
			calls := 0
			app, collector := profileHTTPApp(t, func(c *Context) (bool, error) {
				calls++
				switch mode {
				case "denied":
					return false, nil
				case "error":
					return false, errors.New("private-authentication-error")
				case "closed-during":
					profiler.Close()
				case "written":
					c.Text(401, "authentication required")
				case "aborted":
					c.AbortWithStatus(403)
				}
				return true, nil
			})
			profiler = collector
			profiler.Record(profilerEntry())
			if mode == "closed-before" {
				profiler.Close()
			}
			request := httptest.NewRequest("GET", "http://localhost/_profiler", nil)
			request.RemoteAddr = "127.0.0.1:12345"
			if mode == "canceled" {
				ctx, cancel := context.WithCancel(request.Context())
				cancel()
				request = request.WithContext(ctx)
			}
			response := httptest.NewRecorder()
			app.Native().ServeHTTP(response, request)
			want := 404
			switch mode {
			case "error", "canceled":
				want = 500
			case "written":
				want = 401
			case "aborted":
				want = 403
			}
			if response.Code != want || strings.Contains(response.Body.String(), "private-") || strings.Contains(response.Body.String(), "Request profile") {
				t.Fatal(response.Code, response.Body.String())
			}
			if mode == "closed-before" && calls != 0 {
				t.Fatal("disabled inspector authorized request")
			}
			assertProfilePrivateHeaders(t, response)
		})
	}
}

func TestProfileHTTPFreshSnapshotAndTransport(t *testing.T) {
	app, profiler := profileHTTPApp(t, func(c *Context) (bool, error) { return c.Header("Authorization") == "Bearer test-only", nil })
	var logged atomic.Int64
	app.OnRequestLog(func(RequestLog) { logged.Add(1) })
	app.Use(func(c *Context) {
		for _, name := range []string{"Access-Control-Allow-Origin", "Access-Control-Allow-Credentials", "Access-Control-Expose-Headers", "ETag", "Last-Modified", "Refresh"} {
			c.SetHeader(name, "inherited")
		}
		c.Next()
	})
	// Routes capture the middleware present at registration, so mount a second
	// explicit inspector after the deliberately permissive middleware.
	handler, _ := profiler.Handler(func(c *Context) (bool, error) { return c.Header("Authorization") == "Bearer test-only", nil })
	app.GetResult("/inspect", handler)
	server := httptest.NewServer(app.Native())
	defer server.Close()
	for count := 0; count < 2; count++ {
		request, _ := http.NewRequest("GET", server.URL+"/inspect?private-query=secret", nil)
		request.Header.Set("Authorization", "Bearer test-only")
		request.Header.Set("If-None-Match", "inherited")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || response.StatusCode != 200 || response.Header.Get("Content-Type") != "text/html; charset=utf-8" {
			t.Fatal(response, err)
		}
		if strings.Contains(string(body), "private-") || !strings.Contains(string(body), "Reload this page to update") {
			t.Fatal("inspector leaked request data or used offline wording")
		}
		if count == 0 && !strings.Contains(string(body), "No requests recorded") {
			t.Fatal("empty inspector recorded itself")
		}
		if count == 1 && !strings.Contains(string(body), "orders.show") {
			t.Fatal("reload did not get current snapshot")
		}
		assertProfilePrivateHeaders(t, &httptest.ResponseRecorder{HeaderMap: response.Header})
		if count == 0 {
			result, err := http.Get(server.URL + "/orders/private-id")
			if err != nil {
				t.Fatal(err)
			}
			io.Copy(io.Discard, result.Body)
			result.Body.Close()
		}
	}
	if logged.Load() != 3 || len(profiler.Snapshot()) != 1 {
		t.Fatal("inspector suppressed logging or polluted profile", logged.Load(), profiler.Snapshot())
	}
}

func TestProfileHTTPPreservesEarlierWrittenOrAbortedResponses(t *testing.T) {
	profiler, _ := createRequestProfiler(profilerOptions(1))
	handler, _ := profiler.Handler(func(*Context) (bool, error) { t.Fatal("written response reached authorization"); return true, nil })
	for _, written := range []bool{false, true} {
		response := httptest.NewRecorder()
		native, _ := gin.CreateTestContext(response)
		if written {
			native.String(202, "earlier response")
		} else {
			native.AbortWithStatus(403)
		}
		if err := handler(NewContext(native)); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(response.Body.String(), "Request profile") || response.Header().Get("Cache-Control") != "" {
			t.Fatal("inspector changed an earlier response")
		}
	}
}

func TestProfileHTTPConcurrentRenderingAndShutdown(t *testing.T) {
	app, profiler := profileHTTPApp(t, func(*Context) (bool, error) { return true, nil })
	var workers sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for index := 0; index < 20; index++ {
				response := profileHTTPRequest(app, "127.0.0.1:12345", "localhost", "GET", nil, false)
				if response.Code != 200 && response.Code != 404 {
					t.Error("unexpected concurrent status", response.Code)
				}
				profiler.Record(profilerEntry())
				if index%2 == 0 {
					profiler.Clear()
				}
			}
		}()
	}
	workers.Add(1)
	go func() { defer workers.Done(); profiler.Close() }()
	workers.Wait()
	if profiler.Enabled() || len(profiler.Snapshot()) != 0 {
		t.Fatal("closed inspector retained data")
	}
}
