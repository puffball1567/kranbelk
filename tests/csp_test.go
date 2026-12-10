package kranbelk

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

func TestCSPDefaultsScopeAndSnapshots(t *testing.T) {
	want := "base-uri 'self'; default-src 'self'; frame-ancestors 'none'; object-src 'none'; script-src 'self'; style-src 'self'"
	for _, grouped := range []bool{false, true} {
		app := createApplication()
		options := defaultCSPOptions()
		if options.ReportOnly || len(options.NonceDirectives) != 0 {
			t.Fatal("CSP defaults opt in to dynamic behavior")
		}
		var group *RouteGroup
		if grouped {
			group = app.Group("/pages")
			if err := group.Csp(options); err != nil {
				t.Fatal(err)
			}
		} else if err := app.Csp(options); err != nil {
			t.Fatal(err)
		}
		options.Directives["script-src"][0] = "*"
		options.Directives["default-src"] = []string{"https:"}
		options.ReportOnly = true
		options.NonceDirectives = []string{"script-src"}
		handler := func(c *Context) {
			if _, err := c.CspNonce(); err == nil {
				t.Error("static policy issued a nonce")
			}
			c.Status(204)
		}
		if grouped {
			group.Get("/", handler)
		} else {
			app.Get("/pages/", handler)
		}
		app.Get("/outside", func(c *Context) { c.Status(204) })
		r := corsRequest(app, "GET", "/pages/", nil)
		if r.Code != 204 || r.Header().Get("Content-Security-Policy") != want || r.Header().Get("Content-Security-Policy-Report-Only") != "" || r.Header().Get("Cache-Control") != "" {
			t.Fatal(r.Code, r.Header())
		}
		r = corsRequest(app, "GET", "/outside", nil)
		if (r.Header().Get("Content-Security-Policy") == "") != grouped {
			t.Fatal("CSP scope mismatch", r.Header())
		}
	}
	if _, err := NewContext(nil).CspNonce(); err == nil {
		t.Fatal("nil nonce context accepted")
	}
}

func TestCSPConfigurationIsAtomicAndBounded(t *testing.T) {
	cases := []struct {
		name string
		edit func(*CSPOptions)
	}{
		{"empty", func(o *CSPOptions) { o.Directives = nil }},
		{"count", func(o *CSPOptions) {
			o.Directives = map[string][]string{}
			for i := 0; i < 65; i++ {
				o.Directives[fmt.Sprintf("x-%d", i)] = nil
			}
		}},
		{"uppercase", func(o *CSPOptions) { o.Directives["Script-Src"] = nil }},
		{"name-injection", func(o *CSPOptions) { o.Directives["x; script-src"] = nil }},
		{"long-name", func(o *CSPOptions) { o.Directives[strings.Repeat("x", 65)] = nil }},
		{"values-count", func(o *CSPOptions) { o.Directives["script-src"] = make([]string, 129) }},
		{"static-nonce", func(o *CSPOptions) { o.Directives["script-src"] = []string{"'nonce-reused-value'"} }},
		{"static-nonce-case", func(o *CSPOptions) { o.Directives["script-src"] = []string{"'NONCE-reused-value'"} }},
		{"missing-nonce-directive", func(o *CSPOptions) { o.NonceDirectives = []string{"script-src-elem"} }},
		{"attribute-nonce", func(o *CSPOptions) { o.NonceDirectives = []string{"script-src-attr"} }},
		{"other-nonce", func(o *CSPOptions) { o.NonceDirectives = []string{"img-src"} }},
		{"duplicate-nonce", func(o *CSPOptions) { o.NonceDirectives = []string{"script-src", "script-src"} }},
		{"none-nonce", func(o *CSPOptions) {
			o.NonceDirectives = []string{"script-src"}
			o.Directives["script-src"] = []string{"'none'"}
		}},
		{"none-nonce-case", func(o *CSPOptions) {
			o.NonceDirectives = []string{"script-src"}
			o.Directives["script-src"] = []string{"'NONE'"}
		}},
		{"long-value", func(o *CSPOptions) { o.Directives["script-src"] = []string{strings.Repeat("x", 16385)} }},
		{"total-limit", func(o *CSPOptions) {
			o.Directives = map[string][]string{"script-src": {strings.Repeat("x", 16330)}}
			o.NonceDirectives = []string{"script-src"}
		}},
	}
	for _, value := range []string{"", "two sources", "'self'; report-uri https://evil.example", "'self',script-src *", "x\r\nInjected:true", "x\t", "例.example"} {
		cases = append(cases, struct {
			name string
			edit func(*CSPOptions)
		}{value, func(o *CSPOptions) { o.Directives["script-src"] = []string{value} }})
	}
	for _, grouped := range []bool{false, true} {
		for _, test := range cases {
			t.Run(fmt.Sprintf("group=%v/%s", grouped, test.name), func(t *testing.T) {
				app := createApplication()
				options := defaultCSPOptions()
				test.edit(&options)
				var err error
				if grouped {
					g := app.Group("/")
					err = g.Csp(options)
					g.Get("/", func(c *Context) { c.Status(204) })
				} else {
					err = app.Csp(options)
					app.Get("/", func(c *Context) { c.Status(204) })
				}
				r := corsRequest(app, "GET", "/", nil)
				if err == nil || r.Code != 204 || r.Header().Get("Content-Security-Policy") != "" || r.Header().Get("Content-Security-Policy-Report-Only") != "" {
					t.Fatal("invalid policy changed middleware", err, r.Code, r.Header())
				}
			})
		}
	}
	for _, nonced := range []bool{false, true} {
		options := defaultCSPOptions()
		options.Directives = map[string][]string{"script-src": nil, "upgrade-insecure-requests": nil}
		if nonced {
			options.NonceDirectives = []string{"script-src"}
		}
		app := createApplication()
		if err := app.Csp(options); err != nil {
			t.Fatal(err)
		}
		app.Get("/", func(c *Context) { c.Status(204) })
		r := corsRequest(app, "GET", "/", nil)
		if !strings.HasSuffix(r.Header().Get("Content-Security-Policy"), "; upgrade-insecure-requests") {
			t.Fatal("boolean directive lost", r.Header())
		}
	}
	// The cap includes generated nonce bytes and separators, not just source values.
	for _, nonced := range []bool{false, true} {
		options := defaultCSPOptions()
		options.Directives = map[string][]string{"script-src": nil}
		size := 16384 - len("script-src ")
		if nonced {
			size -= 52
			options.NonceDirectives = []string{"script-src"}
		}
		options.Directives["script-src"] = []string{strings.Repeat("x", size)}
		app := createApplication()
		if err := app.Csp(options); err != nil {
			t.Fatal("exact CSP bound refused", err)
		}
		app.Get("/", func(c *Context) { c.Status(204) })
		r := corsRequest(app, "GET", "/", nil)
		if len(r.Header().Get("Content-Security-Policy")) != 16384 {
			t.Fatal("wrong exact CSP bound", len(r.Header().Get("Content-Security-Policy")))
		}
		options.Directives["script-src"][0] += "x"
		if createApplication().Csp(options) == nil {
			t.Fatal("oversized CSP accepted")
		}
	}
}

