package kranbelk

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func performRequest(app *Application, method, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	app.Native().ServeHTTP(recorder, request)
	return recorder
}

func TestRouteMethodMatrix(t *testing.T) {
	tests := []struct {
		name     string
		method   string
		register func(*Application, string, func(*Context)) *Application
	}{
		{"get", http.MethodGet, (*Application).Get},
		{"post", http.MethodPost, (*Application).Post},
		{"put", http.MethodPut, (*Application).Put},
		{"patch", http.MethodPatch, (*Application).Patch},
		{"delete", http.MethodDelete, (*Application).Delete},
		{"head", http.MethodHead, (*Application).Head},
		{"options", http.MethodOptions, (*Application).Options},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app := NewApplication()
			returned := test.register(app, "/resource", func(context *Context) {
				context.SetHeader("X-Method", context.Method())
				context.Status(http.StatusNoContent)
			})
			if returned != app {
				t.Fatal("route registration did not preserve fluent application identity")
			}

			response := performRequest(app, test.method, "/resource", "", nil)
			if response.Code != http.StatusNoContent || response.Header().Get("X-Method") != test.method {
				t.Fatalf("response = (%d, %q), want (204, %q)", response.Code, response.Header().Get("X-Method"), test.method)
			}
		})
	}
}

func TestStaticFilesAndSingleFileMatrix(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nested", "hello.txt"), []byte("Hello, 金木犀!"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "favicon.txt"), []byte("icon"), 0o644); err != nil {
		t.Fatal(err)
	}

	app := NewApplication()
	if app.StaticFiles("/assets", root) != app || app.StaticFile("/favicon.txt", filepath.Join(root, "favicon.txt")) != app {
		t.Fatal("application static methods did not preserve fluent identity")
	}
	group := app.Group("/api")
	if group.StaticFiles("/files", root) != group || group.StaticFile("/manifest.txt", filepath.Join(root, "favicon.txt")) != group {
		t.Fatal("group static methods did not preserve fluent identity")
	}
	app.StaticFile("/missing.txt", filepath.Join(root, "missing.txt"))

	tests := []struct {
		name, method, target, wantBody string
		wantStatus                     int
	}{
		{"application directory", http.MethodGet, "/assets/nested/hello.txt", "Hello, 金木犀!", 200},
		{"group directory", http.MethodGet, "/api/files/nested/hello.txt", "Hello, 金木犀!", 200},
		{"application file", http.MethodGet, "/favicon.txt", "icon", 200},
		{"group file", http.MethodGet, "/api/manifest.txt", "icon", 200},
		{"head directory", http.MethodHead, "/assets/nested/hello.txt", "", 200},
		{"head file", http.MethodHead, "/favicon.txt", "", 200},
		{"missing directory asset", http.MethodGet, "/assets/absent.txt", "", 404},
		{"missing single file", http.MethodGet, "/missing.txt", "", 404},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := performRequest(app, test.method, test.target, "", nil)
			if response.Code != test.wantStatus || (test.wantStatus == 200 && response.Body.String() != test.wantBody) {
				t.Fatalf("response = (%d, %q), want (%d, %q)", response.Code, response.Body.String(), test.wantStatus, test.wantBody)
			}
		})
	}

	listing := performRequest(app, http.MethodGet, "/assets/", "", nil)
	if strings.Contains(listing.Body.String(), "favicon.txt") || strings.Contains(listing.Body.String(), "nested") {
		t.Fatalf("directory contents were listed: %q", listing.Body.String())
	}
}

func TestRoutesReturnsRegisteredRouteMetadata(t *testing.T) {
	app := NewApplication()
	app.Get("/users/:id", func(context *Context) { context.Status(http.StatusNoContent) })
	app.Post("/users", func(context *Context) { context.Status(http.StatusCreated) })

	routes := app.Routes()
	if len(routes) != 2 {
		t.Fatalf("route count = %d, want 2", len(routes))
	}
	want := []struct{ method, path string }{{http.MethodGet, "/users/:id"}, {http.MethodPost, "/users"}}
	for index, expected := range want {
		if routes[index].Method != expected.method || routes[index].Path != expected.path || routes[index].Handler == "" {
			t.Errorf("route[%d] = %#v, want method=%s path=%s and a handler", index, routes[index], expected.method, expected.path)
		}
	}

	copy := app.Routes()
	copy[0].Path = "/changed"
	if app.Routes()[0].Path != "/users/:id" {
		t.Fatal("caller mutation changed application route metadata")
	}
}

