package kranbelk

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func hostRequest(app *Application, method, path, authority string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, nil)
	request.Host = authority
	response := httptest.NewRecorder()
	app.Handler().ServeHTTP(response, request)
	return response
}

func TestAllowedHostAuthorityNormalizationAndBounds(t *testing.T) {
	for _, test := range []struct{ value, want string }{
		{"api.example", "api.example"}, {"API.Example.", "api.example"}, {"localhost:8080", "localhost:8080"},
		{"127.0.0.1", "127.0.0.1"}, {"127.0.0.1:8443", "127.0.0.1:8443"}, {"[2001:DB8:0:0::1]", "[2001:db8::1]"},
		{"[::1]:8080", "[::1]:8080"}, {"[::ffff:127.0.0.1]", "[::ffff:127.0.0.1]"}, {"xn--bcher-kva.example", "xn--bcher-kva.example"},
	} {
		if got := canonicalHostAuthority(test.value); got != test.want {
			t.Errorf("authority %q = %q, want %q", test.value, got, test.want)
		}
	}
	invalid := []string{"", "*", "*.example", "https://api.example", "api.example/path", "user@api.example", "api.example?query", "api.example#fragment", "api.example%00", "api.example\\evil", " api.example", "api.example ", "api.example\r\nInjected:true", "K.example", "例.example", "[::1", "[::1]tail", "[::1]:", "[127.0.0.1]", "[fe80::1%eth0]", "::1", "api.example:", "api.example:0", "api.example:+443", "api.example:0443", "api.example:65536", "api.example:abc", "127.1", "127.00.0.1", ".", "api..example", "-api.example", "api-.example", "api_example", strings.Repeat("a", 64) + ".example", strings.Repeat("a.", 128), strings.Repeat("a", 1025)}
	for _, value := range invalid {
		if got := canonicalHostAuthority(value); got != "" {
			t.Errorf("invalid authority %q accepted as %q", value, got)
		}
	}
}

func TestAllowedHostsConfigurationSnapshotAndLiveHandler(t *testing.T) {
	app := createApplication()
	handler := app.Handler()
	server, err := app.Server(defaultServerOptions("127.0.0.1:0"))
	if err != nil {
		t.Fatal(err)
	}
	options := []string{"api.example", "API.EXAMPLE.", "[::1]:8080"}
	if err := app.AllowedHosts(options); err != nil {
		t.Fatal(err)
	}
	options[0] = "evil.example"
	app.Get("/", func(c *Context) { c.Status(204) })
	for _, authority := range []string{"api.example", "API.EXAMPLE.", "[::1]:8080"} {
		if r := hostRequest(app, "GET", "/", authority); r.Code != 204 {
			t.Fatal("allowed authority refused", authority, r.Code)
		}
	}
	for _, hosts := range [][]string{nil, {}, {"evil.example", "*"}, make([]string, 129)} {
		if app.AllowedHosts(hosts) == nil {
			t.Fatal("invalid host configuration accepted")
		}
		if hostRequest(app, "GET", "/", "api.example").Code != 204 || hostRequest(app, "GET", "/", "evil.example").Code != 400 {
			t.Fatal("invalid update or caller mutation changed policy")
		}
	}
	for _, boundary := range []http.Handler{handler, server.Native().Handler} {
		q := httptest.NewRequest("GET", "/", nil)
		q.Host = "evil.example"
		r := httptest.NewRecorder()
		boundary.ServeHTTP(r, q)
		if r.Code != 400 {
			t.Fatal("handler created before configuration bypassed policy", r.Code)
		}
	}
	if err := app.AllowedHosts([]string{"other.example"}); err != nil {
		t.Fatal(err)
	}
	if hostRequest(app, "GET", "/", "api.example").Code != 400 || hostRequest(app, "GET", "/", "other.example").Code != 204 {
		t.Fatal("valid pre-serve reconfiguration failed")
	}
}

