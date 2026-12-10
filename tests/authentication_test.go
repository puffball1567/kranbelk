package kranbelk

import (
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

var authKey = PrincipalKey[*authUser]{Name: "user"}
var authOptions = AuthenticationOptions{Challenge: `Bearer realm="api"`}

func TestAuthenticationOutcomesAndScope(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		for _, outcome := range []string{"ok", "missing", "wrapped", "nil", "verify-error", "denied", "check-error", "verify-written", "verify-aborted", "check-written", "check-aborted"} {
			t.Run(fmt.Sprintf("group=%v/%s", grouped, outcome), func(t *testing.T) {
				app := createApplication()
				verifyCalls, checkCalls, routeCalls, errorCalls := 0, 0, 0, 0
				app.OnError(func(c *Context, e error) { errorCalls++; c.Text(503, "backend unavailable") })
				verify := func(c *Context) (*authUser, error) {
					verifyCalls++
					switch outcome {
					case "missing":
						return nil, authenticationRequired()
					case "wrapped":
						return nil, fmt.Errorf("hidden credential detail: %w", authenticationRequired())
					case "nil":
						return nil, nil
					case "verify-error":
						return nil, errors.New("private backend detail")
					case "verify-written":
						c.Text(202, "already sent")
					case "verify-aborted":
						c.Abort()
					}
					return &authUser{Name: "alice", Admin: true}, nil
				}
				check := func(c *Context, u *authUser) (bool, error) {
					checkCalls++
					if u.Name != "alice" {
						t.Fatal("wrong principal")
					}
					switch outcome {
					case "denied":
						return false, nil
					case "check-error":
						return false, errors.New("private policy detail")
					case "check-written":
						c.Text(202, "already sent")
						return false, nil
					case "check-aborted":
						c.Abort()
					}
					return true, nil
				}
				path := "/private"
				handler := func(c *Context) {
					routeCalls++
					u, e := testContextPrincipal(c, authKey)
					if e != nil || u.Name != "alice" {
						t.Fatal(u, e)
					}
					c.Text(200, u.Name)
				}
				if grouped {
					g := app.Group("/api")
					if e := testRouteGroupAuthenticate(g, authKey, authOptions, verify); e != nil {
						t.Fatal(e)
					}
					if e := testRouteGroupAuthorize(g, authKey, authOptions, check); e != nil {
						t.Fatal(e)
					}
					g.Get(path, handler)
					path = "/api" + path
					app.Get("/public", func(c *Context) {
						if _, e := testContextPrincipal(c, authKey); !errors.Is(e, authenticationRequired()) {
							t.Fatal("leaked auth", e)
						}
						c.Status(204)
					})
				} else {
					if e := testApplicationAuthenticate(app, authKey, authOptions, verify); e != nil {
						t.Fatal(e)
					}
					if e := testApplicationAuthorize(app, authKey, authOptions, check); e != nil {
						t.Fatal(e)
					}
					app.Get(path, handler)
				}
				r := corsRequest(app, "GET", path, nil)
				wantStatus, wantRoute, wantCheck, wantErrors := 200, 1, 1, 0
				switch outcome {
				case "missing", "wrapped":
					wantStatus, wantRoute, wantCheck = 401, 0, 0
				case "nil", "verify-error":
					wantStatus, wantRoute, wantCheck, wantErrors = 503, 0, 0, 1
				case "denied":
					wantStatus, wantRoute = 403, 0
				case "check-error":
					wantStatus, wantRoute, wantErrors = 503, 0, 1
				case "verify-written":
					wantStatus, wantRoute, wantCheck = 202, 0, 0
				case "verify-aborted":
					wantRoute, wantCheck = 0, 0
				case "check-written":
					wantStatus, wantRoute = 202, 0
				case "check-aborted":
					wantRoute = 0
				}
				if r.Code != wantStatus || verifyCalls != 1 || checkCalls != wantCheck || routeCalls != wantRoute || errorCalls != wantErrors {
					t.Fatalf("status=%d calls=%d/%d/%d/%d body=%q", r.Code, verifyCalls, checkCalls, routeCalls, errorCalls, r.Body.String())
				}
				if strings.Contains(r.Body.String(), "private") || strings.Contains(r.Body.String(), "credential") {
					t.Fatal("leaked details")
				}
				if wantStatus == 401 && r.Header().Get("WWW-Authenticate") != authOptions.Challenge {
					t.Fatal("missing challenge")
				}
				if wantStatus == 403 && r.Body.String() != `{"error":"forbidden"}` {
					t.Fatal(r.Body.String())
				}
				if grouped && corsRequest(app, "GET", "/public", nil).Code != 204 {
					t.Fatal("public route affected")
				}
			})
		}
	}
}