func TestGenericHandleAndContextRequestData(t *testing.T) {
	app := NewApplication()
	app.Handle("REPORT", "/reports/:id", func(context *Context) {
		ContextJson(context, http.StatusOK, map[string]string{
			"method":   context.Method(),
			"path":     context.Path(),
			"id":       context.Param("id"),
			"filter":   context.Query("filter"),
			"fallback": context.QueryOr("missing", "all"),
			"agent":    context.Header("User-Agent"),
		})
	})

	response := performRequest(app, "REPORT", "/reports/42?filter=open", "", map[string]string{"User-Agent": "kranbelk-test"})
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"method": "REPORT", "path": "/reports/42", "id": "42",
		"filter": "open", "fallback": "all", "agent": "kranbelk-test",
	}
	for key, value := range want {
		if body[key] != value {
			t.Errorf("body[%q] = %q, want %q", key, body[key], value)
		}
	}
}

func TestRouteGroupsAndMiddlewareOrder(t *testing.T) {
	app := NewApplication()
	var events []string
	if app.Use(func(context *Context) {
		events = append(events, "app-before")
		context.Next()
		events = append(events, "app-after")
	}) != app {
		t.Fatal("Use did not return the application")
	}

	api := app.Group("/api")
	if api.Use(func(context *Context) {
		events = append(events, "group-before")
		context.Next()
		events = append(events, "group-after")
	}) != api {
		t.Fatal("group Use did not return the group")
	}

	v1 := api.Group("/v1")
	if v1.Get("/items/:id", func(context *Context) {
		events = append(events, "handler")
		context.Text(http.StatusOK, "item="+context.Param("id"))
	}) != v1 {
		t.Fatal("group route registration did not preserve group identity")
	}

	response := performRequest(app, http.MethodGet, "/api/v1/items/7", "", nil)
	if response.Code != http.StatusOK || response.Body.String() != "item=7" {
		t.Fatalf("response = (%d, %q)", response.Code, response.Body.String())
	}
	got := strings.Join(events, ",")
	if got != "app-before,group-before,handler,group-after,app-after" {
		t.Fatalf("middleware order = %q", got)
	}
}

func TestRequestStringFlowsThroughMiddlewareAndIsIsolated(t *testing.T) {
	app := NewApplication()
	app.Use(func(context *Context) {
		if user := context.Header("X-User"); user != "" {
			if err := context.SetRequestString("user.id", user); err != nil {
				t.Errorf("set user: %v", err)
			}
		}
	})
	group := app.Group("/api")
	group.Use(func(context *Context) {
		if _, err := context.RequestString("user.id"); err == nil {
			if err := context.SetRequestString("tenant", "west"); err != nil {
				t.Errorf("set tenant: %v", err)
			}
		}
	})
	group.Get("/profile", func(context *Context) {
		user, userError := context.RequestString("user.id")
		tenant, tenantError := context.RequestString("tenant")
		if userError != nil || tenantError != nil {
			context.Status(http.StatusUnauthorized)
			return
		}
		context.Text(http.StatusOK, user+":"+tenant)
	})

	for _, test := range []struct {
		name, user, wantBody string
		wantStatus           int
	}{
		{"first user", "alice", "alice:west", 200},
		{"missing user after previous request", "", "", 401},
		{"unicode second user", "金木犀", "金木犀:west", 200},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := performRequest(app, http.MethodGet, "/api/profile", "", map[string]string{"X-User": test.user})
			if response.Code != test.wantStatus || response.Body.String() != test.wantBody {
				t.Fatalf("response = (%d, %q), want (%d, %q)", response.Code, response.Body.String(), test.wantStatus, test.wantBody)
			}
		})
	}
}

