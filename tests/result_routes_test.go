package kranbelk

import (
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestResultMiddlewareScopeOutcomeAndErrorHandlerMatrix(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		for _, custom := range []bool{false, true} {
			for _, outcome := range []string{"success", "internal", "validation"} {
				name := "application/" + outcome
				if grouped {
					name = "group/" + outcome
				}
				if custom {
					name += "/custom"
				}
				t.Run(name, func(t *testing.T) {
					app := NewApplication()
					calls, errorCalls := []string{}, 0
					if custom {
						app.OnError(func(ctx *Context, err error) {
							errorCalls++
							ctx.Text(401, "unauthorized")
						})
					}
					middleware := func(ctx *Context) error {
						calls = append(calls, "middleware")
						switch outcome {
						case "internal":
							return errors.New("private auth service failure")
						case "validation":
							return ContextValidate(ctx, []validationIssue{{"token", "required", "Token is required"}})
						}
						return ctx.SetRequestString("actor", "alice")
					}
					handler := func(ctx *Context) error {
						calls = append(calls, "handler")
						actor, err := ctx.RequestString("actor")
						if err != nil {
							return err
						}
						ctx.Text(200, actor)
						return nil
					}
					path := "/private"
					if grouped {
						group := app.Group("/api")
						if group.UseResult(middleware) != group {
							t.Fatal("UseResult did not preserve group identity")
						}
						group.GetResult(path, handler)
						path = "/api" + path
						app.Get("/outside", func(ctx *Context) { ctx.Status(204) })
					} else {
						if app.UseResult(middleware) != app {
							t.Fatal("UseResult did not preserve application identity")
						}
						app.GetResult(path, handler)
					}
					response := performRequest(app, "GET", path, "", nil)
					wantCalls, wantStatus, wantErrors := []string{"middleware"}, 500, 0
					if outcome == "success" {
						wantCalls = append(wantCalls, "handler")
						wantStatus = 200
					}
					if outcome == "validation" {
						wantStatus = 422
					}
					if outcome == "internal" && custom {
						wantStatus = 401
						wantErrors = 1
					}
					if response.Code != wantStatus || !reflect.DeepEqual(calls, wantCalls) || errorCalls != wantErrors || strings.Contains(response.Body.String(), "private auth") {
						t.Fatalf("response = %d %q, calls=%v, errors=%d", response.Code, response.Body.String(), calls, errorCalls)
					}
					if grouped {
						outside := performRequest(app, "GET", "/outside", "", nil)
						if outside.Code != 204 || !reflect.DeepEqual(calls, wantCalls) {
							t.Fatal("group middleware affected outside route")
						}
					}
				})
			}
		}
	}
}

func TestResultMiddlewareNextAndLateErrorOrdering(t *testing.T) {
	app := NewApplication()
	calls := []string{}
	app.UseResult(func(ctx *Context) error {
		calls = append(calls, "application-before")
		ctx.Next()
		calls = append(calls, "application-after")
		return errors.New("late application error")
	})
	group := app.Group("/api")
	group.UseResult(func(ctx *Context) error {
		calls = append(calls, "group-before")
		ctx.Next()
		calls = append(calls, "group-after")
		return nil
	})
	group.GetResult("/resource", func(ctx *Context) error {
		calls = append(calls, "handler")
		ctx.Text(202, "original")
		return nil
	})
	response := performRequest(app, "GET", "/api/resource", "", nil)
	want := []string{"application-before", "group-before", "handler", "group-after", "application-after"}
	if response.Code != 202 || response.Body.String() != "original" || !reflect.DeepEqual(calls, want) {
		t.Fatalf("response = %d %q, calls=%v", response.Code, response.Body.String(), calls)
	}
}

func TestResultRouteMethodAndScopeMatrix(t *testing.T) {
	methods := []struct {
		method string
		app    func(*Application, string, func(*Context) error) *Application
		group  func(*RouteGroup, string, func(*Context) error) *RouteGroup
	}{
		{"GET", (*Application).GetResult, (*RouteGroup).GetResult},
		{"POST", (*Application).PostResult, (*RouteGroup).PostResult},
		{"PUT", (*Application).PutResult, (*RouteGroup).PutResult},
		{"PATCH", (*Application).PatchResult, (*RouteGroup).PatchResult},
		{"DELETE", (*Application).DeleteResult, (*RouteGroup).DeleteResult},
		{"HEAD", (*Application).HeadResult, (*RouteGroup).HeadResult},
		{"OPTIONS", (*Application).OptionsResult, (*RouteGroup).OptionsResult},
		{"REPORT", func(app *Application, path string, handler func(*Context) error) *Application {
			return app.HandleResult("REPORT", path, handler)
		}, func(group *RouteGroup, path string, handler func(*Context) error) *RouteGroup {
			return group.HandleResult("REPORT", path, handler)
		}},
	}
	for _, method := range methods {
		for _, grouped := range []bool{false, true} {
			for _, failure := range []bool{false, true} {
				name := method.method + "/application"
				if grouped {
					name = method.method + "/group"
				}
				if failure {
					name += "/failure"
				} else {
					name += "/success"
				}
				t.Run(name, func(t *testing.T) {
					app := NewApplication()
					handler := func(context *Context) error {
						if failure {
							return errors.New("private database password must not leak")
						}
						context.Status(http.StatusNoContent)
						return nil
					}
					target := "/resource"
					if grouped {
						group := app.Group("/api")
						if method.group(group, target, handler) != group {
							t.Fatal("result route did not preserve group identity")
						}
						target = "/api/resource"
					} else if method.app(app, target, handler) != app {
						t.Fatal("result route did not preserve application identity")
					}
					response := performRequest(app, method.method, target, "", nil)
					wantStatus := http.StatusNoContent
					if failure {
						wantStatus = http.StatusInternalServerError
					}
					if response.Code != wantStatus || strings.Contains(response.Body.String(), "password") {
						t.Fatalf("response = (%d, %q), want status %d without internal details", response.Code, response.Body.String(), wantStatus)
					}
					if failure && !strings.Contains(response.Body.String(), `"error":"internal_server_error"`) {
						t.Fatalf("default error response = %q", response.Body.String())
					}
				})
			}
		}
	}
}

