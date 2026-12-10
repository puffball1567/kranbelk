package kranbelk

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func hstsRequest(app *Application, method, path, remote string, secure bool, headers http.Header, local net.Addr) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, nil)
	request.RemoteAddr = remote
	request.Header = headers.Clone()
	// URL metadata alone must never establish transport security.
	request.URL.Scheme = "https"
	if secure {
		request.TLS = &tls.ConnectionState{}
	}
	if local != nil {
		request = request.WithContext(context.WithValue(request.Context(), http.LocalAddrContextKey, local))
	}
	response := httptest.NewRecorder()
	app.Native().ServeHTTP(response, request)
	return response
}

func TestHSTSConfigurationIsAtomic(t *testing.T) {
	defaults := defaultHSTSOptions()
	if defaults.MaxAgeSeconds != 300 || defaults.IncludeSubDomains || defaults.Preload || len(defaults.TrustedProxies) != 0 {
		t.Fatal("unexpected HSTS defaults", defaults)
	}
	cases := []struct {
		name string
		edit func(*HSTSOptions)
	}{
		{"negative", func(o *HSTSOptions) { o.MaxAgeSeconds = -1 }},
		{"preload-short", func(o *HSTSOptions) { o.Preload = true; o.IncludeSubDomains = true; o.MaxAgeSeconds = 31535999 }},
		{"preload-withdrawal", func(o *HSTSOptions) { o.Preload = true; o.IncludeSubDomains = true; o.MaxAgeSeconds = 0 }},
		{"preload-without-subdomains", func(o *HSTSOptions) { o.Preload = true; o.MaxAgeSeconds = 31536000 }},
	}
	for _, invalid := range []string{"", " ", "localhost", "192.0.2.10:8080", "192.0.2.10 ", "*", "192.0.2.0/99", "[2001:db8::1]", "2001:db8::/129", "192.0.2.0/24\n"} {
		cases = append(cases, struct {
			name string
			edit func(*HSTSOptions)
		}{invalid, func(o *HSTSOptions) { o.TrustedProxies = []string{"192.0.2.10", invalid} }})
	}
	for _, grouped := range []bool{false, true} {
		for _, test := range cases {
			t.Run(fmt.Sprintf("group=%v/%s", grouped, test.name), func(t *testing.T) {
				app := createApplication()
				options := defaultHSTSOptions()
				test.edit(&options)
				var err error
				if grouped {
					group := app.Group("/api")
					err = group.Hsts(options)
					group.Get("/", func(c *Context) { c.Status(204) })
				} else {
					err = app.Hsts(options)
					app.Get("/api/", func(c *Context) { c.Status(204) })
				}
				response := hstsRequest(app, "GET", "/api/", "192.0.2.10:1234", true, nil, nil)
				if err == nil || response.Code != 204 || response.Header().Get("Strict-Transport-Security") != "" {
					t.Fatal("invalid configuration changed middleware", err, response.Header())
				}
			})
		}
	}
}