func TestRequestStringInvalidAndEmptyValues(t *testing.T) {
	native, _ := gin.CreateTestContext(httptest.NewRecorder())
	context := NewContext(native)
	for _, name := range []string{"", "  "} {
		if err := context.SetRequestString(name, "value"); err == nil || !strings.Contains(err.Error(), "name must not be empty") {
			t.Fatalf("set empty name error = %v", err)
		}
		if _, err := context.RequestString(name); err == nil || !strings.Contains(err.Error(), "name must not be empty") {
			t.Fatalf("get empty name error = %v", err)
		}
	}
	if _, err := context.RequestString("missing"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing value error = %v", err)
	}
	if err := context.SetRequestString("empty", ""); err != nil {
		t.Fatalf("set empty value: %v", err)
	}
	if value, err := context.RequestString("empty"); err != nil || value != "" {
		t.Fatalf("empty value = %q, error = %v", value, err)
	}
	native.Set("kranbelk.request.wrong-type", 42)
	if _, err := context.RequestString("wrong-type"); err == nil || !strings.Contains(err.Error(), "not a string") {
		t.Fatalf("wrong type error = %v", err)
	}
}

func TestGroupMethodMatrix(t *testing.T) {
	tests := []struct {
		name     string
		method   string
		register func(*RouteGroup, string, func(*Context)) *RouteGroup
	}{
		{"handle", "PROPFIND", func(group *RouteGroup, path string, handler func(*Context)) *RouteGroup {
			return group.Handle("PROPFIND", path, handler)
		}},
		{"get", http.MethodGet, (*RouteGroup).Get},
		{"post", http.MethodPost, (*RouteGroup).Post},
		{"put", http.MethodPut, (*RouteGroup).Put},
		{"patch", http.MethodPatch, (*RouteGroup).Patch},
		{"delete", http.MethodDelete, (*RouteGroup).Delete},
		{"head", http.MethodHead, (*RouteGroup).Head},
		{"options", http.MethodOptions, (*RouteGroup).Options},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app := NewApplication()
			group := app.Group("/group")
			test.register(group, "/route", func(context *Context) { context.Status(http.StatusNoContent) })
			response := performRequest(app, test.method, "/group/route", "", nil)
			if response.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want 204", response.Code)
			}
		})
	}
}

func TestAbortStopsRemainingHandlers(t *testing.T) {
	app := NewApplication()
	called := false
	app.Use(func(context *Context) {
		context.AbortWithStatus(http.StatusUnauthorized)
		if !context.IsAborted() {
			t.Error("context should report aborted")
		}
	})
	app.Get("/private", func(context *Context) { called = true })

	response := performRequest(app, http.MethodGet, "/private", "", nil)
	if response.Code != http.StatusUnauthorized || called {
		t.Fatalf("status = %d, handler called = %v", response.Code, called)
	}
}

func TestAbortWithoutStatus(t *testing.T) {
	app := NewApplication()
	app.Use(func(context *Context) {
		context.Abort()
		context.Status(http.StatusForbidden)
	})
	app.Get("/private", func(context *Context) { t.Error("aborted handler was called") })
	response := performRequest(app, http.MethodGet, "/private", "", nil)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", response.Code)
	}
}

