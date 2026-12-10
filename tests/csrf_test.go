package kranbelk

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCSRFScopeMethodsAndHeaderValidation(t *testing.T) {
	token := createCSRFToken()
	for _, grouped := range []bool{false, true} {
		for _, method := range []string{"GET", "HEAD", "OPTIONS", "POST", "PUT", "PATCH", "DELETE", "TRACE", "CUSTOM"} {
			for _, kind := range []string{"valid", "missing", "wrong", "duplicate", "comma", "whitespace", "short", "long", "unicode", "cookie", "query", "form"} {
				t.Run(fmt.Sprintf("group=%v/%s/%s", grouped, method, kind), func(t *testing.T) {
					a := createApplication()
					calls, routes, handled := 0, 0, 0
					a.OnError(func(c *Context, e error) { handled++; c.Text(500, "error") })
					options := CSRFOptions{HeaderName: "x-custom-csrf"}
					expected := func(c *Context) (string, error) { calls++; return token, nil }
					handler := func(c *Context) { routes++; c.Status(204) }
					path := "/update"
					if grouped {
						g := a.Group("/api").Group("/v1")
						if e := g.Csrf(options, expected); e != nil {
							t.Fatal(e)
						}
						g.Handle(method, path, handler)
						path = "/api/v1" + path
						a.Post("/outside", handler)
					} else {
						if e := a.Csrf(options, expected); e != nil {
							t.Fatal(e)
						}
						a.Handle(method, path, handler)
					}
					options.HeaderName = "X-Mutated" // registration retains its snapshot
					h := make(http.Header)
					target := path
					body := ""
					switch kind {
					case "valid":
						h.Set("X-Custom-CSRF", token)
					case "wrong":
						h.Set("X-Custom-CSRF", strings.Repeat("a", len(token)))
					case "duplicate":
						h["X-Custom-Csrf"] = []string{token, token}
					case "comma":
						h.Set("X-Custom-CSRF", token+","+token)
					case "whitespace":
						h.Set("X-Custom-CSRF", " "+token)
					case "short":
						h.Set("X-Custom-CSRF", strings.Repeat("a", 25))
					case "long":
						h.Set("X-Custom-CSRF", strings.Repeat("a", 129))
					case "unicode":
						h.Set("X-Custom-CSRF", strings.Repeat("é", 26))
					case "cookie":
						h.Set("Cookie", "X-Custom-CSRF="+token)
					case "query":
						target += "?X-Custom-CSRF=" + token
					case "form":
						h.Set("Content-Type", "application/x-www-form-urlencoded")
						body = "X-Custom-CSRF=" + token
					}
					q := httptest.NewRequest(method, target, strings.NewReader(body))
					q.Header = h
					r := httptest.NewRecorder()
					a.Native().ServeHTTP(r, q)
					safe := method == "GET" || method == "HEAD" || method == "OPTIONS"
					want, wantRoutes, wantCalls := 403, 0, 0
					if safe || kind == "valid" {
						want, wantRoutes = 204, 1
					}
					if !safe && (kind == "valid" || kind == "wrong") {
						wantCalls = 1
					}
					if r.Code != want || routes != wantRoutes || calls != wantCalls || handled != 0 {
						t.Fatal(r.Code, r.Body.String(), routes, calls, handled)
					}
					if want == 403 && (r.Body.String() != `{"error":"csrf_forbidden"}` || r.Header().Get("Cache-Control") != "no-store") {
						t.Fatal(r.Body.String(), r.Header())
					}
					if grouped {
						outside := corsRequest(a, "POST", "/outside", nil)
						if outside.Code != 204 {
							t.Fatal("outside protected")
						}
						if corsRequest(a, "POST", "/missing", nil).Code != 404 {
							t.Fatal("group applied to fallback")
						}
					} else if !safe && corsRequest(a, "POST", "/missing", nil).Code != 403 {
						t.Fatal("app fallback bypassed")
					}
				})
			}
		}
	}
}

