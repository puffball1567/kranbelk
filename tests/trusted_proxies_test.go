package kranbelk

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func proxyIP(app *Application, remote string, headers http.Header, local net.Addr) string {
	request := httptest.NewRequest("GET", "/ip", nil)
	request.RemoteAddr = remote
	request.Header = headers.Clone()
	if local != nil {
		request = request.WithContext(context.WithValue(request.Context(), http.LocalAddrContextKey, local))
	}
	response := httptest.NewRecorder()
	app.Native().ServeHTTP(response, request)
	return response.Body.String()
}
func ipApplication() *Application {
	app := createApplication()
	app.Get("/ip", func(c *Context) { c.Text(200, c.ClientIP()) })
	return app
}

func TestTrustedProxyAddressAndForwardingMatrix(t *testing.T) {
	for _, test := range []struct {
		name    string
		proxies []string
		remote  string
		headers http.Header
		want    string
	}{
		{"default", nil, "192.0.2.10:1234", http.Header{"X-Forwarded-For": {"198.51.100.4"}}, "192.0.2.10"},
		{"single", []string{"192.0.2.10"}, "192.0.2.10:1234", http.Header{"X-Forwarded-For": {"198.51.100.4"}}, "198.51.100.4"},
		{"CIDR", []string{"192.0.2.0/24"}, "192.0.2.10:1234", http.Header{"X-Forwarded-For": {"198.51.100.4"}}, "198.51.100.4"},
		{"untrusted-peer", []string{"192.0.2.0/24"}, "203.0.113.10:1234", http.Header{"X-Forwarded-For": {"198.51.100.4"}, "X-Real-Ip": {"198.51.100.5"}}, "203.0.113.10"},
		{"chain-boundary", []string{"192.0.2.0/24"}, "192.0.2.10:1234", http.Header{"X-Forwarded-For": {"198.51.100.4, 203.0.113.9, 192.0.2.20"}}, "203.0.113.9"},
		{"multiple-lines", []string{"192.0.2.0/24"}, "192.0.2.10:1234", http.Header{"X-Forwarded-For": {"198.51.100.4", "192.0.2.20"}}, "198.51.100.4"},
		{"real-ip", []string{"192.0.2.10"}, "192.0.2.10:1234", http.Header{"X-Real-Ip": {"198.51.100.5"}}, "198.51.100.5"},
		{"precedence", []string{"192.0.2.10"}, "192.0.2.10:1234", http.Header{"X-Forwarded-For": {"198.51.100.4"}, "X-Real-Ip": {"198.51.100.5"}}, "198.51.100.4"},
		{"bad-forward-fallback", []string{"192.0.2.10"}, "192.0.2.10:1234", http.Header{"X-Forwarded-For": {"invalid"}, "X-Real-Ip": {"198.51.100.5"}}, "198.51.100.5"},
		{"invalid-headers", []string{"192.0.2.10"}, "192.0.2.10:1234", http.Header{"X-Forwarded-For": {"invalid"}, "X-Real-Ip": {"invalid"}}, "192.0.2.10"},
		{"no-forwarding", []string{"192.0.2.10"}, "192.0.2.10:1234", nil, "192.0.2.10"},
		{"ipv6", []string{"2001:db8::/32"}, "[2001:db8::10]:1234", http.Header{"X-Forwarded-For": {"2001:db8:abcd::1"}}, "2001:db8:abcd::1"},
		{"single-ipv6", []string{"2001:db8::10"}, "[2001:db8::10]:1234", http.Header{"X-Forwarded-For": {"198.51.100.4"}}, "198.51.100.4"},
		{"mapped-single", []string{"::ffff:192.0.2.10"}, "[::ffff:192.0.2.10]:1234", http.Header{"X-Forwarded-For": {"198.51.100.4"}}, "198.51.100.4"},
		{"mapped-single-rejects-unrelated", []string{"::ffff:192.0.2.10"}, "[::1]:1234", http.Header{"X-Forwarded-For": {"198.51.100.4"}}, "::1"},
		{"mapped-CIDR", []string{"::ffff:192.0.2.0/120"}, "192.0.2.10:1234", http.Header{"X-Forwarded-For": {"198.51.100.4"}}, "198.51.100.4"},
		{"mapped-CIDR-rejects-unrelated", []string{"::ffff:192.0.2.0/120"}, "[::1]:1234", http.Header{"X-Forwarded-For": {"198.51.100.4"}}, "::1"},
		{"all-proxies-explicit", []string{"0.0.0.0/0"}, "192.0.2.10:1234", http.Header{"X-Forwarded-For": {"198.51.100.4"}}, "198.51.100.4"},
		{"bad-address", nil, "not-an-address", nil, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			app := ipApplication()
			if test.proxies != nil {
				if err := app.TrustedProxies(test.proxies); err != nil {
					t.Fatal(err)
				}
			}
			got := proxyIP(app, test.remote, test.headers, nil)
			if got != test.want {
				t.Fatalf("IP = %q, want %q", got, test.want)
			}
		})
	}
}

