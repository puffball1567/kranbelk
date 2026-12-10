package kranbelk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func testIdentityApplication(t *testing.T) *Application {
	t.Helper()
	app := createApplication()
	verify, err := testAuthenticator(authKey)
	if err != nil {
		t.Fatal(err)
	}
	group := app.Group("/private")
	if err := testRouteGroupAuthenticate(group, authKey, authOptions, verify); err != nil {
		t.Fatal(err)
	}
	group.GetResult("/profile", func(c *Context) error {
		user, err := testContextPrincipal(c, authKey)
		if err != nil {
			return err
		}
		c.Text(200, user.Name)
		return nil
	})
	admin := group.Group("/admin")
	if err := testRouteGroupAuthorize(admin, authKey, authOptions, func(_ *Context, u *authUser) (bool, error) { return u.Admin, nil }); err != nil {
		t.Fatal(err)
	}
	admin.Get("/", func(c *Context) { c.Status(204) })
	app.Get("/public", func(c *Context) {
		if _, err := testContextPrincipal(c, authKey); !errors.Is(err, authenticationRequired()) {
			t.Error("test identity bypassed authentication middleware", err)
		}
		c.Status(204)
	})
	app.Get("/cookie", func(c *Context) {
		if cookie, _ := c.Cookie("session"); cookie == "kept" {
			c.Text(200, cookie)
			return
		}
		c.SetHeader("Set-Cookie", "session=kept; Path=/; HttpOnly")
		c.Status(201)
	})
	return app
}

func requireTestIdentityResponse(t *testing.T, client *TestClient, path string, status int, body string) {
	t.Helper()
	response, err := client.Get(path)
	if err != nil || response.Status() != status || (body != "" && response.Body() != body) {
		t.Fatal(path, response, err)
	}
}

func TestClientIdentityIsPerClientAndUsesNormalAuthorization(t *testing.T) {
	app := testIdentityApplication(t)
	alice, bob, guest := app.TestClient(), app.TestClient(), app.TestClient()
	if got, err := testClientActingAs(alice, authKey, &authUser{Name: "Alice"}); err != nil || got != alice {
		t.Fatal(got, err)
	}
	if _, err := testClientActingAs(bob, authKey, &authUser{Name: "Bob", Admin: true}); err != nil {
		t.Fatal(err)
	}
	requireTestIdentityResponse(t, alice, "/private/profile", 200, "Alice")
	requireTestIdentityResponse(t, bob, "/private/profile", 200, "Bob")
	requireTestIdentityResponse(t, guest, "/private/profile", 401, `{"error":"unauthenticated"}`)
	requireTestIdentityResponse(t, alice, "/private/admin/", 403, `{"error":"forbidden"}`)
	requireTestIdentityResponse(t, bob, "/private/admin/", 204, "")
	requireTestIdentityResponse(t, alice, "/public", 204, "")
	requireTestIdentityResponse(t, alice, "/cookie", 201, "")
	if alice.AsGuest() != alice {
		t.Fatal("guest helper did not return client")
	}
	requireTestIdentityResponse(t, alice, "/private/profile", 401, "")
	requireTestIdentityResponse(t, alice, "/cookie", 200, "kept")
	requireTestIdentityResponse(t, bob, "/private/profile", 200, "Bob")
}

func TestClientIdentityCannotOverrideRealVerifierOrNetworkRequests(t *testing.T) {
	app := createApplication()
	if err := testApplicationAuthenticate(app, authKey, authOptions, func(*Context) (*authUser, error) { return nil, authenticationRequired() }); err != nil {
		t.Fatal(err)
	}
	app.Get("/", func(c *Context) { t.Error("real verifier was bypassed"); c.Status(204) })
	client := app.TestClient()
	testClientActingAs(client, authKey, &authUser{Name: "private-principal"})
	requireTestIdentityResponse(t, client, "/", 401, "")
	server := httptest.NewServer(testIdentityApplication(t).Handler())
	defer server.Close()
	request, _ := http.NewRequest("GET", server.URL+"/private/profile", nil)
	request.Header.Set("Authorization", "Bearer private-principal")
	request.Header.Set("Cookie", "user=private-principal")
	request.Header.Set("X-Test-Principal", "private-principal")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != 401 || strings.Contains(string(body), "private-principal") || response.Header.Get("WWW-Authenticate") != authOptions.Challenge {
		t.Fatal(response.StatusCode, string(body), response.Header)
	}
}