func TestNotFoundAndMethodNotAllowed(t *testing.T) {
	app := NewApplication()
	app.NotFound(func(context *Context) {
		ContextJson(context, http.StatusNotFound, map[string]string{"error": "missing"})
	})
	app.MethodNotAllowed(func(context *Context) {
		ContextJson(context, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
	})
	app.Get("/known", func(context *Context) { context.Status(http.StatusNoContent) })

	missing := performRequest(app, http.MethodGet, "/missing", "", nil)
	if missing.Code != http.StatusNotFound || !strings.Contains(missing.Body.String(), `"error":"missing"`) {
		t.Fatalf("not found response = (%d, %q)", missing.Code, missing.Body.String())
	}
	wrongMethod := performRequest(app, http.MethodPost, "/known", "", nil)
	if wrongMethod.Code != http.StatusMethodNotAllowed || !strings.Contains(wrongMethod.Body.String(), `"error":"method"`) {
		t.Fatalf("method response = (%d, %q)", wrongMethod.Code, wrongMethod.Body.String())
	}
}

func TestBindingMatrix(t *testing.T) {
	type input struct {
		Name  string `json:"name" binding:"required"`
		Count int    `json:"count"`
	}
	app := NewApplication()
	app.Post("/bind", func(context *Context) {
		var value input
		if err := testBindJSON(context, &value); err != nil {
			ContextJson(context, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		ContextJson(context, http.StatusCreated, value)
	})

	tests := []struct {
		name        string
		body        string
		contentType string
		wantStatus  int
		wantBody    string
	}{
		{"valid", `{"name":"Kinmokusei","count":2}`, "application/json", 201, `"name":"Kinmokusei"`},
		{"unicode", `{"name":"金木犀","count":0}`, "application/json; charset=utf-8", 201, `"name":"金木犀"`},
		{"malformed", `{"name":`, "application/json", 400, `"error":"invalid"`},
		{"missing required", `{"count":1}`, "application/json", 400, `"error":"invalid"`},
		{"wrong type", `{"name":"ok","count":"many"}`, "application/json", 400, `"error":"invalid"`},
		{"empty", "", "application/json", 400, `"error":"invalid"`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := performRequest(app, http.MethodPost, "/bind", test.body, map[string]string{"Content-Type": test.contentType})
			if response.Code != test.wantStatus || !strings.Contains(response.Body.String(), test.wantBody) {
				t.Fatalf("response = (%d, %q), want status %d containing %q", response.Code, response.Body.String(), test.wantStatus, test.wantBody)
			}
		})
	}
}

func TestQueryBindingMatrix(t *testing.T) {
	type input struct {
		Name  string `form:"name" binding:"required"`
		Count int    `form:"count"`
	}
	app := NewApplication()
	app.Get("/search", func(context *Context) {
		var value input
		if err := testBindQuery(context, &value); err != nil {
			context.Status(http.StatusBadRequest)
			return
		}
		ContextJson(context, http.StatusOK, value)
	})
	tests := []struct {
		name, target, wantBody string
		wantStatus             int
	}{
		{"valid", "/search?name=Kinmokusei&count=2", `"Count":2`, 200},
		{"unicode", "/search?name=%E9%87%91%E6%9C%A8%E7%8A%80", `"Name":"金木犀"`, 200},
		{"repeated key", "/search?name=first&name=second", `"Name":"first"`, 200},
		{"missing required", "/search?count=2", "", 400},
		{"invalid number", "/search?name=ok&count=invalid", "", 400},
		{"empty", "/search", "", 400},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := performRequest(app, http.MethodGet, test.target, "", nil)
			if response.Code != test.wantStatus || !strings.Contains(response.Body.String(), test.wantBody) {
				t.Fatalf("response = (%d, %q), want status %d containing %q", response.Code, response.Body.String(), test.wantStatus, test.wantBody)
			}
		})
	}
}

func TestURIBindingMatrix(t *testing.T) {
	type input struct {
		ID int `uri:"id" binding:"required"`
	}
	app := NewApplication()
	app.Get("/items/:id", func(context *Context) {
		var value input
		if err := testBindURI(context, &value); err != nil {
			context.Status(http.StatusBadRequest)
			return
		}
		ContextJson(context, http.StatusOK, value)
	})
	tests := []struct {
		name, target, wantBody string
		wantStatus             int
	}{
		{"valid", "/items/42", `"ID":42`, 200},
		{"zero is missing required value", "/items/0", "", 400},
		{"invalid number", "/items/nope", "", 400},
		{"missing path segment", "/items/", "", 404},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := performRequest(app, http.MethodGet, test.target, "", nil)
			if response.Code != test.wantStatus || !strings.Contains(response.Body.String(), test.wantBody) {
				t.Fatalf("response = (%d, %q), want status %d containing %q", response.Code, response.Body.String(), test.wantStatus, test.wantBody)
			}
		})
	}
}

