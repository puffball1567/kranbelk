package kranbelk

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin/binding"
)

type strictInput struct {
	Name    string `json:"name" binding:"required"`
	Count   int    `json:"count"`
	Profile struct {
		Email string `json:"email"`
	} `json:"profile"`
}

func TestStrictJSONBindingMatrix(t *testing.T) {
	app := NewApplication()
	app.Post("/strict", func(ctx *Context) {
		var input strictInput
		if err := testBindJSONStrict(ctx, &input); err != nil {
			ctx.Text(400, "invalid_json")
			return
		}
		ContextJson(ctx, 201, input)
	})
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"valid", `{"name":"Alice","count":2}`, 201},
		{"nested", `{"name":"Alice","profile":{"email":"a@example.com"}}`, 201},
		{"unicode", `{"name":"金木犀"}`, 201},
		{"surrounding whitespace", " \n {\"name\":\"Alice\"} \t \r\n", 201},
		{"case insensitive", `{"Name":"Alice"}`, 201},
		{"duplicate standard Go behavior", `{"name":"First","name":"Last"}`, 201},
		{"unknown", `{"name":"Alice","admin":true}`, 400},
		{"nested unknown", `{"name":"Alice","profile":{"admin":true}}`, 400},
		{"missing required", `{"count":2}`, 400},
		{"empty required", `{"name":""}`, 400},
		{"wrong type", `{"name":"Alice","count":"many"}`, 400},
		{"overflow", `{"name":"Alice","count":999999999999999999999999}`, 400},
		{"truncated", `{"name":`, 400},
		{"empty", "", 400},
		{"whitespace", " \t\n", 400},
		{"null required", "null", 400},
		{"array", "[]", 400},
		{"number", "1", 400},
		{"second object", `{"name":"Alice"}{}`, 400},
		{"second null", `{"name":"Alice"} null`, 400},
		{"second array", `{"name":"Alice"} []`, 400},
		{"second number", `{"name":"Alice"} 7`, 400},
		{"trailing garbage", `{"name":"Alice"} INVALID`, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := performRequest(app, "POST", "/strict", tc.body, map[string]string{"Content-Type": "application/json; charset=utf-8"})
			if response.Code != tc.status {
				t.Fatalf("status = %d, body=%q", response.Code, response.Body.String())
			}
			if tc.status == 400 && response.Body.String() != "invalid_json" {
				t.Fatalf("failure leaked parser details: %q", response.Body.String())
			}
		})
	}
}

func TestStrictJSONNilTargetBodyAndDisabledValidator(t *testing.T) {
	app := NewApplication()
	app.Post("/nil-target", func(ctx *Context) {
		if err := testBindJSONStrict[strictInput](ctx, nil); err == nil {
			t.Error("nil target accepted")
		}
		body, err := io.ReadAll(ctx.Native().Request.Body)
		if err != nil || string(body) != `{"name":"Alice"}` {
			t.Errorf("nil target consumed body: %q %v", body, err)
		}
		ctx.Status(204)
	})
	if response := performRequest(app, "POST", "/nil-target", `{"name":"Alice"}`, nil); response.Code != 204 {
		t.Fatal(response.Code)
	}
	app.Post("/nil-body", func(ctx *Context) {
		var input strictInput
		if err := testBindJSONStrict(ctx, &input); err != io.EOF {
			t.Errorf("nil body error = %v", err)
		}
		ctx.Status(204)
	})
	request := httptest.NewRequest("POST", "/nil-body", nil)
	request.Body = nil
	response := httptest.NewRecorder()
	app.Native().ServeHTTP(response, request)
	if response.Code != 204 {
		t.Fatal(response.Code)
	}
	previous := binding.Validator
	binding.Validator = nil
	defer func() { binding.Validator = previous }()
	app.Post("/disabled-validator", func(ctx *Context) {
		var input strictInput
		if err := testBindJSONStrict(ctx, &input); err != nil {
			t.Error(err)
		}
		ctx.Status(204)
	})
	if response := performRequest(app, "POST", "/disabled-validator", `{}`, nil); response.Code != 204 {
		t.Fatal(response.Code)
	}
}

func TestStrictJSONBindingDoesNotChangeOrdinaryBinding(t *testing.T) {
	app := NewApplication()
	app.Post("/ordinary", func(ctx *Context) {
		var input strictInput
		if err := testBindJSON(ctx, &input); err != nil {
			t.Error(err)
		}
		ctx.Text(200, input.Name)
	})
	response := performRequest(app, "POST", "/ordinary", `{"name":"Alice","unknown":true} {}`, nil)
	if response.Code != 200 || response.Body.String() != "Alice" {
		t.Fatalf("ordinary binding changed: %d %q", response.Code, response.Body.String())
	}
}

func TestStrictJSONWithBodyLimitStopsBeforeParsing(t *testing.T) {
	app := NewApplication()
	called := false
	if err := app.LimitBody(17); err != nil {
		t.Fatal(err)
	}
	app.Post("/strict", func(ctx *Context) {
		called = true
		var input strictInput
		if err := testBindJSONStrict(ctx, &input); err != nil {
			ctx.Status(400)
			return
		}
		ctx.Status(204)
	})
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"name":"A"}`, 204}, {`{"name":"Alice"}`, 204},
		{`{"name":"Alice"} `, 204}, {`{"name":"Alice"}  `, 413},
	} {
		request := httptest.NewRequest("POST", "/strict", strings.NewReader(tc.body))
		request.ContentLength = -1
		called = false
		response := httptest.NewRecorder()
		app.Native().ServeHTTP(response, request)
		if response.Code != tc.status || called != (tc.status != 413) {
			t.Fatalf("body %q: %d, controller=%v", tc.body, response.Code, called)
		}
	}
}