func TestCSRFFormSubmissionAndBodyBounds(t *testing.T) {
	token := createCSRFToken()
	for _, tc := range []struct {
		name, contentType, body, header, query string
		want, calls                            int
	}{
		{"valid", "application/x-www-form-urlencoded", "_token=" + token + "&name=%3Chello%3E", "", "", 204, 1},
		{"charset", "application/x-www-form-urlencoded; charset=UTF-8", "_token=" + token + "&name=%3Chello%3E", "", "", 204, 1},
		{"duplicate", "application/x-www-form-urlencoded", "_token=" + token + "&_token=" + token, "", "", 403, 0},
		{"wrong", "application/x-www-form-urlencoded", "_token=" + strings.Repeat("a", len(token)), "", "", 403, 1},
		{"query-only", "application/x-www-form-urlencoded", "name=hello", "", "_token=" + token, 403, 0},
		{"other-media-type", "text/plain", "_token=" + token, "", "", 403, 0},
		{"invalid-media-type", "application/x-www-form-urlencoded; charset=\"", "_token=" + token, "", "", 403, 0},
		{"malformed", "application/x-www-form-urlencoded", "_token=%ZZ", "", "", 403, 0},
		{"too-large", "application/x-www-form-urlencoded", "_token=" + token + "&name=" + strings.Repeat("a", 65536), "", "", 403, 0},
		{"header-precedence", "application/x-www-form-urlencoded", "_token=wrong", token, "", 204, 1},
		{"malformed-header-no-fallback", "application/x-www-form-urlencoded", "_token=" + token, "bad", "", 403, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := createApplication()
			calls, handled := 0, 0
			options := defaultFormCSRFOptions()
			if e := a.CsrfForm(options, func(*Context) (string, error) { calls++; return token, nil }); e != nil {
				t.Fatal(e)
			}
			options.FormField = "changed" // registration retains its snapshot
			a.Post("/form", func(c *Context) {
				handled++
				if tc.header == "" && c.Native().Request.PostFormValue("name") != "<hello>" {
					t.Error("form body unavailable after CSRF")
				}
				c.Status(204)
			})
			target := "/form"
			if tc.query != "" {
				target += "?" + tc.query
			}
			q := httptest.NewRequest("POST", target, strings.NewReader(tc.body))
			q.Header.Set("Content-Type", tc.contentType)
			if tc.header != "" {
				q.Header.Set("X-CSRF-Token", tc.header)
			}
			r := httptest.NewRecorder()
			a.Native().ServeHTTP(r, q)
			wantHandled := 0
			if tc.want == 204 {
				wantHandled = 1
			}
			if r.Code != tc.want || calls != tc.calls || handled != wantHandled {
				t.Fatal(r.Code, r.Body.String(), calls, handled)
			}
		})
	}
	for _, field := range []string{"", "bad name", strings.Repeat("x", 129), "日本語"} {
		a := createApplication()
		g := a.Group("/group")
		opts := defaultFormCSRFOptions()
		opts.FormField = field
		requireError(t, a.CsrfForm(opts, func(*Context) (string, error) { return token, nil }), "form field")
		requireError(t, g.CsrfForm(opts, func(*Context) (string, error) { return token, nil }), "form field")
	}
	a := createApplication()
	g := a.Group("/group")
	if e := g.CsrfForm(defaultFormCSRFOptions(), func(*Context) (string, error) { return token, nil }); e != nil {
		t.Fatal(e)
	}
	g.Post("/form", func(c *Context) { c.Status(204) })
	q := httptest.NewRequest("POST", "/group/form", strings.NewReader("_token="+token))
	q.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r := httptest.NewRecorder()
	a.Native().ServeHTTP(r, q)
	if r.Code != 204 {
		t.Fatal("group form CSRF failed", r.Code, r.Body.String())
	}
	badOptions := defaultFormCSRFOptions()
	badOptions.HeaderName = "Cookie"
	requireError(t, a.CsrfForm(badOptions, func(*Context) (string, error) { return token, nil }), "header")
	requireError(t, a.CsrfForm(defaultFormCSRFOptions(), nil), "callback")
}