func TestClientIdentityValidatesKeysTypesAndNilWithoutChangingSelection(t *testing.T) {
	client := testIdentityApplication(t).TestClient()
	testClientActingAs(client, authKey, &authUser{Name: "Alice"})
	for _, name := range []string{"", " user", "user "} {
		key := PrincipalKey[*authUser]{Name: name}
		if _, err := testClientActingAs(client, key, &authUser{Name: "private-principal"}); err == nil || strings.Contains(err.Error(), "private-principal") {
			t.Fatal(err)
		}
		if _, err := testAuthenticator(key); err == nil {
			t.Fatal("invalid verifier key was accepted")
		}
	}
	if _, err := testClientActingAs[*authUser](client, authKey, nil); err == nil {
		t.Fatal("nil principal was accepted")
	}
	var nilUser *authUser
	if _, err := testClientActingAs[any](client, PrincipalKey[any]{Name: "user"}, nilUser); err == nil {
		t.Fatal("typed nil principal was accepted")
	}
	requireTestIdentityResponse(t, client, "/private/profile", 200, "Alice")
	for _, key := range []PrincipalKey[*authUser]{{Name: "other"}, {Name: "User"}} {
		testClientActingAs(client, key, &authUser{Name: "private-principal"})
		response, err := client.Get("/private/profile")
		if err != nil || response.Status() != 500 || strings.Contains(response.Body(), "private-principal") {
			t.Fatal(response, err)
		}
	}
	testClientActingAs(client, PrincipalKey[int]{Name: "user"}, 0)
	requireTestIdentityResponse(t, client, "/private/profile", 500, "")
	app := createApplication()
	key := PrincipalKey[int]{Name: "number"}
	verify, err := testAuthenticator(key)
	if err != nil {
		t.Fatal(err)
	}
	if err := testApplicationAuthenticate(app, key, authOptions, verify); err != nil {
		t.Fatal(err)
	}
	app.Get("/", func(c *Context) {
		value, err := testContextPrincipal(c, key)
		if err != nil || value != 0 {
			t.Error(value, err)
		}
		c.Status(204)
	})
	zero := app.TestClient()
	testClientActingAs(zero, key, 0)
	requireTestIdentityResponse(t, zero, "/", 204, "")
}

func TestTestAuthenticatorRejectsInvalidCanceledAndExpiredContexts(t *testing.T) {
	verify, _ := testAuthenticator(authKey)
	for _, c := range []*Context{nil, NewContext(nil), NewContext(&gin.Context{})} {
		if _, err := verify(c); err == nil {
			t.Fatal("missing request context was accepted")
		}
	}
	for _, value := range []any{"private-context", ^uint64(0)} {
		ctx := context.WithValue(context.Background(), testAuthenticationContextKey, value)
		request := httptest.NewRequest("GET", "/", nil).WithContext(ctx)
		if _, err := verify(NewContext(&gin.Context{Request: request})); err == nil || strings.Contains(err.Error(), "private-context") {
			t.Fatal(err)
		}
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := verify(NewContext(&gin.Context{Request: httptest.NewRequest("GET", "/", nil).WithContext(canceled)})); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	app := testIdentityApplication(t)
	var retained context.Context
	app.Get("/retain", func(c *Context) { retained = c.RequestContext(); c.Status(204) })
	client := app.TestClient()
	testClientActingAs(client, authKey, &authUser{Name: "private-principal"})
	before := len(authenticationStates)
	requireTestIdentityResponse(t, client, "/retain", 204, "")
	if _, err := verify(NewContext(&gin.Context{Request: httptest.NewRequest("GET", "/", nil).WithContext(retained)})); err == nil {
		t.Fatal("retained test capability survived response")
	}
	if len(authenticationStates) != before {
		t.Fatal("test authentication state leaked")
	}
	if _, err := client.Request("BAD\x00", "/", "", nil); err == nil || len(authenticationStates) != before {
		t.Fatal("invalid request leaked test authentication state", err)
	}
}

func TestTestClientIdentitySnapshotAndConcurrentSelection(t *testing.T) {
	app := createApplication()
	entered, release := make(chan struct{}), make(chan struct{})
	app.Use(func(c *Context) {
		if c.Native().Request.URL.Path == "/blocked" {
			close(entered)
			<-release
		}
		c.Next()
	})
	verify, _ := testAuthenticator(authKey)
	if err := testApplicationAuthenticate(app, authKey, authOptions, verify); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/blocked", "/"} {
		app.GetResult(path, func(c *Context) error {
			u, err := testContextPrincipal(c, authKey)
			if err != nil {
				return err
			}
			c.Text(200, u.Name)
			return nil
		})
	}
	client := app.TestClient()
	testClientActingAs(client, authKey, &authUser{Name: "Alice"})
	done := make(chan error, 1)
	go func() {
		r, err := client.Get("/blocked")
		if err == nil && (r.Status() != 200 || r.Body() != "Alice") {
			err = fmt.Errorf("in-flight identity changed: %v", r)
		}
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not enter middleware")
	}
	client.AsGuest()
	testClientActingAs(client, authKey, &authUser{Name: "Bob"})
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	requireTestIdentityResponse(t, client, "/", 200, "Bob")
	var workers sync.WaitGroup
	for i := 0; i < 32; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			if i%2 == 0 {
				client.AsGuest()
			} else {
				testClientActingAs(client, authKey, &authUser{Name: "Alice"})
			}
			r, err := client.Get("/")
			if err != nil || (r.Status() != 401 && (r.Status() != 200 || (r.Body() != "Alice" && r.Body() != "Bob"))) {
				t.Error(r, err)
			}
		}(i)
	}
	workers.Wait()
}