func TestTrustedProxyValidationIsAtomicAndCopiesInput(t *testing.T) {
	app := ipApplication()
	proxies := []string{"192.0.2.10"}
	if err := app.TrustedProxies(proxies); err != nil {
		t.Fatal(err)
	}
	proxies[0] = "203.0.113.1"
	headers := http.Header{"X-Forwarded-For": {"198.51.100.4"}}
	for _, invalid := range []string{"", " ", "localhost", "192.0.2.10:8080", "*", "192.0.2.0/99", "[2001:db8::1]", "2001:db8::/129", "192.0.2.10 "} {
		if err := app.TrustedProxies([]string{"203.0.113.1", invalid}); err == nil {
			t.Fatalf("accepted invalid proxy %q", invalid)
		}
		if got := proxyIP(app, "192.0.2.10:1234", headers, nil); got != "198.51.100.4" {
			t.Fatal("invalid update mutated previous trust policy")
		}
	}
	for _, empty := range [][]string{nil, {}} {
		if err := app.TrustedProxies(empty); err != nil {
			t.Fatal(err)
		}
		if got := proxyIP(app, "192.0.2.10:1234", headers, nil); got != "192.0.2.10" {
			t.Fatal("empty list did not disable forwarding")
		}
	}
}

func TestTrustedProxyPlatformAndUnixBypassesAreDisabled(t *testing.T) {
	app := ipApplication()
	headers := http.Header{"X-Platform-IP": {"198.51.100.9"}, "X-Appengine-Remote-Addr": {"198.51.100.8"}, "X-Forwarded-For": {"198.51.100.4"}}
	if app.Native().ForwardedByClientIP || app.Native().TrustedPlatform != "" || app.Native().AppEngine {
		t.Fatal("unsafe default trust")
	}
	app.Native().TrustedPlatform = "X-Platform-IP"
	app.Native().AppEngine = true
	app.Native().RemoteIPHeaders = []string{"X-Platform-IP"}
	if err := app.TrustedProxies([]string{"192.0.2.10"}); err != nil {
		t.Fatal(err)
	}
	if got := proxyIP(app, "192.0.2.10:1234", headers, nil); got != "198.51.100.4" {
		t.Fatal("platform header bypass survived configuration")
	}
	for _, network := range []string{"unix", "unixpacket"} {
		if got := proxyIP(app, "192.0.2.10:1234", headers, &net.UnixAddr{Name: "test.sock", Net: network}); got != "192.0.2.10" {
			t.Fatal("Unix socket trusted spoofed headers")
		}
		if got := proxyIP(app, "test.sock", headers, &net.UnixAddr{Name: "test.sock", Net: network}); got != "" {
			t.Fatal("Unix socket produced an invented client IP")
		}
	}
	if got := proxyIP(app, "192.0.2.10:1234", headers, &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 8080}); got != "198.51.100.4" {
		t.Fatal("TCP proxy trust changed")
	}
	request := httptest.NewRequest("GET", "/ip", nil)
	request.RemoteAddr = "192.0.2.10:1234"
	request.Header = headers
	request = request.WithContext(context.WithValue(request.Context(), http.LocalAddrContextKey, (*net.UnixAddr)(nil)))
	response := httptest.NewRecorder()
	app.Native().ServeHTTP(response, request)
	if response.Body.String() != "192.0.2.10" {
		t.Fatal("typed nil local address was not handled conservatively")
	}
}