func TestAllowedHostsBeforeRoutingRedirectsAndCallbacks(t *testing.T) {
	app := createApplication()
	if err := app.AllowedHosts([]string{"api.example"}); err != nil {
		t.Fatal(err)
	}
	calls, logs := 0, 0
	app.Use(func(c *Context) { calls++; c.Next() })
	app.OnRequestLog(func(RequestLog) { logs++ })
	app.Native().RedirectFixedPath = true
	app.Get("/canonical/", func(c *Context) { c.Status(204) })
	app.Get("/mixed/Case", func(c *Context) { c.Status(204) })
	app.Post("/write", func(c *Context) { c.Status(204) })
	for _, test := range []struct {
		method, path string
		allowed      int
	}{
		{"GET", "/canonical/", 204}, {"GET", "/canonical", 301}, {"HEAD", "/canonical", 404}, {"GET", "/mixed/case", 301},
		{"GET", "/missing", 404}, {"PUT", "/write", 405}, {"POST", "/write", 204}, {"OPTIONS", "/write", 405},
	} {
		beforeCalls, beforeLogs := calls, logs
		r := hostRequest(app, test.method, test.path, "evil.example")
		wantBody := `{"error":"host_forbidden"}`
		if test.method == "HEAD" {
			wantBody = ""
		}
		if r.Code != 400 || r.Body.String() != wantBody || r.Header().Get("Location") != "" || r.Header().Get("Cache-Control") != "no-store" || calls != beforeCalls || logs != beforeLogs {
			t.Fatal("bad Host entered router", test, r.Code, r.Header(), calls, logs)
		}
		r = hostRequest(app, test.method, test.path, "API.EXAMPLE.")
		if r.Code != test.allowed {
			t.Fatal("valid Host changed routing", test, r.Code, r.Header())
		}
	}
}

func TestAllowedHostRequestAuthorityAndForwardingBoundaries(t *testing.T) {
	app := createApplication()
	app.AllowedHosts([]string{"api.example", "api.example:443", "[::1]"})
	app.Post("/", func(c *Context) { c.Status(204) })
	for _, authority := range []string{"evil.example", "api.example.evil.example", "api.example:8443", "api.example@evil.example", "", "[::1]:8080"} {
		body := &observedBody{reader: strings.NewReader("unread")}
		q := httptest.NewRequest("POST", "/", nil)
		q.Host = authority
		q.Body = body
		q.Header.Set("Host", "api.example")
		q.Header.Set("Forwarded", "host=api.example;proto=https")
		q.Header.Set("X-Forwarded-Host", "api.example")
		q.Header.Set("Origin", "https://api.example")
		r := httptest.NewRecorder()
		app.Handler().ServeHTTP(r, q)
		if r.Code != 400 || body.reads != 0 || body.closes != 0 {
			t.Fatal("spoofing/body boundary", authority, r.Code, body)
		}
	}
	for _, target := range []string{"http://evil.example/", "http://user@api.example/"} {
		q := httptest.NewRequest("POST", target, nil)
		q.Host = "api.example"
		r := httptest.NewRecorder()
		app.Handler().ServeHTTP(r, q)
		if r.Code != 400 {
			t.Fatal("conflicting absolute authority accepted", target, r.Code)
		}
	}
	for _, target := range []string{"http://api.example/", "http://API.EXAMPLE./"} {
		q := httptest.NewRequest("POST", target, nil)
		q.Host = "api.example"
		r := httptest.NewRecorder()
		app.Handler().ServeHTTP(r, q)
		if r.Code != 204 {
			t.Fatal("equivalent absolute authority refused", r.Code)
		}
	}
	for _, q := range []*http.Request{nil, {Host: "api.example"}} {
		r := httptest.NewRecorder()
		app.Handler().ServeHTTP(r, q)
		if r.Code != 400 {
			t.Fatal("missing request metadata accepted")
		}
	}
	q := httptest.NewRequest("POST", "/", nil)
	q.Host = "api.example"
	q.Header.Set("X-Forwarded-Host", "evil.example")
	r := httptest.NewRecorder()
	app.Handler().ServeHTTP(r, q)
	if r.Code != 204 {
		t.Fatal("forwarded authority replaced direct Host", r.Code)
	}
}