func TestSelectedIdentityRetainsServiceScopesCSRFBodyLimitsAndPanicCleanup(t *testing.T) {
	app := createApplication()
	container := NewContainer()
	defer container.Close()
	key := ServiceKey[*authUser]{Name: "current-user"}
	if err := testContainerScoped(container, key, nil, func(scope *ServiceResolver) (*authUser, error) {
		return testprincipalFromContext(scope.Context(), authKey)
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.ServiceScopes(container); err != nil {
		t.Fatal(err)
	}
	verify, _ := testAuthenticator(authKey)
	if err := testApplicationAuthenticate(app, authKey, authOptions, verify); err != nil {
		t.Fatal(err)
	}
	token := createCSRFToken()
	if err := app.Csrf(CSRFOptions{HeaderName: "X-CSRF-Token"}, func(c *Context) (string, error) {
		_, err := testContextPrincipal(c, authKey)
		return token, err
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.LimitBody(32); err != nil {
		t.Fatal(err)
	}
	var retained *ServiceResolver
	app.PostResult("/", func(c *Context) error {
		scope, err := c.Services()
		if err != nil {
			return err
		}
		retained = scope
		user, err := testServiceResolverGet(scope, key)
		if err != nil {
			return err
		}
		c.Text(200, user.Name)
		return nil
	})
	app.Get("/panic", func(*Context) { panic("private-principal") })
	client := app.TestClient()
	testClientActingAs(client, authKey, &authUser{Name: "Alice"})
	response, err := client.PostJSON("/", "{}")
	if err != nil || response.Status() != 403 {
		t.Fatal("selected identity skipped CSRF", response, err)
	}
	response, err = client.Request("POST", "/", "{}", map[string]string{"X-CSRF-Token": token})
	if err != nil || response.Status() != 200 || response.Body() != "Alice" {
		t.Fatal("selected identity did not reach request-scoped service", response, err)
	}
	if _, err := testServiceResolverGet(retained, key); err == nil {
		t.Fatal("request service scope survived response")
	}
	response, err = client.Request("POST", "/", strings.Repeat("x", 33), map[string]string{"X-CSRF-Token": token})
	if err != nil || response.Status() != 413 {
		t.Fatal("selected identity skipped body limit", response, err)
	}
	before := len(authenticationStates)
	response, err = client.Get("/panic")
	if err != nil || response.Status() != 500 || strings.Contains(response.Body(), "private-principal") || len(authenticationStates) != before {
		t.Fatal("panic leaked test authentication state", response, err)
	}
}