func TestCSPNoncesSharedAcrossModesAndIsolatedAcrossRequests(t *testing.T) {
	app := createApplication()
	enforce := defaultCSPOptions()
	enforce.NonceDirectives = []string{"script-src"}
	if err := app.Csp(enforce); err != nil {
		t.Fatal(err)
	}
	report := defaultCSPOptions()
	report.ReportOnly = true
	report.NonceDirectives = []string{"style-src", "script-src-elem", "style-src-elem"}
	report.Directives["script-src-elem"] = nil
	report.Directives["style-src-elem"] = nil
	group := app.Group("/pages")
	if err := group.Csp(report); err != nil {
		t.Fatal(err)
	}
	enforce.NonceDirectives[0] = "style-src"
	enforce.Directives["script-src"][0] = "*"
	report.Directives["style-src"][0] = "*"
	report.ReportOnly = false
	group.GetResult("/", func(c *Context) error {
		first, err := c.CspNonce()
		if err != nil {
			return err
		}
		second, err := c.CspNonce()
		if err != nil {
			return err
		}
		if first != second {
			t.Error("nonce changed within request")
		}
		c.Text(200, first)
		return nil
	})
	seen := map[string]bool{}
	var lock sync.Mutex
	var workers sync.WaitGroup
	for i := 0; i < 64; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			r := corsRequest(app, "GET", "/pages/", http.Header{"X-Csp-Nonce": {"attacker-supplied"}})
			nonce := r.Body.String()
			decoded, err := base64.RawURLEncoding.DecodeString(nonce)
			if r.Code != 200 || err != nil || len(decoded) != 32 || r.Header().Get("Cache-Control") != "no-store" {
				t.Error("invalid generated nonce", r.Code, err, len(decoded))
				return
			}
			if !strings.Contains(r.Header().Get("Content-Security-Policy"), "script-src 'self' 'nonce-"+nonce+"'") || strings.Count(r.Header().Get("Content-Security-Policy-Report-Only"), "'nonce-"+nonce+"'") != 3 {
				t.Error("headers did not share captured nonce policy", r.Header())
			}
			lock.Lock()
			defer lock.Unlock()
			if seen[nonce] {
				t.Error("nonce reused across requests")
			}
			seen[nonce] = true
		}()
	}
	workers.Wait()
}

