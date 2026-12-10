package kranbelk

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestSecurityHeadersScopeAndDefaults(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		app := createApplication()
		options := defaultSecurityHeadersOptions()
		if grouped {
			group := app.Group("/api")
			if err := group.SecurityHeaders(options); err != nil {
				t.Fatal(err)
			}
			group.Get("/resource", func(c *Context) { c.Text(200, "ok") })
		} else {
			if err := app.SecurityHeaders(options); err != nil {
				t.Fatal(err)
			}
			app.Get("/api/resource", func(c *Context) { c.Text(200, "ok") })
		}
		app.Get("/outside", func(c *Context) { c.Status(204) })
		response := corsRequest(app, "GET", "/api/resource", nil)
		if response.Code != 200 || response.Header().Get("X-Content-Type-Options") != "nosniff" || response.Header().Get("X-Frame-Options") != "DENY" || response.Header().Get("Referrer-Policy") != "strict-origin-when-cross-origin" {
			t.Fatal(response.Code, response.Header())
		}
		for _, name := range []string{"Content-Security-Policy", "Permissions-Policy", "Cross-Origin-Resource-Policy", "Strict-Transport-Security"} {
			if response.Header().Get(name) != "" {
				t.Fatal("unconfigured policy was emitted", response.Header())
			}
		}
		outside := corsRequest(app, "GET", "/outside", nil)
		if (outside.Header().Get("X-Frame-Options") == "DENY") == grouped {
			t.Fatal("policy scope incorrect", outside.Header())
		}
	}
}

func TestSecurityHeadersConfigurationAndSnapshots(t *testing.T) {
	cases := []struct {
		name string
		edit func(*SecurityHeadersOptions)
	}{
		{"frame", func(o *SecurityHeadersOptions) { o.FrameOptions = "ALLOW-FROM https://web.example" }},
		{"frame-casing", func(o *SecurityHeadersOptions) { o.FrameOptions = "deny" }},
		{"referrer", func(o *SecurityHeadersOptions) { o.ReferrerPolicy = "invalid" }},
		{"resource", func(o *SecurityHeadersOptions) { o.CrossOriginResourcePolicy = "invalid" }},
		{"CSP-newline", func(o *SecurityHeadersOptions) { o.ContentSecurityPolicy = "default-src 'self'\r\nInjected: true" }},
		{"permissions-newline", func(o *SecurityHeadersOptions) { o.PermissionsPolicy = "camera=()\nInjected: true" }},
		{"CSP-unicode", func(o *SecurityHeadersOptions) { o.ContentSecurityPolicy = "default-src 例.example" }},
		{"permissions-tab", func(o *SecurityHeadersOptions) { o.PermissionsPolicy = "camera=()\t" }},
	}
	for _, grouped := range []bool{false, true} {
		for _, test := range cases {
			t.Run(test.name, func(t *testing.T) {
				app := createApplication()
				options := defaultSecurityHeadersOptions()
				test.edit(&options)
				var err error
				if grouped {
					group := app.Group("/api")
					err = group.SecurityHeaders(options)
					group.Get("/", func(c *Context) { c.Status(204) })
				} else {
					err = app.SecurityHeaders(options)
					app.Get("/api/", func(c *Context) { c.Status(204) })
				}
				if err == nil {
					t.Fatal("invalid policy accepted")
				}
				response := corsRequest(app, "GET", "/api/", nil)
				if response.Code != 204 || response.Header().Get("X-Frame-Options") != "" {
					t.Fatal("failed configuration changed middleware")
				}
			})
		}
	}
	for _, policy := range []string{"", "no-referrer", "no-referrer-when-downgrade", "same-origin", "origin", "strict-origin", "origin-when-cross-origin", "strict-origin-when-cross-origin", "unsafe-url"} {
		options := defaultSecurityHeadersOptions()
		options.ReferrerPolicy = policy
		if _, err := checkedSecurityHeaders(options); err != nil {
			t.Fatal(policy, err)
		}
	}
	for _, policy := range []string{"", "same-origin", "same-site", "cross-origin"} {
		options := defaultSecurityHeadersOptions()
		options.CrossOriginResourcePolicy = policy
		if _, err := checkedSecurityHeaders(options); err != nil {
			t.Fatal(policy, err)
		}
	}
	app := createApplication()
	options := SecurityHeadersOptions{FrameOptions: "SAMEORIGIN", ReferrerPolicy: "no-referrer", ContentSecurityPolicy: "default-src 'self'; frame-ancestors 'none'", PermissionsPolicy: "camera=(), microphone=()", CrossOriginResourcePolicy: "same-origin"}
	if err := app.SecurityHeaders(options); err != nil {
		t.Fatal(err)
	}
	options.FrameOptions = "DENY"
	options.ContentSecurityPolicy = "default-src 'none'"
	app.Get("/", func(c *Context) { c.Status(204) })
	response := corsRequest(app, "GET", "/", nil)
	if response.Header().Get("X-Content-Type-Options") != "" || response.Header().Get("X-Frame-Options") != "SAMEORIGIN" || response.Header().Get("Content-Security-Policy") != "default-src 'self'; frame-ancestors 'none'" || response.Header().Get("Permissions-Policy") != "camera=(), microphone=()" || response.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Fatal("configured headers changed", response.Header())
	}
	app = createApplication()
	if err := app.SecurityHeaders(SecurityHeadersOptions{}); err != nil {
		t.Fatal(err)
	}
	app.Get("/", func(c *Context) { c.Status(204) })
	response = corsRequest(app, "GET", "/", nil)
	if len(response.Header()) != 0 {
		t.Fatal("disabled options emitted headers", response.Header())
	}
}