func TestFormBindingMatrix(t *testing.T) {
	type input struct {
		Name  string `form:"name" binding:"required"`
		Count int    `form:"count"`
	}
	app := NewApplication()
	app.Post("/forms", func(context *Context) {
		var value input
		if err := testBindForm(context, &value); err != nil {
			context.Status(http.StatusBadRequest)
			return
		}
		ContextJson(context, http.StatusCreated, value)
	})
	tests := []struct {
		name, body, wantBody string
		wantStatus           int
	}{
		{"valid", "name=Kinmokusei&count=2", `"Count":2`, 201},
		{"unicode", "name=%E9%87%91%E6%9C%A8%E7%8A%80", `"Name":"金木犀"`, 201},
		{"missing required", "count=2", "", 400},
		{"invalid number", "name=ok&count=invalid", "", 400},
		{"empty", "", "", 400},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := performRequest(app, http.MethodPost, "/forms", test.body, map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
			if response.Code != test.wantStatus || !strings.Contains(response.Body.String(), test.wantBody) {
				t.Fatalf("response = (%d, %q), want status %d containing %q", response.Code, response.Body.String(), test.wantStatus, test.wantBody)
			}
		})
	}
}

func TestBindingRejectsNilTarget(t *testing.T) {
	type input struct{ Name string }
	tests := []struct {
		name string
		bind func(*Context, *input) error
	}{
		{"json", testBindJSON[input]},
		{"query", testBindQuery[input]},
		{"uri", testBindURI[input]},
		{"form", testBindForm[input]},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app := NewApplication()
			app.Post("/nil/:id", func(context *Context) {
				if err := test.bind(context, nil); err == nil || err.Error() != "binding target must not be nil" {
					t.Errorf("nil target error = %v", err)
				}
				context.Status(http.StatusNoContent)
			})
			response := performRequest(app, http.MethodPost, "/nil/1", "", nil)
			if response.Code != http.StatusNoContent {
				t.Fatalf("status = %d", response.Code)
			}
		})
	}
}

func TestTextDoesNotInterpretFormatMarkers(t *testing.T) {
	app := NewApplication()
	app.Get("/text", func(context *Context) { context.Text(http.StatusOK, "100% ready: %s") })
	response := performRequest(app, http.MethodGet, "/text", "", nil)
	if response.Body.String() != "100% ready: %s" {
		t.Fatalf("body = %q", response.Body.String())
	}
}

func TestRedirectAndCookies(t *testing.T) {
	app := NewApplication()
	app.Get("/cookie", func(context *Context) {
		context.SetCookie("session", "abc", 60, "/", "", true, true)
		value, err := context.Cookie("incoming")
		if err != nil {
			ContextJson(context, http.StatusBadRequest, map[string]string{"error": "cookie"})
			return
		}
		context.Redirect(http.StatusTemporaryRedirect, "/next?from="+value)
	})

	response := performRequest(app, http.MethodGet, "/cookie", "", map[string]string{"Cookie": "incoming=source"})
	if response.Code != http.StatusTemporaryRedirect || response.Header().Get("Location") != "/next?from=source" {
		t.Fatalf("redirect = (%d, %q)", response.Code, response.Header().Get("Location"))
	}
	setCookie := response.Header().Get("Set-Cookie")
	if !strings.Contains(setCookie, "session=abc") || !strings.Contains(setCookie, "HttpOnly") || !strings.Contains(setCookie, "Secure") {
		t.Fatalf("Set-Cookie = %q", setCookie)
	}

	missing := performRequest(app, http.MethodGet, "/cookie", "", nil)
	if missing.Code != http.StatusBadRequest || !strings.Contains(missing.Body.String(), `"error":"cookie"`) {
		t.Fatalf("missing-cookie response = (%d, %q)", missing.Code, missing.Body.String())
	}
}

func TestNativeEscapeHatches(t *testing.T) {
	app := NewApplication()
	app.Native().GET("/native", func(context *gin.Context) {
		wrapped := NewContext(context)
		if wrapped.Native() != context {
			t.Error("context native escape hatch changed the pointer")
		}
		if wrapped.ClientIP() == "" {
			t.Error("client IP should not be empty")
		}
		wrapped.Status(http.StatusAccepted)
	})
	response := performRequest(app, http.MethodGet, "/native", "", nil)
	if response.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", response.Code)
	}
}