func TestCSPFailureAndResponseState(t *testing.T) {
	for _, mode := range []string{"raw", "nil", "invalid", "canceled", "committed", "aborted"} {
		t.Run(mode, func(t *testing.T) {
			app := createApplication()
			app.Use(func(c *Context) {
				switch mode {
				case "raw":
					c.Native().Set(cspNonceContextKey, 123)
				case "nil":
					var nonce *string
					c.Native().Set(cspNonceContextKey, nonce)
				case "invalid":
					c.Native().Set(cspNonceContextKey, "bad\r\nnonce")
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
			options := defaultCSPOptions()
			options.NonceDirectives = []string{"script-src"}
			app.Csp(options)
			app.Get("/", func(c *Context) { t.Error("invalid CSP state reached handler"); c.Status(204) })
			r := corsRequest(app, "GET", "/", nil)
			want := 500
			if mode == "committed" {
				want = 202
			}
			if mode == "aborted" {
				want = 200
			}
			if r.Code != want || r.Header().Get("Content-Security-Policy") != "" {
				t.Fatal(r.Code, r.Header())
			}
		})
	}
	app := createApplication()
	app.GetResult("/", func(c *Context) error { _, err := c.CspNonce(); return err })
	if r := corsRequest(app, "GET", "/", nil); r.Code != 500 {
		t.Fatal("missing nonce was not operational", r.Code)
	}
	options := defaultCSPOptions()
	options.ReportOnly = true
	options.NonceDirectives = []string{"script-src"}
	app = createApplication()
	app.Csp(options)
	app.Cors(defaultCORSOptions([]string{"https://web.example"}))
	app.GetResult("/error", func(*Context) error { return errors.New("private") })
	app.Get("/panic", func(*Context) { panic("private") })
	for _, test := range []struct {
		method, path string
		status       int
	}{{"GET", "/error", 500}, {"GET", "/panic", 500}, {"GET", "/missing", 404}, {"POST", "/error", 405}, {"OPTIONS", "/error", 204}} {
		headers := http.Header{}
		if test.method == "OPTIONS" {
			headers.Set("Origin", "https://web.example")
			headers.Set("Access-Control-Request-Method", "GET")
		}
		r := corsRequest(app, test.method, test.path, headers)
		if r.Code != test.status || r.Header().Get("Content-Security-Policy-Report-Only") == "" || r.Header().Get("Content-Security-Policy") != "" || r.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(test, r.Code, r.Header())
		}
	}
}

func TestCSPViewNonceBindingEscapingAndCachePolicy(t *testing.T) {
	views := NewViewSet()
	files := fstest.MapFS{"page.html": {Data: []byte(`{{define "page"}}<p>{{.Name}}</p><script nonce="{{.Nonce}}">document.body.dataset.ready = "yes";</script>{{end}}`)}}
	if err := views.AddPage("page", files, "", "page.html", "page"); err != nil {
		t.Fatal(err)
	}
	app := createApplication()
	o := defaultCSPOptions()
	o.NonceDirectives = []string{"script-src"}
	app.Csp(o)
	app.GetResult("/", func(c *Context) error {
		value, err := c.CspNonce()
		if err != nil {
			return err
		}
		c.SetHeader("Cache-Control", "public, max-age=3600")
		return ViewSetRender(views, c, 200, "page", struct{ Name, Nonce string }{Name: `<script nonce="stolen">`, Nonce: value})
	})
	r := corsRequest(app, "GET", "/", nil)
	nonce := regexp.MustCompile(`nonce="([A-Za-z0-9_-]+)"`).FindStringSubmatch(r.Body.String())
	if r.Code != 200 || len(nonce) != 2 || !strings.Contains(r.Header().Get("Content-Security-Policy"), "'nonce-"+nonce[1]+"'") || !strings.Contains(r.Body.String(), "&lt;script") || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(r.Code, r.Header(), r.Body.String())
	}
	// A view must discard buffered HTML if another callback corrupts nonce state.
	app = createApplication()
	app.Csp(o)
	app.Use(func(c *Context) { c.Native().Set(cspNonceContextKey, "raw"); c.Next() })
	app.GetResult("/", func(c *Context) error {
		return ViewSetRender(views, c, 200, "page", struct{ Name, Nonce string }{"safe", "bad"})
	})
	if r := corsRequest(app, "GET", "/", nil); r.Code != 500 || strings.Contains(r.Body.String(), "<script") {
		t.Fatal("invalid view nonce state emitted HTML", r.Code, r.Body.String())
	}
}

func TestCSPRealHTTPHeaders(t *testing.T) {
	app := createApplication()
	o := defaultCSPOptions()
	o.NonceDirectives = []string{"script-src"}
	app.Csp(o)
	app.GetResult("/", func(c *Context) error {
		n, err := c.CspNonce()
		if err != nil {
			return err
		}
		c.Text(200, n)
		return nil
	})
	server := httptest.NewServer(app.Native())
	defer server.Close()
	r, err := server.Client().Get(server.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if r.StatusCode != 200 || len(r.Header.Values("Content-Security-Policy")) != 1 || r.Header.Get("Cache-Control") != "no-store" {
		t.Fatal(r.StatusCode, r.Header)
	}
}
