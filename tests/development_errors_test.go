package kranbelk

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func developmentPageOptions() DevelopmentErrorPageOptions {
	return DevelopmentErrorPageOptions{Enabled: true, Environment: "development"}
}
func safeDevelopmentDetails(error) (DevelopmentErrorDetails, error) {
	return DevelopmentErrorDetails{Title: "Order save failed", Message: "The repository rejected the update.", Hint: "Check the configured database."}, nil
}
func developmentErrorRequest(app *Application, peer, host, accept string) *httptest.ResponseRecorder {
	request := httptest.NewRequest("GET", "http://"+host+"/orders/private-id?token=private-query", nil)
	request.RemoteAddr = peer
	request.Header.Set("Accept", accept)
	request.Header.Set("Authorization", "Bearer private-token")
	request.Header.Set("Cookie", "session=private-cookie")
	request.Header.Set("X-Request-ID", "private-correlation")
	response := httptest.NewRecorder()
	app.Native().ServeHTTP(response, request)
	return response
}
func developmentErrorApp(t *testing.T, page *DevelopmentErrorPage) *Application {
	t.Helper()
	app := createApplication()
	app.OnError(page.Handle)
	if err := app.GetNamedResult("orders.show", "/orders/:id", func(*Context) error { return errors.New("private-driver-error") }); err != nil {
		t.Fatal(err)
	}
	return app
}
func assertGenericDevelopmentFailure(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Code != 500 || response.Body.String() != `{"error":"internal_server_error"}` || !strings.HasPrefix(response.Header().Get("Content-Type"), "application/json") {
		t.Fatal(response.Code, response.Body.String(), response.Header())
	}
	assertProfilePrivateHeaders(t, response)
}

func TestDevelopmentPageRequiresExplicitConfiguration(t *testing.T) {
	verify := func(*Context) (bool, error) { return true, nil }
	if defaults := defaultDevelopmentErrorPageOptions(); defaults.Enabled || defaults.Environment != "production" {
		t.Fatal(defaults)
	}
	for _, environment := range []string{"", "production", "Development", "test"} {
		options := DevelopmentErrorPageOptions{Enabled: true, Environment: environment}
		if _, err := createDevelopmentErrorPage(options, verify, safeDevelopmentDetails); err == nil {
			t.Fatal("unsafe environment accepted", environment)
		}
		page := NewDevelopmentErrorPage(options, verify, safeDevelopmentDetails)
		if page.Enabled() {
			t.Fatal("direct construction bypassed environment check")
		}
		assertGenericDevelopmentFailure(t, developmentErrorRequest(developmentErrorApp(t, page), "127.0.0.1:1", "localhost", "text/html"))
	}
	if _, err := createDevelopmentErrorPage(developmentPageOptions(), nil, safeDevelopmentDetails); err == nil {
		t.Fatal("missing authorization accepted")
	}
	if _, err := createDevelopmentErrorPage(developmentPageOptions(), verify, nil); err == nil {
		t.Fatal("missing description accepted")
	}
	page, err := createDevelopmentErrorPage(defaultDevelopmentErrorPageOptions(), nil, nil)
	if err != nil || page.Enabled() {
		t.Fatal(page, err)
	}
	assertGenericDevelopmentFailure(t, developmentErrorRequest(developmentErrorApp(t, page), "127.0.0.1:1", "localhost", "text/html"))
}