func TestCSRFConfigurationAndExpectedTokenErrors(t *testing.T) {
	token := createCSRFToken()
	callback := func(*Context) (string, error) { return token, nil }
	for _, name := range []string{"", "X-", "Cookie", "Authorization", "Origin", "Content-Type", "CSRF-Token", " X-CSRF", "X-CSRF\nOther", "X-É"} {
		a := createApplication()
		g := a.Group("/api")
		if a.Csrf(CSRFOptions{HeaderName: name}, callback) == nil || g.Csrf(CSRFOptions{HeaderName: name}, callback) == nil {
			t.Fatal("invalid header accepted", name)
		}
		a.Post("/", func(c *Context) { c.Status(204) })
		if corsRequest(a, "POST", "/", nil).Code != 204 {
			t.Fatal("invalid registration changed policy")
		}
	}
	a := createApplication()
	requireError(t, a.Csrf(defaultCSRFOptions(), nil), "callback")
	requireError(t, a.Group("/api").Csrf(defaultCSRFOptions(), nil), "callback")
	for _, kind := range []string{"missing", "wrapped", "outage", "empty", "short", "long", "bad-alphabet", "unequal-length", "minimum", "maximum"} {
		a := createApplication()
		handled := 0
		a.OnError(func(c *Context, e error) { handled++; c.Text(503, "unavailable") })
		supplied := token
		a.Csrf(defaultCSRFOptions(), func(*Context) (string, error) {
			switch kind {
			case "missing":
				return "", csrfTokenMissing()
			case "wrapped":
				return "", fmt.Errorf("private session: %w", csrfTokenMissing())
			case "outage":
				return "", errors.New("private store failure")
			case "empty":
				return "", nil
			case "short":
				return strings.Repeat("a", 25), nil
			case "long":
				return strings.Repeat("a", 129), nil
			case "bad-alphabet":
				return strings.Repeat("!", 52), nil
			case "unequal-length":
				return token + "a", nil
			case "minimum", "maximum":
				return supplied, nil
			}
			return token, nil
		})
		if kind == "minimum" {
			supplied = strings.Repeat("a", 26)
		}
		if kind == "maximum" {
			supplied = strings.Repeat("a", 128)
		}
		routes := 0
		a.Post("/", func(c *Context) { routes++; c.Status(204) })
		r := corsRequest(a, "POST", "/", http.Header{"X-Csrf-Token": {supplied}})
		want, wantErrors, wantRoutes := 503, 1, 0
		switch kind {
		case "missing", "wrapped", "unequal-length":
			want, wantErrors = 403, 0
		case "minimum", "maximum":
			want, wantErrors, wantRoutes = 204, 0, 1
		}
		if r.Code != want || handled != wantErrors || routes != wantRoutes || strings.Contains(r.Body.String(), "private") {
			t.Fatal(kind, r.Code, r.Body.String(), handled, routes)
		}
	}
}

func TestCSRFCommittedAbortedAndCanceledRequests(t *testing.T) {
	token := createCSRFToken()
	for _, stage := range []string{"before", "callback", "callback-error", "callback-missing", "callback-abort"} {
		a := createApplication()
		calls := 0
		if stage == "before" {
			a.Use(func(c *Context) { c.Text(202, "kept") })
		}
		a.Csrf(defaultCSRFOptions(), func(c *Context) (string, error) {
			calls++
			if stage == "callback-abort" {
				c.Abort()
				return token, nil
			}
			c.Text(202, "kept")
			if stage == "callback-error" {
				return "", errors.New("private")
			}
			if stage == "callback-missing" {
				return "", csrfTokenMissing()
			}
			return token, nil
		})
		a.Post("/", func(*Context) { t.Fatal("route after response/abort") })
		r := corsRequest(a, "POST", "/", http.Header{"X-Csrf-Token": {token}})
		want, body := 202, "kept"
		if stage == "callback-abort" {
			want, body = 200, ""
		}
		if r.Code != want || r.Body.String() != body {
			t.Fatal(stage, r.Code, r.Body.String())
		}
		if stage == "before" && calls != 0 {
			t.Fatal("callback after commit")
		}
	}
	for _, deadline := range []bool{false, true} {
		a := createApplication()
		if deadline {
			a.RequestTimeout(10 * time.Millisecond)
		}
		a.Csrf(defaultCSRFOptions(), func(c *Context) (string, error) {
			if !deadline {
				t.Fatal("callback after cancellation")
			}
			<-c.RequestContext().Done()
			return "", c.RequestContext().Err()
		})
		a.Post("/", func(*Context) { t.Fatal("route after cancellation") })
		ctx := context.Background()
		if !deadline {
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			cancel()
		}
		q := httptest.NewRequest("POST", "/", nil).WithContext(ctx)
		q.Header.Set("X-CSRF-Token", token)
		r := httptest.NewRecorder()
		a.Native().ServeHTTP(r, q)
		want := 500
		if deadline {
			want = 504
		}
		if r.Code != want {
			t.Fatal(deadline, r.Code, r.Body.String())
		}
	}
}

func TestCSRFDoesNotReadOrModifyRequestBody(t *testing.T) {
	token := createCSRFToken()
	a := createApplication()
	a.Csrf(defaultCSRFOptions(), func(*Context) (string, error) { return token, nil })
	a.PostResult("/", func(c *Context) error {
		var payload struct {
			Value string `json:"value"`
		}
		if e := testBindJSON(c, &payload); e != nil {
			return e
		}
		c.Text(200, payload.Value)
		return nil
	})
	q := httptest.NewRequest("POST", "/", strings.NewReader(`{"value":"unchanged"}`))
	q.Header.Set("Content-Type", "application/json")
	q.Header.Set("X-CSRF-Token", token)
	r := httptest.NewRecorder()
	a.Native().ServeHTTP(r, q)
	if r.Code != 200 || r.Body.String() != "unchanged" {
		t.Fatal(r.Code, r.Body.String())
	}
	// Rejection occurs without even consuming a byte from a request body.
	body := bytes.NewBufferString("body must remain unread")
	q = httptest.NewRequest("POST", "/", body)
	r = httptest.NewRecorder()
	a.Native().ServeHTTP(r, q)
	if r.Code != 403 || body.String() != "body must remain unread" {
		t.Fatal(r.Code, body.String())
	}
}