func TestRecoveryConvertsPanicToInternalServerError(t *testing.T) {
	app := NewApplication()
	app.Get("/panic", func(context *Context) { panic("boom") })
	response := performRequest(app, http.MethodGet, "/panic", "", nil)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", response.Code)
	}
}

func TestRunReturnsListenError(t *testing.T) {
	app := NewApplication()
	if err := app.Run("127.0.0.1:-1"); err == nil {
		t.Fatal("Run accepted an invalid port")
	}
}

func TestCreateApplicationAndDefaultResponses(t *testing.T) {
	app := createApplication()
	if app == nil || app.Native() == nil {
		t.Fatal("createApplication returned nil")
	}
	response := performRequest(app, http.MethodGet, "/missing", "", nil)
	if response.Code != http.StatusNotFound {
		t.Fatalf("default missing route status = %d", response.Code)
	}
}

func TestCookieReturnsUnderlyingError(t *testing.T) {
	app := NewApplication()
	var got error
	app.Get("/", func(context *Context) {
		_, got = context.Cookie("missing")
		context.Status(http.StatusNoContent)
	})
	performRequest(app, http.MethodGet, "/", "", nil)
	if !errors.Is(got, http.ErrNoCookie) {
		t.Fatalf("Cookie error = %v, want http.ErrNoCookie", got)
	}
}

func TestClientGetResponseAndMissingRoute(t *testing.T) {
	app := NewApplication()
	app.Get("/users/:id", func(context *Context) {
		context.SetHeader("X-User", context.Param("id"))
		context.Text(http.StatusOK, "hello "+context.Param("id"))
	})
	client := app.TestClient()
	response, err := client.Get("/users/42")
	if err != nil || response.Status() != http.StatusOK || response.Body() != "hello 42" || response.Header("x-user") != "42" {
		t.Fatalf("response = %#v, error = %v", response, err)
	}
	missing, err := client.Get("/missing")
	if err != nil || missing.Status() != http.StatusNotFound {
		t.Fatalf("missing response = %#v, error = %v", missing, err)
	}
	if response.Header("X-User") != "42" {
		t.Fatal("later request changed earlier response headers")
	}
}

func TestClientCookieLifecycleAndIsolation(t *testing.T) {
	app := NewApplication()
	app.Get("/login", func(context *Context) {
		context.SetCookie("session", "alice", 3600, "/account", "", false, true)
		context.Status(http.StatusNoContent)
	})
	app.Get("/logout", func(context *Context) {
		context.SetCookie("session", "", -1, "/account", "", false, true)
		context.Status(http.StatusNoContent)
	})
	app.Get("/secure-login", func(context *Context) {
		context.SetCookie("session", "secure", 3600, "/account", "", true, true)
		context.Status(http.StatusNoContent)
	})
	showSession := func(context *Context) {
		value, err := context.Cookie("session")
		if err != nil {
			context.Status(http.StatusUnauthorized)
			return
		}
		context.Text(http.StatusOK, value)
	}
	app.Get("/account/profile", showSession)
	app.Get("/outside", showSession)

	client := app.TestClient()
	checks := []struct {
		name, target, cookieHeader, wantBody string
		wantStatus                         int
	}{
		{"before login", "/account/profile", "", "", 401},
		{"login", "/login", "", "", 204},
		{"cookie replay", "/account/profile", "", "alice", 200},
		{"path restriction", "/outside", "", "", 401},
		{"explicit cookie overrides jar", "/account/profile", "session=manual", "manual", 200},
		{"override did not replace jar", "/account/profile", "", "alice", 200},
		{"logout", "/logout", "", "", 204},
		{"after logout", "/account/profile", "", "", 401},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			var headers map[string]string
			if check.cookieHeader != "" {
				headers = map[string]string{"Cookie": check.cookieHeader}
			}
			response, err := client.Request(http.MethodGet, check.target, "", headers)
			if err != nil || response.Status() != check.wantStatus || response.Body() != check.wantBody {
				t.Fatalf("response = %#v, error = %v, want (%d, %q)", response, err, check.wantStatus, check.wantBody)
			}
			if check.name == "cookie replay" {
				isolated, isolatedError := app.TestClient().Get("/account/profile")
				if isolatedError != nil || isolated.Status() != http.StatusUnauthorized {
					t.Fatalf("fresh client inherited cookie: %#v, error = %v", isolated, isolatedError)
				}
				emptyHeader, emptyError := client.Request(http.MethodGet, "/account/profile", "", map[string]string{"Cookie": ""})
				if emptyError != nil || emptyHeader.Status() != http.StatusUnauthorized {
					t.Fatalf("explicit empty Cookie header did not suppress jar: %#v, error = %v", emptyHeader, emptyError)
				}
			}
		})
	}
	secureClient := app.TestClient()
	if _, err := secureClient.Get("/secure-login"); err != nil {
		t.Fatal(err)
	}
	secure, err := secureClient.Get("/account/profile")
	if err != nil || secure.Status() != http.StatusUnauthorized {
		t.Fatalf("HTTP client sent Secure cookie: %#v, error = %v", secure, err)
	}
}