func TestDevelopmentPageNegotiatesExplicitHTML(t *testing.T) {
	tests := map[string]bool{
		"text/html": true, "TEXT/HTML; charset=utf-8": true,
		"text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8": true,
		"text/html;q=0.5,application/json;q=0.1":                          true,
		"text/html;q=1.000":                                               true, "text/html;q=0.001": true,
		"": false, "*/*": false, "text/*": false, "application/json": false,
		"text/html;q=0": false, "text/html;q=0.5,application/json": false,
		"text/html,application/json": false, "text/html;q=0.8,*/*": false,
		"text/html;q=NaN": false, "text/html;q=Inf": false, "text/html;q=-1": false,
		"text/html;q=1.001": false, "text/html;q=0.0001": false,
		"text/html;q=0.5;q=1": false, "text/html; broken": false,
		strings.Repeat("text/html,", 32) + "text/html": false, strings.Repeat(" ", 4097): false,
	}
	for accept, wantHTML := range tests {
		t.Run(accept, func(t *testing.T) {
			calls := 0
			page, _ := createDevelopmentErrorPage(developmentPageOptions(), func(*Context) (bool, error) { calls++; return true, nil }, safeDevelopmentDetails)
			response := developmentErrorRequest(developmentErrorApp(t, page), "127.0.0.1:1", "localhost", accept)
			if wantHTML {
				if calls != 1 || !strings.Contains(response.Body.String(), "Order save failed") || response.Header().Get("Content-Type") != "text/html; charset=utf-8" {
					t.Fatal(calls, response.Body.String())
				}
			} else {
				assertGenericDevelopmentFailure(t, response)
				if calls != 0 {
					t.Fatal("non-HTML client reached authorization")
				}
			}
		})
	}
	if developmentHTMLAccepted(http.Header{"Accept": {"text/html", "text/html"}}) {
		t.Fatal("duplicate Accept accepted")
	}
}

func TestDevelopmentPageRetainsPrivacyEscapesTextAndBoundsOutput(t *testing.T) {
	details := DevelopmentErrorDetails{Title: `</h1><img src=x onerror="window.__xss=1">`, Message: "</pre><script>alert(1)</script>\xff日本語", Hint: `<a href="https://example.invalid">check</a>`}
	page, _ := createDevelopmentErrorPage(developmentPageOptions(), func(*Context) (bool, error) { return true, nil }, func(error) (DevelopmentErrorDetails, error) { return details, nil })
	response := developmentErrorRequest(developmentErrorApp(t, page), "[::1]:1", "[::1]:8080", "text/html")
	if response.Code != 500 || strings.Contains(response.Body.String(), "private-") || len(response.Body.String()) > 65536 {
		t.Fatal(response.Body.String())
	}
	document := profileDocument(t, response.Body.String())
	for _, tag := range []string{"script", "img", "a", "iframe", "form", "link", "object", "embed"} {
		if len(profileNodes(document, tag)) != 0 {
			t.Fatal("active diagnostics", tag)
		}
	}
	if !strings.Contains(profileText(document), details.Title) || !strings.Contains(profileText(document), strings.ToValidUTF8(details.Message, "�")) || !strings.Contains(profileText(document), details.Hint) || !strings.Contains(profileText(document), "/orders/:id") || !strings.Contains(profileText(document), "orders.show") {
		t.Fatal("escaped diagnostics or static route lost")
	}
	assertProfilePrivateHeaders(t, response)
	for _, edit := range []func(*DevelopmentErrorDetails){func(d *DevelopmentErrorDetails) { d.Title = " " }, func(d *DevelopmentErrorDetails) { d.Title = strings.Repeat("x", 161) }, func(d *DevelopmentErrorDetails) { d.Message = strings.Repeat("x", 8193) }, func(d *DevelopmentErrorDetails) { d.Hint = strings.Repeat("x", 2049) }} {
		invalid := details
		edit(&invalid)
		page, _ := createDevelopmentErrorPage(developmentPageOptions(), func(*Context) (bool, error) { return true, nil }, func(error) (DevelopmentErrorDetails, error) { return invalid, nil })
		assertGenericDevelopmentFailure(t, developmentErrorRequest(developmentErrorApp(t, page), "127.0.0.1:1", "localhost", "text/html"))
	}
	maximum := DevelopmentErrorDetails{Title: strings.Repeat("&", 160), Message: strings.Repeat("&", 8192), Hint: strings.Repeat("&", 2048)}
	if !validDevelopmentErrorDetails(maximum) || len(renderDevelopmentError(maximum, "GET", "/route", "route")) > 65536 {
		t.Fatal("maximum diagnostics exceeded size bound")
	}
}