func TestAuthenticationValidationAndMissingIdentity(t *testing.T) {
	verify := func(*Context) (*authUser, error) { return &authUser{Name: "alice"}, nil }
	check := func(*Context, *authUser) (bool, error) { t.Fatal("check called without principal"); return true, nil }
	for _, name := range []string{"", " ", " padded", "padded "} {
		key := PrincipalKey[*authUser]{Name: name}
		a := createApplication()
		g := a.Group("/api")
		for _, e := range []error{testApplicationAuthenticate(a, key, authOptions, verify), testRouteGroupAuthenticate(g, key, authOptions, verify), testApplicationAuthorize(a, key, authOptions, check), testRouteGroupAuthorize(g, key, authOptions, check)} {
			requireError(t, e, "name")
		}
	}
	for _, challenge := range []string{"", " Bearer", "Bearer ", "Bearer\r\nX: bad", "Bear\ter", "Bearer\x7f", "Béarer", "=bad"} {
		a := createApplication()
		o := AuthenticationOptions{Challenge: challenge}
		requireError(t, testApplicationAuthenticate(a, authKey, o, verify), "challenge")
		requireError(t, testApplicationAuthorize(a, authKey, o, check), "challenge")
	}
	a := createApplication()
	raw := NewRouteGroup(a.Native().Group("/raw"))
	requireError(t, testRouteGroupAuthenticate(raw, authKey, authOptions, verify), "Application-owned")
	requireError(t, testRouteGroupAuthorize(raw, authKey, authOptions, check), "Application-owned")
	requireError(t, testApplicationAuthenticate(a, authKey, authOptions, nil), "callback")
	requireError(t, testApplicationAuthorize(a, authKey, authOptions, nil), "callback")
	if e := testApplicationAuthorize(a, authKey, authOptions, check); e != nil {
		t.Fatal(e)
	}
	a.Get("/", func(*Context) { t.Fatal("route after missing identity") })
	r := corsRequest(a, "GET", "/", nil)
	if r.Code != 401 || r.Header().Get("WWW-Authenticate") == "" {
		t.Fatal(r.Code, r.Header())
	}
	_, e := testprincipalFromContext[*authUser](nil, authKey)
	requireError(t, e, "context")
	_, e = testprincipalFromContext(context.Background(), authKey)
	if !errors.Is(e, authenticationRequired()) {
		t.Fatal(e)
	}
	_, e = testprincipalFromContext(context.Background(), PrincipalKey[string]{})
	requireError(t, e, "name")
	// Corrupt native integration must fail operationally instead of bypassing auth.
	_, e = testprincipalFromContext(context.WithValue(context.Background(), authenticationContextKey, "bad"), authKey)
	requireError(t, e, "invalid")
}

func TestBearerTokenParsing(t *testing.T) {
	for _, tc := range []struct {
		values []string
		token  string
	}{
		{nil, ""}, {[]string{""}, ""}, {[]string{"Basic abc"}, ""}, {[]string{"Bearer"}, ""},
		{[]string{"Bearer a", "Bearer b"}, ""}, {[]string{"Bearer a,b"}, ""}, {[]string{"Bearer a b"}, ""},
		{[]string{"Bearer\tabc"}, ""}, {[]string{"Bearer abc "}, ""}, {[]string{" Bearer abc"}, ""},
		{[]string{"Bearer ="}, ""}, {[]string{"Bearer a=b"}, ""}, {[]string{"Bearer K"}, ""}, {[]string{"Bearer a\nb"}, ""},
		{[]string{"Bearer aAZ09-._~+/=="}, "aAZ09-._~+/=="}, {[]string{"bEaReR   token"}, "token"},
	} {
		t.Run(fmt.Sprintf("%q", tc.values), func(t *testing.T) {
			a := createApplication()
			a.Get("/", func(c *Context) {
				v, e := c.BearerToken()
				if tc.token == "" {
					if !errors.Is(e, authenticationRequired()) {
						t.Fatal(v, e)
					}
				} else if e != nil || v != tc.token {
					t.Fatal(v, e)
				}
				c.Status(204)
			})
			r := corsRequest(a, "GET", "/?access_token=ignored", http.Header{"Authorization": tc.values})
			if r.Code != 204 {
				t.Fatal(r.Code)
			}
		})
	}
}