func TestClientJSONAndCustomRequest(t *testing.T) {
	type payload struct {
		Name string `json:"name" binding:"required"`
	}
	app := NewApplication()
	app.Post("/items", func(context *Context) {
		var input payload
		if err := testBindJSON(context, &input); err != nil {
			context.Text(http.StatusBadRequest, "bad json")
			return
		}
		context.SetHeader("X-Created", input.Name)
		ContextJson(context, http.StatusCreated, input)
	})
	app.Handle("PATCH", "/items/1", func(context *Context) {
		context.Text(http.StatusAccepted, context.Header("X-Token"))
	})
	client := app.TestClient()
	created, err := client.PostJSON("/items", `{"name":"金木犀"}`)
	if err != nil || created.Status() != http.StatusCreated || created.Header("X-Created") != "金木犀" || !strings.Contains(created.Body(), `"name":"金木犀"`) {
		t.Fatalf("created = %#v, error = %v", created, err)
	}
	invalid, err := client.PostJSON("/items", `{"name":`)
	if err != nil || invalid.Status() != http.StatusBadRequest || invalid.Body() != "bad json" {
		t.Fatalf("invalid = %#v, error = %v", invalid, err)
	}
	patched, err := client.Request("PATCH", "/items/1", "body", map[string]string{"X-Token": "secret"})
	if err != nil || patched.Status() != http.StatusAccepted || patched.Body() != "secret" {
		t.Fatalf("patched = %#v, error = %v", patched, err)
	}
}

func TestClientRejectsInvalidRequests(t *testing.T) {
	app := NewApplication()
	client := app.TestClient()
	for _, tc := range []struct {
		name, method, target, want string
	}{
		{"empty method", "", "/", "method must not be empty"},
		{"blank method", " ", "/", "method must not be empty"},
		{"relative target", "GET", "relative", "absolute path"},
		{"external URL", "GET", "http://example.com/", "absolute path"},
		{"scheme-relative URL", "GET", "//example.com/", "absolute path"},
		{"bad method token", "BAD METHOD", "/", "invalid method"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response, err := client.Request(tc.method, tc.target, "", nil)
			if response != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("response = %#v, error = %v, want %q", response, err, tc.want)
			}
		})
	}
}

func TestClientRejectsNilApplication(t *testing.T) {
	response, err := NewTestClient(nil).Get("/")
	if response != nil || err == nil || !strings.Contains(err.Error(), "requires an application") {
		t.Fatalf("response = %#v, error = %v", response, err)
	}
}

func TestClientObservesRecoveredPanic(t *testing.T) {
	app := NewApplication()
	app.Get("/panic", func(*Context) { panic("boom") })
	response, err := app.TestClient().Get("/panic")
	if err != nil || response.Status() != http.StatusInternalServerError {
		t.Fatalf("response = %#v, error = %v", response, err)
	}
}