func TestSecurityHeadersErrorPreflightAndOverrides(t *testing.T) {
	app := createApplication()
	app.SecurityHeaders(defaultSecurityHeadersOptions())
	app.Cors(defaultCORSOptions([]string{"https://web.example"}))
	app.GetResult("/error", func(*Context) error { return errors.New("private") })
	app.Get("/panic", func(*Context) { panic("private") })
	for _, test := range []struct {
		method, path, origin string
		preflight            bool
		status               int
	}{
		{"GET", "/error", "https://web.example", false, 500}, {"GET", "/panic", "https://web.example", false, 500},
		{"GET", "/missing", "https://web.example", false, 404}, {"POST", "/error", "https://web.example", false, 405},
		{"GET", "/error", "https://denied.example", false, 403}, {"OPTIONS", "/error", "https://web.example", true, 204},
	} {
		headers := http.Header{"Origin": {test.origin}}
		if test.preflight {
			headers.Set("Access-Control-Request-Method", "GET")
		}
		response := corsRequest(app, test.method, test.path, headers)
		if response.Code != test.status || response.Header().Get("X-Content-Type-Options") != "nosniff" || response.Header().Get("X-Frame-Options") != "DENY" {
			t.Fatal(response.Code, response.Header())
		}
		if strings.Contains(response.Body.String(), "private") {
			t.Fatal("private error leaked")
		}
	}
	group := app.Group("/embedded")
	options := defaultSecurityHeadersOptions()
	options.FrameOptions = "SAMEORIGIN"
	group.SecurityHeaders(options)
	group.Get("/", func(c *Context) { c.SetHeader("Referrer-Policy", "no-referrer"); c.Text(200, "ok") })
	response := corsRequest(app, "GET", "/embedded/", nil)
	if response.Header().Get("X-Frame-Options") != "SAMEORIGIN" || response.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("explicit downstream override failed", response.Header())
	}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			response := corsRequest(app, "GET", "/embedded/", nil)
			if response.Code != 200 || response.Header().Get("X-Frame-Options") != "SAMEORIGIN" {
				t.Error("concurrent policy mismatch")
			}
		}()
	}
	wg.Wait()
}