func TestAuthenticationIdentityCannotChangeOrWiden(t *testing.T) {
	for _, mode := range []string{"duplicate", "other-name", "other-type"} {
		a := createApplication()
		testApplicationAuthenticate(a, authKey, authOptions, func(*Context) (*authUser, error) { return &authUser{Name: "alice"}, nil })
		switch mode {
		case "duplicate":
			testApplicationAuthenticate(a, authKey, authOptions, func(*Context) (*authUser, error) { return &authUser{Name: "bob"}, nil })
		case "other-name":
			testApplicationAuthorize(a, PrincipalKey[*authUser]{Name: "other"}, authOptions, func(*Context, *authUser) (bool, error) { t.Fatal("wrong key authorized"); return true, nil })
		case "other-type":
			testApplicationAuthorize(a, PrincipalKey[any]{Name: "user"}, authOptions, func(*Context, any) (bool, error) { t.Fatal("widened key authorized"); return true, nil })
		}
		a.Get("/", func(*Context) { t.Fatal("route after identity error") })
		if r := corsRequest(a, "GET", "/", nil); r.Code != 500 {
			t.Fatal(mode, r.Code)
		}
	}
}

func TestAuthenticationCommittedResponseAndOrdering(t *testing.T) {
	for _, authorization := range []bool{false, true} {
		a := createApplication()
		a.Use(func(c *Context) { c.Text(202, "kept") })
		if authorization {
			testApplicationAuthorize(a, authKey, authOptions, func(*Context, *authUser) (bool, error) { t.Fatal("check after commit"); return false, nil })
		} else {
			testApplicationAuthenticate(a, authKey, authOptions, func(*Context) (*authUser, error) {
				t.Fatal("verify after commit")
				return nil, authenticationRequired()
			})
		}
		a.Get("/", func(*Context) { t.Fatal("route after commit") })
		r := corsRequest(a, "GET", "/", nil)
		if r.Code != 202 || r.Body.String() != "kept" {
			t.Fatal(r.Code, r.Body.String())
		}
	}
	a := createApplication()
	a.SecurityHeaders(defaultSecurityHeadersOptions())
	a.Cors(defaultCORSOptions([]string{"https://web.example"}))
	calls := 0
	testApplicationAuthenticate(a, authKey, authOptions, func(c *Context) (*authUser, error) { calls++; return nil, authenticationRequired() })
	a.Get("/", func(*Context) { t.Fatal("unauthenticated route") })
	preflight := http.Header{"Origin": {"https://web.example"}, "Access-Control-Request-Method": {"GET"}, "Access-Control-Request-Headers": {"Authorization"}}
	r := corsRequest(a, "OPTIONS", "/", preflight)
	if r.Code != 204 || calls != 0 {
		t.Fatal(r.Code, calls)
	}
	r = corsRequest(a, "GET", "/", http.Header{"Origin": {"https://web.example"}})
	if r.Code != 401 || calls != 1 || r.Header().Get("Access-Control-Allow-Origin") != "https://web.example" || r.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal(r.Code, r.Header(), calls)
	}
}

