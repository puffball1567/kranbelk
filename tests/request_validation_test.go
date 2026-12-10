package kranbelk

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

type requestInput struct {
	Name string `json:"name" form:"name" uri:"name"`
}

func requestIssues(_ *Context, input requestInput) ([]validationIssue, error) {
	if strings.TrimSpace(input.Name) == "" {
		return []validationIssue{{Field: "name", Code: "required", Message: "name is required"}}, nil
	}
	return nil, nil
}

func TestValidatedJSONRequestControlsHandlerAndBinding(t *testing.T) {
	app := NewApplication()
	called := 0
	handler, err := testValidatedJSONRequest(
		func() requestInput { return requestInput{} }, requestIssues,
		func(ctx *Context, input requestInput) error {
			called++
			ctx.Text(201, input.Name)
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	app.PostResult("/register", handler)
	for _, tc := range []struct {
		body string
		code int
		part string
	}{
		{`{`, 400, "invalid_json"},
		{`{"name":"Alice","unknown":true}`, 400, "invalid_json"},
		{`{}`, 422, "required"},
		{`{"name":"Alice"}`, 201, "Alice"},
		{`{}`, 422, "required"},
	} {
		response := performRequest(app, "POST", "/register", tc.body, map[string]string{"Content-Type": "application/json"})
		if response.Code != tc.code || !strings.Contains(response.Body.String(), tc.part) {
			t.Fatalf("body %q: status=%d response=%q", tc.body, response.Code, response.Body.String())
		}
	}
	if called != 1 {
		t.Fatalf("controller ran %d times, want once for valid input", called)
	}
}

func TestValidatedQueryAndFormRequest(t *testing.T) {
	app := NewApplication()
	query, err := testValidatedQueryRequest(
		func() requestInput { return requestInput{} }, requestIssues,
		func(ctx *Context, input requestInput) error { ctx.Text(200, input.Name); return nil })
	if err != nil {
		t.Fatal(err)
	}
	app.GetResult("/search", query)
	if response := performRequest(app, "GET", "/search", "", nil); response.Code != 422 {
		t.Fatalf("invalid query status=%d", response.Code)
	}
	if response := performRequest(app, "GET", "/search?name=Alice", "", nil); response.Code != 200 || response.Body.String() != "Alice" {
		t.Fatalf("valid query status=%d body=%q", response.Code, response.Body.String())
	}
	uri, err := testValidatedURIRequest(
		func() requestInput { return requestInput{} },
		func(_ *Context, input requestInput) ([]validationIssue, error) {
			if input.Name == "0" {
				return []validationIssue{{Field: "name", Code: "invalid", Message: "invalid name"}}, nil
			}
			return nil, nil
		},
		func(ctx *Context, input requestInput) error { ctx.Text(200, input.Name); return nil })
	if err != nil {
		t.Fatal(err)
	}
	app.GetResult("/items/:name", uri)
	if response := performRequest(app, "GET", "/items/0", "", nil); response.Code != 422 {
		t.Fatalf("invalid URI status=%d", response.Code)
	}
	if response := performRequest(app, "GET", "/items/Alice", "", nil); response.Code != 200 || response.Body.String() != "Alice" {
		t.Fatalf("valid URI status=%d body=%q", response.Code, response.Body.String())
	}

	formCalls := 0
	form, err := testValidatedFormRequest(
		func() requestInput { return requestInput{} }, requestIssues,
		func(ctx *Context, input requestInput, issues []validationIssue) error {
			if input.Name != "" || len(issues) != 1 {
				t.Error("invalid form callback lost input or issues")
			}
			ctx.Redirect(http.StatusSeeOther, "/new")
			return nil
		},
		func(ctx *Context, input requestInput) error {
			formCalls++
			ctx.Text(201, input.Name)
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	app.PostResult("/draft", form)
	headers := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	invalid := performRequest(app, "POST", "/draft", "name=", headers)
	if invalid.Code != 303 || invalid.Header().Get("Location") != "/new" {
		t.Fatalf("form failure status=%d location=%q", invalid.Code, invalid.Header().Get("Location"))
	}
	valid := performRequest(app, "POST", "/draft", "name=Saved", headers)
	if valid.Code != 201 || valid.Body.String() != "Saved" || formCalls != 1 {
		t.Fatalf("form success status=%d body=%q calls=%d", valid.Code, valid.Body.String(), formCalls)
	}
}

func TestValidatedRequestOperationalFailures(t *testing.T) {
	if _, err := testValidatedJSONRequest[requestInput, validationIssue](nil, requestIssues,
		func(*Context, requestInput) error { return nil }); err == nil {
		t.Fatal("nil input factory accepted")
	}
	if _, err := testValidatedQueryRequest[requestInput, validationIssue](func() requestInput { return requestInput{} }, nil,
		func(*Context, requestInput) error { return nil }); err == nil {
		t.Fatal("nil rules accepted")
	}
	if _, err := testValidatedFormRequest[requestInput, validationIssue](func() requestInput { return requestInput{} }, requestIssues, nil,
		func(*Context, requestInput) error { return nil }); err == nil {
		t.Fatal("nil invalid callback accepted")
	}
	app := NewApplication()
	backend := errors.New("private backend detail")
	handler, err := testValidatedJSONRequest(
		func() requestInput { return requestInput{} },
		func(*Context, requestInput) ([]validationIssue, error) { return nil, backend },
		func(*Context, requestInput) error { t.Error("backend failure reached controller"); return nil })
	if err != nil {
		t.Fatal(err)
	}
	app.PostResult("/backend", handler)
	response := performRequest(app, "POST", "/backend", `{}`, map[string]string{"Content-Type": "application/json"})
	if response.Code != 500 || strings.Contains(response.Body.String(), backend.Error()) {
		t.Fatalf("backend failure status=%d body=%q", response.Code, response.Body.String())
	}

	missingResponse, err := testValidatedFormRequest(
		func() requestInput { return requestInput{} }, requestIssues,
		func(*Context, requestInput, []validationIssue) error { return nil },
		func(*Context, requestInput) error { t.Error("invalid form reached controller"); return nil })
	if err != nil {
		t.Fatal(err)
	}
	app.PostResult("/missing-response", missingResponse)
	response = performRequest(app, "POST", "/missing-response", "name=", map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if response.Code != 500 {
		t.Fatalf("missing failure response status=%d", response.Code)
	}

	app = NewApplication()
	app.Use(func(ctx *Context) {
		canceled, cancel := context.WithCancel(ctx.RequestContext())
		cancel()
		ctx.Native().Request = ctx.Native().Request.WithContext(canceled)
		ctx.Next()
	})
	canceledHandler, err := testValidatedJSONRequest(
		func() requestInput { t.Error("canceled request reached factory"); return requestInput{} }, requestIssues,
		func(*Context, requestInput) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	app.PostResult("/canceled", canceledHandler)
	response = performRequest(app, "POST", "/canceled", `{}`, map[string]string{"Content-Type": "application/json"})
	if response.Code == 200 {
		t.Fatalf("canceled request succeeded: %q", response.Body.String())
	}
}

func TestValidatedRequestCallbackBoundaries(t *testing.T) {
	issues := func(*Context, requestInput) ([]validationIssue, error) {
		return []validationIssue{{Field: "name", Code: "required"}}, nil
	}
	for _, tc := range []struct {
		name    string
		bind    func(*Context, *requestInput) error
		invalid func(*Context, requestInput, []validationIssue) error
		status  int
		body    string
	}{
		{"canceled bind", func(*Context, *requestInput) error { return context.Canceled },
			func(*Context, requestInput, []validationIssue) error { return nil }, 500, "internal_server_error"},
		{"committed bind failure", func(ctx *Context, _ *requestInput) error {
			ctx.Text(202, "already sent")
			return errors.New("late bind error")
		},
			func(*Context, requestInput, []validationIssue) error { return nil }, 202, "already sent"},
		{"status-only invalid", func(*Context, *requestInput) error { return nil },
			func(ctx *Context, _ requestInput, _ []validationIssue) error { ctx.Status(409); return nil }, 409, ""},
		{"invalid callback error", func(*Context, *requestInput) error { return nil },
			func(*Context, requestInput, []validationIssue) error { return errors.New("private callback failure") }, 500, "internal_server_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := NewApplication()
			handler, err := testValidatedRequest(
				func() requestInput { return requestInput{} }, tc.bind, issues, tc.invalid,
				func(*Context, requestInput) error { t.Error("invalid request reached business handler"); return nil }, "invalid_form")
			if err != nil {
				t.Fatal(err)
			}
			app.PostResult("/input", handler)
			response := performRequest(app, "POST", "/input", "", nil)
			if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.body) {
				t.Fatalf("status=%d body=%q", response.Code, response.Body.String())
			}
			if strings.Contains(response.Body.String(), "private callback failure") || strings.Contains(response.Body.String(), "late bind error") {
				t.Fatalf("private detail leaked: %q", response.Body.String())
			}
		})
	}
	app := NewApplication()
	nilFactory, err := testValidatedRequest[*requestInput, validationIssue](
		func() *requestInput { return nil },
		func(*Context, **requestInput) error { t.Error("nil DTO reached binding"); return nil },
		func(*Context, *requestInput) ([]validationIssue, error) { return nil, nil },
		func(*Context, *requestInput, []validationIssue) error { return nil },
		func(*Context, *requestInput) error { return nil }, "invalid_json")
	if err != nil {
		t.Fatal(err)
	}
	app.PostResult("/nil", nilFactory)
	if response := performRequest(app, "POST", "/nil", "", nil); response.Code != 500 {
		t.Fatalf("nil DTO status=%d", response.Code)
	}
}

func TestValidatedRequestCancellationBetweenStages(t *testing.T) {
	for _, stage := range []string{"binding", "rules"} {
		t.Run(stage, func(t *testing.T) {
			app := NewApplication()
			binder := func(ctx *Context, _ *requestInput) error {
				if stage == "binding" {
					canceled, cancel := context.WithCancel(ctx.RequestContext())
					cancel()
					ctx.Native().Request = ctx.Native().Request.WithContext(canceled)
				}
				return nil
			}
			rules := func(ctx *Context, _ requestInput) ([]validationIssue, error) {
				if stage == "rules" {
					canceled, cancel := context.WithCancel(ctx.RequestContext())
					cancel()
					ctx.Native().Request = ctx.Native().Request.WithContext(canceled)
				}
				return nil, nil
			}
			handler, err := testValidatedRequest(
				func() requestInput { return requestInput{} }, binder, rules,
				func(*Context, requestInput, []validationIssue) error { return nil },
				func(*Context, requestInput) error { t.Error("canceled request reached business handler"); return nil }, "invalid_form")
			if err != nil {
				t.Fatal(err)
			}
			app.PostResult("/canceled", handler)
			response := performRequest(app, "POST", "/canceled", "", nil)
			if response.Code == 200 {
				t.Fatalf("canceled %s stage succeeded", stage)
			}
		})
	}
}