func TestResultRouteCustomErrorHandlerAndReset(t *testing.T) {
	app := NewApplication()
	problem := errors.New("invalid operation")
	var got error
	if app.OnError(func(context *Context, err error) {
		got = err
		context.Text(http.StatusUnprocessableEntity, "invalid")
	}) != app {
		t.Fatal("OnError did not preserve application identity")
	}
	app.GetResult("/result", func(context *Context) error { return problem })
	response := performRequest(app, http.MethodGet, "/result", "", nil)
	if got != problem || response.Code != http.StatusUnprocessableEntity || response.Body.String() != "invalid" {
		t.Fatalf("response = (%d, %q), error = %v", response.Code, response.Body.String(), got)
	}
	app.OnError(nil)
	response = performRequest(app, http.MethodGet, "/result", "", nil)
	if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), "internal_server_error") {
		t.Fatalf("reset default response = (%d, %q)", response.Code, response.Body.String())
	}
}

func TestResultRouteDoesNotRewriteCommittedResponse(t *testing.T) {
	app := NewApplication()
	called := false
	app.OnError(func(context *Context, err error) {
		called = true
		context.Text(http.StatusInternalServerError, "replacement")
	})
	app.GetResult("/committed", func(context *Context) error {
		context.Text(http.StatusAccepted, "already written")
		return errors.New("late failure")
	})
	response := performRequest(app, http.MethodGet, "/committed", "", nil)
	if called || response.Code != http.StatusAccepted || response.Body.String() != "already written" {
		t.Fatalf("committed response = (%d, %q), error handler called = %v", response.Code, response.Body.String(), called)
	}
}

func TestResultRouteAbortsAndOverridesUncommittedStatus(t *testing.T) {
	app := NewApplication()
	aborted := false
	app.Use(func(context *Context) {
		context.Next()
		aborted = context.IsAborted()
	})
	app.GetResult("/error", func(context *Context) error {
		context.Status(http.StatusTeapot)
		return errors.New("failure")
	})
	response := performRequest(app, http.MethodGet, "/error", "", nil)
	if !aborted || response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, aborted = %v", response.Code, aborted)
	}
}

func TestNativeGinErrorsUseApplicationErrorHandler(t *testing.T) {
	app := NewApplication()
	app.Get("/native-error", func(context *Context) {
		context.Native().Error(errors.New("native failure"))
	})
	response := performRequest(app, http.MethodGet, "/native-error", "", nil)
	if response.Code != http.StatusInternalServerError || strings.Contains(response.Body.String(), "native failure") {
		t.Fatalf("native error response = (%d, %q)", response.Code, response.Body.String())
	}
}

func TestResultRouteEmptySuccessDoesNotInvokeErrorHandler(t *testing.T) {
	app := NewApplication()
	app.OnError(func(context *Context, err error) { t.Error("successful route invoked error handler") })
	app.GetResult("/empty", func(context *Context) error { return nil })
	response := performRequest(app, http.MethodGet, "/empty", "", nil)
	if response.Code != http.StatusOK || response.Body.Len() != 0 {
		t.Fatalf("empty success = (%d, %q)", response.Code, response.Body.String())
	}
}

func TestApplicationErrorHandlerReceivesLastNativeError(t *testing.T) {
	app := NewApplication()
	last := errors.New("last error")
	var got error
	app.OnError(func(context *Context, err error) {
		got = err
		context.Status(http.StatusBadRequest)
	})
	app.Get("/native-errors", func(context *Context) {
		context.Native().Error(errors.New("first error"))
		context.Native().Error(last)
	})
	response := performRequest(app, http.MethodGet, "/native-errors", "", nil)
	if got != last || response.Code != http.StatusBadRequest {
		t.Fatalf("error = %v, status = %d", got, response.Code)
	}
}