func TestAuthenticatedPrincipalInKernelRequestScope(t *testing.T) {
	a := createApplication()
	k := createKernel(a)
	key := ServiceKey[*authUser]{Name: "current-user"}
	if e := k.Add(ServiceProvider{Name: "identity", Register: func(c *Container) error {
		return testContainerScoped(c, key, nil, func(r *ServiceResolver) (*authUser, error) {
			if r.Context().Value(requestContextKey{}) != "preserved" {
				t.Error("lost context value")
			}
			if _, ok := r.Context().Deadline(); !ok {
				t.Error("lost deadline")
			}
			return testprincipalFromContext(r.Context(), authKey)
		})
	}, Boot: func(a *Application, root *ServiceResolver, _ context.Context) error {
		if _, e := testprincipalFromContext(root.Context(), authKey); !errors.Is(e, authenticationRequired()) {
			t.Error("singleton sees principal")
		}
		if e := testApplicationAuthenticate(a, authKey, authOptions, func(c *Context) (*authUser, error) {
			v, e := c.BearerToken()
			if e != nil {
				return nil, e
			}
			return &authUser{Name: v}, nil
		}); e != nil {
			return e
		}
		a.GetResult("/", func(c *Context) error {
			r, e := c.Services()
			if e != nil {
				return e
			}
			u, e := testServiceResolverGet(r, key)
			if e != nil {
				return e
			}
			again, e := testServiceResolverGet(r, key)
			if again != u || e != nil {
				t.Error("not cached")
			}
			c.Text(200, u.Name)
			return nil
		})
		return nil
	}}); e != nil {
		t.Fatal(e)
	}
	if _, e := k.Start(context.Background(), time.Second); e != nil {
		t.Fatal(e)
	}
	defer k.Shutdown(context.Background())
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := fmt.Sprintf("user%d", i)
			ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), requestContextKey{}, "preserved"), time.Second)
			defer cancel()
			r := httptest.NewRecorder()
			q := httptest.NewRequest("GET", "/", nil).WithContext(ctx)
			q.Header.Set("Authorization", "Bearer "+name)
			a.Native().ServeHTTP(r, q)
			if r.Code != 200 || r.Body.String() != name {
				t.Errorf("%s: %d %q", name, r.Code, r.Body.String())
			}
		}(i)
	}
	wg.Wait()
	// Even an explicitly inherited context from an earlier request cannot reuse its identity.
	var inherited context.Context
	b := createApplication()
	testApplicationAuthenticate(b, authKey, authOptions, func(*Context) (*authUser, error) { return &authUser{Name: "original"}, nil })
	b.Get("/", func(c *Context) {
		inherited = c.RequestContext()
		ctx, cancel := context.WithCancel(inherited)
		cancel()
		u, e := testprincipalFromContext(ctx, authKey)
		if e != nil || u.Name != "original" || ctx.Err() != context.Canceled {
			t.Fatal(u, e, ctx.Err())
		}
		c.Status(204)
	})
	corsRequest(b, "GET", "/", nil)
	c := createApplication()
	testApplicationAuthorize(c, authKey, authOptions, func(*Context, *authUser) (bool, error) { t.Fatal("inherited identity"); return true, nil })
	c.Get("/", func(*Context) { t.Fatal("inherited route") })
	r := httptest.NewRecorder()
	c.Native().ServeHTTP(r, httptest.NewRequest("GET", "/", nil).WithContext(inherited))
	if r.Code != 401 {
		t.Fatal(r.Code)
	}
	plain := createApplication()
	plain.Get("/", func(c *Context) {
		if _, e := testContextPrincipal(c, authKey); !errors.Is(e, authenticationRequired()) {
			t.Error("plain app inherited identity", e)
		}
		c.Status(204)
	})
	plain.Native().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil).WithContext(inherited))
	// Native authentication state expires when the request completes.
	if _, e := testprincipalFromContext(inherited, authKey); !errors.Is(e, authenticationRequired()) {
		t.Fatal(e)
	}

}