func TestHSTSTransportAndScopeMatrix(t *testing.T) {
	cases := []struct {
		name, remote string
		proxies      []string
		headers      http.Header
		secure, want bool
		local        net.Addr
	}{
		{name: "direct-TLS", remote: "203.0.113.1:1234", secure: true, want: true},
		{name: "TLS-overrides-forwarded-http", remote: "203.0.113.1:1234", headers: http.Header{"X-Forwarded-Proto": {"http", "https"}}, secure: true, want: true},
		{name: "HTTP-url-scheme-ignored", remote: "203.0.113.1:1234"},
		{name: "unconfigured-forwarding", remote: "192.0.2.10:1234", headers: http.Header{"X-Forwarded-Proto": {"https"}}},
		{name: "untrusted-peer", remote: "203.0.113.1:1234", proxies: []string{"192.0.2.10"}, headers: http.Header{"X-Forwarded-Proto": {"https"}, "X-Forwarded-For": {"192.0.2.10"}}},
		{name: "trusted-v4", remote: "192.0.2.10:1234", proxies: []string{"192.0.2.10"}, headers: http.Header{"X-Forwarded-Proto": {"https"}}, want: true},
		{name: "trusted-CIDR", remote: "192.0.2.10:1234", proxies: []string{"192.0.2.99/24"}, headers: http.Header{"X-Forwarded-Proto": {"https"}}, want: true},
		{name: "trusted-v6", remote: "[2001:db8::10]:1234", proxies: []string{"2001:db8::10"}, headers: http.Header{"X-Forwarded-Proto": {"https"}}, want: true},
		{name: "trusted-v6-CIDR", remote: "[2001:db8::10]:1234", proxies: []string{"2001:db8::/32"}, headers: http.Header{"X-Forwarded-Proto": {"https"}}, want: true},
		{name: "mapped-host", remote: "192.0.2.10:1234", proxies: []string{"::ffff:192.0.2.10"}, headers: http.Header{"X-Forwarded-Proto": {"https"}}, want: true},
		{name: "mapped-peer", remote: "[::ffff:192.0.2.10]:1234", proxies: []string{"192.0.2.10"}, headers: http.Header{"X-Forwarded-Proto": {"https"}}, want: true},
		{name: "mapped-CIDR", remote: "192.0.2.10:1234", proxies: []string{"::ffff:192.0.2.0/120"}, headers: http.Header{"X-Forwarded-Proto": {"https"}}, want: true},
		{name: "mapped-host-boundary", remote: "192.0.2.11:1234", proxies: []string{"::ffff:192.0.2.10"}, headers: http.Header{"X-Forwarded-Proto": {"https"}}},
		{name: "mapped-CIDR-boundary", remote: "[::1]:1234", proxies: []string{"::ffff:192.0.2.0/120"}, headers: http.Header{"X-Forwarded-Proto": {"https"}}},
		{name: "second-range", remote: "192.0.2.10:1234", proxies: []string{"203.0.113.0/24", "192.0.2.10"}, headers: http.Header{"X-Forwarded-Proto": {"https"}}, want: true},
		{name: "explicit-all", remote: "192.0.2.10:1234", proxies: []string{"0.0.0.0/0"}, headers: http.Header{"X-Forwarded-Proto": {"https"}}, want: true},
		{name: "missing-port", remote: "192.0.2.10", proxies: []string{"192.0.2.10"}, headers: http.Header{"X-Forwarded-Proto": {"https"}}},
		{name: "non-IP-peer", remote: "proxy.example:1234", proxies: []string{"192.0.2.10"}, headers: http.Header{"X-Forwarded-Proto": {"https"}}},
		{name: "Unix", remote: "192.0.2.10:1234", proxies: []string{"192.0.2.10"}, headers: http.Header{"X-Forwarded-Proto": {"https"}}, local: &net.UnixAddr{Name: "test.sock", Net: "unix"}},
		{name: "typed-nil-local", remote: "192.0.2.10:1234", proxies: []string{"192.0.2.10"}, headers: http.Header{"X-Forwarded-Proto": {"https"}}, local: (*net.UnixAddr)(nil)},
		{name: "TCP-local", remote: "192.0.2.10:1234", proxies: []string{"192.0.2.10"}, headers: http.Header{"X-Forwarded-Proto": {"https"}}, local: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 8080}, want: true},
	}
	for _, values := range [][]string{nil, {""}, {"http"}, {"HTTPS"}, {" https"}, {"https "}, {"https, http"}, {"http, https"}, {"https", "https"}, {"https", "http"}, {"https\r\n"}} {
		cases = append(cases, struct {
			name, remote string
			proxies      []string
			headers      http.Header
			secure, want bool
			local        net.Addr
		}{name: fmt.Sprintf("invalid-proto-%q", values), remote: "192.0.2.10:1234", proxies: []string{"192.0.2.10"}, headers: http.Header{"X-Forwarded-Proto": values, "Forwarded": {"proto=https"}, "X-Forwarded-Ssl": {"on"}}})
	}
	for _, grouped := range []bool{false, true} {
		for _, test := range cases {
			t.Run(fmt.Sprintf("group=%v/%s", grouped, test.name), func(t *testing.T) {
				app := createApplication()
				options := defaultHSTSOptions()
				options.TrustedProxies = test.proxies
				// Client-IP forwarding does not establish HSTS transport trust.
				if err := app.TrustedProxies([]string{"0.0.0.0/0", "::/0"}); err != nil {
					t.Fatal(err)
				}
				if grouped {
					group := app.Group("/api")
					if err := group.Hsts(options); err != nil {
						t.Fatal(err)
					}
					group.Get("/", func(c *Context) { c.Status(204) })
				} else {
					if err := app.Hsts(options); err != nil {
						t.Fatal(err)
					}
					app.Get("/api/", func(c *Context) { c.Status(204) })
				}
				app.Get("/outside", func(c *Context) { c.Status(204) })
				response := hstsRequest(app, "GET", "/api/", test.remote, test.secure, test.headers, test.local)
				want := ""
				if test.want {
					want = "max-age=300"
				}
				if response.Code != 204 || response.Header().Get("Strict-Transport-Security") != want {
					t.Fatal(response.Code, response.Header(), "want", want)
				}
				outside := hstsRequest(app, "GET", "/outside", test.remote, test.secure, test.headers, test.local)
				if grouped && outside.Header().Get("Strict-Transport-Security") != "" {
					t.Fatal("HSTS group policy leaked")
				}
			})
		}
	}
}

