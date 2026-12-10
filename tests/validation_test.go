package kranbelk

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"testing"
)

type validationIssue struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func TestValidationScopeHandlerAndIssueMatrix(t *testing.T) {
	cases := []struct {
		name   string
		issues []validationIssue
	}{
		{"nil", nil},
		{"empty", []validationIssue{}},
		{"one", []validationIssue{{"name", "required", "Name is required"}}},
		{"multiple", []validationIssue{{"name", "required", "名前は必須です"}, {"profile.email", "email", "Invalid email"}}},
	}
	for _, grouped := range []bool{false, true} {
		for _, resultRoute := range []bool{false, true} {
			for _, tc := range cases {
				t.Run(fmt.Sprintf("group=%v/result=%v/%s", grouped, resultRoute, tc.name), func(t *testing.T) {
					app := NewApplication()
					customCalls, downstreamCalls := 0, 0
					app.OnError(func(ctx *Context, err error) { customCalls++; ctx.Text(500, "unexpected custom handler") })
					handler := func(ctx *Context) error {
						ctx.Status(http.StatusAccepted) // Uncommitted status must not hide validation failure.
						err := ContextValidate(ctx, tc.issues)
						if len(tc.issues) == 0 {
							if err != nil || ctx.IsAborted() {
								t.Fatalf("valid input = %v, aborted = %v", err, ctx.IsAborted())
							}
							ctx.Status(http.StatusNoContent)
						} else if err == nil || !ctx.IsAborted() {
							t.Fatalf("invalid input = %v, aborted = %v", err, ctx.IsAborted())
						}
						return err
					}
					path := "/input"
					if grouped {
						group := app.Group("/api")
						if resultRoute {
							group.Use(func(ctx *Context) { downstreamCalls++; ctx.Next() })
							group.PostResult(path, handler)
						} else {
							group.Use(func(ctx *Context) { _ = handler(ctx); ctx.Next() })
							group.Post(path, func(ctx *Context) { downstreamCalls++ })
						}
						path = "/api" + path
					} else if resultRoute {
						app.Use(func(ctx *Context) { downstreamCalls++; ctx.Next() })
						app.PostResult(path, handler)
					} else {
						app.Use(func(ctx *Context) { _ = handler(ctx); ctx.Next() })
						app.Post(path, func(ctx *Context) { downstreamCalls++ })
					}
					response := performRequest(app, http.MethodPost, path, "", nil)
					if customCalls != 0 {
						t.Fatalf("custom handler called %d times", customCalls)
					}
					if len(tc.issues) == 0 {
						if response.Code != 204 || response.Body.Len() != 0 || downstreamCalls != 1 {
							t.Fatalf("valid response = %d %q; downstream=%d", response.Code, response.Body.String(), downstreamCalls)
						}
						return
					}
					if !resultRoute && downstreamCalls != 0 {
						t.Fatal("invalid middleware input reached route handler")
					}
					var body struct {
						Error  string            `json:"error"`
						Issues []validationIssue `json:"issues"`
					}
					if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
						t.Fatal(err)
					}
					want, _ := json.Marshal(tc.issues)
					got, _ := json.Marshal(body.Issues)
					if response.Code != 422 || body.Error != "validation_failed" || string(want) != string(got) || !strings.HasPrefix(response.Header().Get("Content-Type"), "application/json") {
						t.Fatalf("invalid response = %d %q", response.Code, response.Body.String())
					}
				})
			}
		}
	}
}

func TestValidationJSONFailureAndCommittedResponse(t *testing.T) {
	for _, committed := range []bool{false, true} {
		for _, unsupported := range []bool{false, true} {
			t.Run(fmt.Sprintf("committed=%v/unsupported=%v", committed, unsupported), func(t *testing.T) {
				app := NewApplication()
				app.PostResult("/input", func(ctx *Context) error {
					if committed {
						ctx.Text(202, "original response")
					}
					if unsupported {
						return ContextValidate(ctx, []chan int{make(chan int)})
					}
					return ContextValidate(ctx, []validationIssue{{"secret", "invalid", "must not overwrite"}})
				})
				response := performRequest(app, "POST", "/input", "", nil)
				if committed {
					if response.Code != 202 || response.Body.String() != "original response" {
						t.Fatalf("overwritten response: %d %q", response.Code, response.Body.String())
					}
				} else if unsupported {
					if response.Code != 500 || response.Body.String() != `{"error":"internal_server_error"}` {
						t.Fatalf("serialization error response = %d %q", response.Code, response.Body.String())
					}
				} else if response.Code != 422 {
					t.Fatalf("status = %d", response.Code)
				}
			})
		}
	}
	app := NewApplication()
	app.GetResult("/nan", func(ctx *Context) error { return ContextValidate(ctx, []float64{math.NaN()}) })
	response := performRequest(app, "GET", "/nan", "", nil)
	if response.Code != 500 {
		t.Fatalf("NaN status = %d", response.Code)
	}
}

func TestValidationRequestIsolation(t *testing.T) {
	app := NewApplication()
	app.GetResult("/:field", func(ctx *Context) error {
		return ContextValidate(ctx, []validationIssue{{ctx.Param("field"), "invalid", "Invalid input"}})
	})
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			field := fmt.Sprintf("field%d", i)
			response := performRequest(app, "GET", "/"+field, "", nil)
			var body struct {
				Issues []validationIssue `json:"issues"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Error(err)
				return
			}
			if response.Code != 422 || len(body.Issues) != 1 || body.Issues[0].Field != field {
				t.Errorf("request %s: %d %q", field, response.Code, response.Body.String())
			}
		}(i)
	}
	wg.Wait()
}