func TestNestedAuthenticationGroupAndContextOptIn(t *testing.T) {
	a := createApplication()
	root := context.WithValue(context.Background(), requestContextKey{}, "untouched")
	verify := func(*Context) (*authUser, error) { return &authUser{Name: "nested"}, nil }
	// Rejected authentication configuration must not enable context replacement.
	requireError(t, testApplicationAuthenticate(a, authKey, AuthenticationOptions{}, verify), "challenge")
	a.Get("/public", func(c *Context) {
		if c.RequestContext() != root {
			t.Fatal("rejected configuration changed context")
		}
		c.Status(204)
	})
	a.Native().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/public", nil).WithContext(root))
	g := a.Group("/api").Group("/admin")
	if e := testRouteGroupAuthenticate(g, authKey, authOptions, verify); e != nil {
		t.Fatal(e)
	}
	g.Get("/profile", func(c *Context) {
		u, e := testContextPrincipal(c, authKey)
		if e != nil {
			t.Fatal(e)
		}
		c.Text(200, u.Name)
	})
	r := corsRequest(a, "GET", "/api/admin/profile", nil)
	if r.Code != 200 || r.Body.String() != "nested" {
		t.Fatal(r.Code, r.Body.String())
	}
}

func TestRejectedAuthenticationConfigurationPreservesCorrectedPipeline(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		t.Run(fmt.Sprintf("group=%v", grouped), func(t *testing.T) {
			app := createApplication()
			policies := createPolicySet[*authUser]()
			if err := policies.Define("reports.view", nil); err == nil {
				t.Fatal("missing rule accepted")
			}
			verifyCalls, policyCalls, routeCalls := 0, 0, 0
			verify := func(ctx *Context) (*authUser, error) {
				verifyCalls++
				if ctx.Header("Authorization") != "Bearer good" {
					return nil, authenticationRequired()
				}
				return &authUser{Name: "alice", Admin: ctx.Header("X-Role") == "admin"}, nil
			}
			if err := policies.Define("reports.view", func(_ *Context, user *authUser) (bool, error) { policyCalls++; return user.Admin, nil }); err != nil {
				t.Fatal("rejected rule reserved ability", err)
			}
			route := func(ctx *Context) { routeCalls++; ctx.Text(200, "allowed") }
			if grouped {
				group := app.Group("/private")
				if err := testRouteGroupAuthenticate[*authUser](group, authKey, authOptions, nil); err == nil {
					t.Fatal("missing group verifier accepted")
				}
				if err := testRouteGroupAuthorize[*authUser](group, authKey, authOptions, nil); err == nil {
					t.Fatal("missing group check accepted")
				}
				if err := testRouteGroupAuthorizeAbility[*authUser](group, authKey, authOptions, nil, "reports.view"); err == nil {
					t.Fatal("missing group policy catalog accepted")
				}
				if err := testRouteGroupAuthenticate(group, authKey, authOptions, verify); err != nil {
					t.Fatal(err)
				}
				if err := testRouteGroupAuthorizeAbility(group, authKey, authOptions, policies, "reports.view"); err != nil {
					t.Fatal(err)
				}
				group.Get("/reports", route)
			} else {
				if err := testApplicationAuthenticate[*authUser](app, authKey, authOptions, nil); err == nil {
					t.Fatal("missing application verifier accepted")
				}
				if err := testApplicationAuthorize[*authUser](app, authKey, authOptions, nil); err == nil {
					t.Fatal("missing application check accepted")
				}
				if err := testApplicationAuthorizeAbility[*authUser](app, authKey, authOptions, nil, "reports.view"); err == nil {
					t.Fatal("missing application policy catalog accepted")
				}
				if err := testApplicationAuthenticate(app, authKey, authOptions, verify); err != nil {
					t.Fatal(err)
				}
				if err := testApplicationAuthorizeAbility(app, authKey, authOptions, policies, "reports.view"); err != nil {
					t.Fatal(err)
				}
				app.Get("/private/reports", route)
			}
			for _, request := range []struct {
				headers map[string]string
				status  int
			}{
				{nil, 401},
				{map[string]string{"Authorization": "Bearer good", "X-Role": "reader"}, 403},
				{map[string]string{"Authorization": "Bearer good", "X-Role": "admin"}, 200},
			} {
				if response := performRequest(app, "GET", "/private/reports", "", request.headers); response.Code != request.status {
					t.Fatal("pipeline changed after rejected registration", response.Code, request.status)
				}
			}
			if verifyCalls != 3 || policyCalls != 2 || routeCalls != 1 {
				t.Fatal("invalid registration added work or bypassed policy", verifyCalls, policyCalls, routeCalls)
			}
		})
	}
}