func TestHSTSValuesSnapshotsAndOverrides(t *testing.T) {
	for _, test := range []struct {
		age                 int
		subdomains, preload bool
		want                string
	}{
		{0, false, false, "max-age=0"}, {0, true, false, "max-age=0; includeSubDomains"},
		{300, true, false, "max-age=300; includeSubDomains"},
		{31536000, true, true, "max-age=31536000; includeSubDomains; preload"},
	} {
		app := createApplication()
		options := HSTSOptions{MaxAgeSeconds: test.age, IncludeSubDomains: test.subdomains, Preload: test.preload, TrustedProxies: []string{"192.0.2.10"}}
		if err := app.Hsts(options); err != nil {
			t.Fatal(err)
		}
		options.TrustedProxies[0] = "203.0.113.1"
		options.MaxAgeSeconds = 123
		options.IncludeSubDomains = !test.subdomains
		options.Preload = !test.preload
		app.Get("/", func(c *Context) { c.Status(204) })
		response := hstsRequest(app, "GET", "/", "192.0.2.10:1234", false, http.Header{"X-Forwarded-Proto": {"https"}}, nil)
		if response.Header().Get("Strict-Transport-Security") != test.want {
			t.Fatal("policy snapshot changed", response.Header())
		}
		if got := proxyIP(ipApplicationWithHSTS(t), "192.0.2.10:1234", http.Header{"X-Forwarded-For": {"203.0.113.1"}}, nil); got != "192.0.2.10" {
			t.Fatal("HSTS changed client-IP forwarding trust", got)
		}
	}
	app := createApplication()
	if err := app.Hsts(defaultHSTSOptions()); err != nil {
		t.Fatal(err)
	}
	group := app.Group("/short")
	options := defaultHSTSOptions()
	options.MaxAgeSeconds = 0
	if err := group.Hsts(options); err != nil {
		t.Fatal(err)
	}
	group.Get("/", func(c *Context) { c.Status(204) })
	app.Get("/override", func(c *Context) { c.SetHeader("Strict-Transport-Security", "max-age=600"); c.Status(204) })
	for _, test := range []struct{ path, want string }{{"/short/", "max-age=0"}, {"/override", "max-age=600"}} {
		response := hstsRequest(app, "GET", test.path, "203.0.113.1:1234", true, nil, nil)
		if response.Header().Get("Strict-Transport-Security") != test.want || len(response.Header().Values("Strict-Transport-Security")) != 1 {
			t.Fatal("override did not replace previous policy", response.Header())
		}
	}
}

func ipApplicationWithHSTS(t *testing.T) *Application {
	t.Helper()
	app := createApplication()
	options := defaultHSTSOptions()
	options.TrustedProxies = []string{"192.0.2.10"}
	if err := app.Hsts(options); err != nil {
		t.Fatal(err)
	}
	app.Get("/ip", func(c *Context) { c.Text(200, c.ClientIP()) })
	return app
}

func TestHSTSErrorsPreflightConcurrencyAndRealTLS(t *testing.T) {
	app := createApplication()
	if err := app.Hsts(defaultHSTSOptions()); err != nil {
		t.Fatal(err)
	}
	if err := app.Cors(defaultCORSOptions([]string{"https://web.example"})); err != nil {
		t.Fatal(err)
	}
	app.GetResult("/error", func(*Context) error { return errors.New("private") })
	app.Get("/panic", func(*Context) { panic("private") })
	app.Get("/ok", func(c *Context) { c.Status(204) })
	for _, test := range []struct {
		method, path, origin string
		preflight            bool
		status               int
	}{
		{"GET", "/ok", "", false, 204}, {"GET", "/error", "", false, 500}, {"GET", "/panic", "", false, 500},
		{"GET", "/missing", "", false, 404}, {"POST", "/ok", "", false, 405},
		{"GET", "/ok", "https://denied.example", false, 403}, {"OPTIONS", "/ok", "https://web.example", true, 204},
	} {
		for _, secure := range []bool{false, true} {
			headers := http.Header{}
			if test.origin != "" {
				headers.Set("Origin", test.origin)
			}
			if test.preflight {
				headers.Set("Access-Control-Request-Method", "GET")
			}
			response := hstsRequest(app, test.method, test.path, "203.0.113.1:1234", secure, headers, nil)
			if response.Code != test.status || (response.Header().Get("Strict-Transport-Security") == "max-age=300") != secure {
				t.Fatal(test, response.Code, response.Header())
			}
		}
	}
	var workers sync.WaitGroup
	for i := 0; i < 32; i++ {
		workers.Add(1)
		go func(secure bool) {
			defer workers.Done()
			response := hstsRequest(app, "GET", "/ok", "203.0.113.1:1234", secure, nil, nil)
			if response.Code != 204 || (response.Header().Get("Strict-Transport-Security") == "max-age=300") != secure {
				t.Error("concurrent request inherited transport state")
			}
		}(i%2 == 0)
	}
	workers.Wait()
	for _, secure := range []bool{false, true} {
		server := httptest.NewUnstartedServer(app.Native())
		if secure {
			server.StartTLS()
		} else {
			server.Start()
		}
		response, err := server.Client().Get(server.URL + "/ok")
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
		server.Close()
		if response.StatusCode != 204 || (response.Header.Get("Strict-Transport-Security") == "max-age=300") != secure {
			t.Fatal("real transport classification", response.StatusCode, response.Header)
		}
	}
}