func TestCSRFSessionBindingCORSLogsAndConcurrency(t *testing.T) {
	alice, bob := createCSRFToken(), createCSRFToken()
	a := createApplication()
	a.SecurityHeaders(defaultSecurityHeadersOptions())
	a.RequestIDs(false)
	o := defaultCORSOptions([]string{"https://web.example"})
	o.AllowedHeaders = append(o.AllowedHeaders, "X-CSRF-Token")
	o.AllowCredentials = true
	a.Cors(o)
	g := a.Group("/account")
	testRouteGroupAuthenticate(g, authKey, AuthenticationOptions{Challenge: "Session"}, func(c *Context) (*authUser, error) {
		id, e := c.Cookie("session")
		if e != nil || (id != "alice" && id != "bob") {
			return nil, authenticationRequired()
		}
		return &authUser{Name: id}, nil
	})
	g.Csrf(defaultCSRFOptions(), func(c *Context) (string, error) {
		u, e := testContextPrincipal(c, authKey)
		if e != nil {
			return "", e
		}
		if u.Name == "alice" {
			return alice, nil
		}
		return bob, nil
	})
	g.Post("/update", func(c *Context) { c.Status(204) })
	var logs []RequestLog
	a.OnRequestLog(func(e RequestLog) { logs = append(logs, e) })
	h := http.Header{"Origin": {"https://web.example"}, "Access-Control-Request-Method": {"POST"}, "Access-Control-Request-Headers": {"X-CSRF-Token"}}
	if r := corsRequest(a, "OPTIONS", "/account/update", h); r.Code != 204 {
		t.Fatal(r.Code)
	}
	if r := corsRequest(a, "POST", "/account/update", nil); r.Code != 401 {
		t.Fatal("CSRF ahead of authentication", r.Code)
	}
	h = http.Header{"Origin": {"https://web.example"}, "Cookie": {"session=alice"}, "X-Csrf-Token": {bob}}
	r := corsRequest(a, "POST", "/account/update", h)
	if r.Code != 403 || r.Header().Get("Access-Control-Allow-Origin") != "https://web.example" || r.Header().Get("X-Content-Type-Options") != "nosniff" || r.Header().Get("X-Request-ID") == "" {
		t.Fatal(r.Code, r.Header())
	}
	last := logs[len(logs)-1]
	if last.Status != 403 || last.ErrorCount != 0 || last.Bytes != r.Body.Len() {
		t.Fatal(last)
	}
	// Disable this deliberately sequential log collector before concurrent execution.
	a.OnRequestLog(nil)
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			user, token := "alice", alice
			if i%2 == 1 {
				user, token = "bob", bob
			}
			want := 204
			if i%3 == 0 {
				token = createCSRFToken()
				want = 403
			}
			r := corsRequest(a, "POST", "/account/update", http.Header{"Cookie": {"session=" + user}, "X-Csrf-Token": {token}})
			if r.Code != want {
				t.Errorf("%s: %d", user, r.Code)
			}
		}(i)
	}
	wg.Wait()
}

func TestCSRFTokenGeneration(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 128; i++ {
		v := createCSRFToken()
		if !csrfTokenPattern.MatchString(v) || seen[v] {
			t.Fatal("invalid/duplicate generated token")
		}
		seen[v] = true
	}
}

func TestCSRFExpectedTokenReplacementAndNoBearerBypass(t *testing.T) {
	current := createCSRFToken()
	old := current
	a := createApplication()
	a.Csrf(defaultCSRFOptions(), func(*Context) (string, error) { return current, nil })
	a.Post("/", func(c *Context) { c.Status(204) })
	h := http.Header{"X-Csrf-Token": {old}}
	if corsRequest(a, "POST", "/", h).Code != 204 {
		t.Fatal("initial token rejected")
	}
	current = createCSRFToken()
	if corsRequest(a, "POST", "/", h).Code != 403 {
		t.Fatal("previous expected token remained cached")
	}
	h.Set("X-CSRF-Token", current)
	if corsRequest(a, "POST", "/", h).Code != 204 {
		t.Fatal("replacement token rejected")
	}
	h.Del("X-CSRF-Token")
	h.Set("Authorization", "Bearer arbitrary")
	if corsRequest(a, "POST", "/", h).Code != 403 {
		t.Fatal("Authorization header bypassed CSRF")
	}
}