func TestHostAwareTestClientCookiesAndDisabledDefault(t *testing.T) {
	app := createApplication()
	app.Get("/set", func(c *Context) { c.Native().SetCookie("host-proof", "value", 60, "/", "", false, true); c.Status(204) })
	app.Get("/cookie", func(c *Context) { value, _ := c.Cookie("host-proof"); c.Text(200, value) })
	client := app.TestClient()
	if _, err := client.ForHost("API.EXAMPLE."); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Get("/set"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.ForHost("other.example"); err != nil {
		t.Fatal(err)
	}
	r, err := client.Get("/cookie")
	if err != nil || r.Body() != "" {
		t.Fatal("cookie crossed authorities", err)
	}
	client.ForHost("api.example")
	r, err = client.Get("/cookie")
	if err != nil || r.Body() != "value" {
		t.Fatal("cookie did not return to original authority", err)
	}
	if _, err := client.ForHost("*.example"); err == nil {
		t.Fatal("invalid test host accepted")
	}
	r, err = client.Get("/cookie")
	if err != nil || r.Body() != "value" {
		t.Fatal("invalid test host changed client", err)
	}
	app.AllowedHosts([]string{"api.example"})
	client.ForHost("other.example")
	r, err = client.Get("/cookie")
	if err != nil || r.Status() != 400 {
		t.Fatal("built-in test client bypassed Host policy", err)
	}
	for _, authority := range []string{"[::1]:8080", "127.0.0.1:8080"} {
		if _, err := createApplication().TestClient().ForHost(authority); err != nil {
			t.Fatal(err)
		}
	}
	// The policy is opt-in; the unmanaged engine is an explicit escape hatch.
	app = createApplication()
	app.Get("/", func(c *Context) { c.Status(204) })
	if hostRequest(app, "GET", "/", "unconfigured.example").Code != 204 {
		t.Fatal("Host restriction enabled implicitly")
	}
}

func TestAllowedHostsRealHTTPAndConcurrentRequests(t *testing.T) {
	app := createApplication()
	app.AllowedHosts([]string{"api.example"})
	app.Get("/", func(c *Context) { c.Status(204) })
	server := httptest.NewServer(app.Handler())
	defer server.Close()
	for _, authority := range []string{"api.example", "evil.example"} {
		q, err := http.NewRequest("GET", server.URL+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		q.Host = authority
		r, err := server.Client().Do(q)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, r.Body)
		r.Body.Close()
		want := 400
		if authority == "api.example" {
			want = 204
		}
		if r.StatusCode != want {
			t.Fatal("wire Host was not checked", r.StatusCode)
		}
	}
	var workers sync.WaitGroup
	for i := 0; i < 64; i++ {
		workers.Add(1)
		go func(allowed bool) {
			defer workers.Done()
			host := "evil.example"
			want := 400
			if allowed {
				host = "api.example"
				want = 204
			}
			if r := hostRequest(app, "GET", "/", host); r.Code != want {
				t.Error("concurrent Host state mixed", r.Code)
			}
		}(i%2 == 0)
	}
	workers.Wait()
	// Standard server and Kernel server paths use the same pre-router boundary.
	managed, err := app.Server(defaultServerOptions("127.0.0.1:0"))
	if err != nil {
		t.Fatal(err)
	}
	q := httptest.NewRequest("GET", "/", nil)
	q.Host = "evil.example"
	r := httptest.NewRecorder()
	managed.Native().Handler.ServeHTTP(r, q)
	if r.Code != 400 {
		t.Fatal("server Host boundary bypassed")
	}
	kernel := createKernel(app)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	options := defaultRuntimeOptions()
	options.Server.Address = "127.0.0.1:0"
	options.ShutdownGrace = time.Second
	finished := make(chan error, 1)
	go func() { finished <- kernel.ServeUntil(listener, ctx, options) }()
	client := &http.Client{Timeout: 3 * time.Second}
	for _, authority := range []string{"api.example", "evil.example"} {
		request, err := http.NewRequest("GET", "http://"+listener.Addr().String()+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Host = authority
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
		want := 400
		if authority == "api.example" {
			want = 204
		}
		if response.StatusCode != want {
			t.Fatal("Kernel Host boundary bypassed", response.StatusCode)
		}
	}
	cancel()
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	// Even a URL host supplied by an embedding caller must agree with Request.Host.
	q = &http.Request{Method: "GET", Host: "api.example", URL: &url.URL{Path: "/", Host: "evil.example"}, Header: http.Header{}}
	r = httptest.NewRecorder()
	app.Handler().ServeHTTP(r, q)
	if r.Code != 400 {
		t.Fatal("embedded authority conflict ignored")
	}
}