func TestDevelopmentPageFailuresCloseAndResponsePreservation(t *testing.T) {
	for _, mode := range []string{"remote", "rebound", "denied", "auth-error", "describe-error", "close-before", "close-auth", "close-describe", "cancel-auth", "nil-error", "auth-response", "describe-response", "prior-response"} {
		t.Run(mode, func(t *testing.T) {
			var page *DevelopmentErrorPage
			var current *Context
			authCalls, descriptionCalls := 0, 0
			page, _ = createDevelopmentErrorPage(developmentPageOptions(), func(c *Context) (bool, error) {
				current = c
				authCalls++
				switch mode {
				case "denied":
					return false, nil
				case "auth-error":
					return false, errors.New("private-auth-error")
				case "close-auth":
					page.Close()
				case "cancel-auth":
					ctx, cancel := context.WithCancel(c.RequestContext())
					cancel()
					c.Native().Request = c.Native().Request.WithContext(ctx)
				case "auth-response":
					c.Text(401, "authentication required")
				}
				return true, nil
			}, func(failure error) (DevelopmentErrorDetails, error) {
				descriptionCalls++
				switch mode {
				case "describe-error":
					return DevelopmentErrorDetails{}, errors.New("private-description-error")
				case "close-describe":
					page.Close()
				case "describe-response":
					current.Text(403, "description unavailable")
				}
				return safeDevelopmentDetails(failure)
			})
			app := developmentErrorApp(t, page)
			if mode == "close-before" {
				page.Close()
				page.Close()
			}
			if mode == "nil-error" || mode == "prior-response" {
				app.Get("/direct", func(c *Context) {
					if mode == "prior-response" {
						c.Text(202, "already written")
					}
					page.Handle(c, nil)
				})
			}
			peer, host := "127.0.0.1:1", "localhost"
			if mode == "remote" {
				peer = "192.0.2.1:1"
			}
			if mode == "rebound" {
				host = "attacker.example"
			}
			response := developmentErrorRequest(app, peer, host, "text/html")
			if mode == "nil-error" || mode == "prior-response" {
				r := httptest.NewRequest("GET", "http://localhost/direct", nil)
				r.RemoteAddr = "127.0.0.1:1"
				r.Header.Set("Accept", "text/html")
				response = httptest.NewRecorder()
				app.Native().ServeHTTP(response, r)
			}
			if mode == "auth-response" || mode == "describe-response" || mode == "prior-response" {
				want := 401
				if mode == "describe-response" {
					want = 403
				}
				if mode == "prior-response" {
					want = 202
				}
				if response.Code != want || strings.Contains(response.Body.String(), "<!doctype") {
					t.Fatal(response.Code, response.Body.String())
				}
			} else {
				assertGenericDevelopmentFailure(t, response)
			}
			if strings.Contains(response.Body.String(), "private-") {
				t.Fatal("callback failure leaked")
			}
			if (mode == "remote" || mode == "rebound" || mode == "close-before") && (authCalls != 0 || descriptionCalls != 0) {
				t.Fatal("guard called callbacks", authCalls, descriptionCalls)
			}
		})
	}
}

func TestDevelopmentPageConcurrentCloseAndExistingObservability(t *testing.T) {
	page, _ := createDevelopmentErrorPage(developmentPageOptions(), func(*Context) (bool, error) { return true, nil }, safeDevelopmentDetails)
	app := developmentErrorApp(t, page)
	profiler, _ := createRequestProfiler(profilerOptions(16))
	app.ProfileRequests(profiler)
	var workers sync.WaitGroup
	for index := 0; index < 8; index++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for count := 0; count < 12; count++ {
				r := developmentErrorRequest(app, "127.0.0.1:1", "localhost", "text/html")
				if r.Code != 500 || strings.Contains(r.Body.String(), "private-") {
					t.Error(r.Code, r.Body.String())
				}
			}
		}()
	}
	workers.Add(1)
	go func() { defer workers.Done(); page.Close() }()
	workers.Wait()
	if page.Enabled() || len(profiler.Snapshot()) != 16 {
		t.Fatal("close or error profiling changed")
	}
	for _, row := range profiler.Snapshot() {
		if row.Status != 500 || row.ErrorCount != 1 {
			t.Fatal("original error was lost or duplicated", row)
		}
	}
}
