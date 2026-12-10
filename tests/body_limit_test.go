package kranbelk

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type observedBody struct {
	reader                   io.Reader
	readBytes, reads, closes int
}

func (b *observedBody) Read(p []byte) (int, error) {
	b.reads++
	n, err := b.reader.Read(p)
	b.readBytes += n
	return n, err
}
func (b *observedBody) Close() error { b.closes++; return nil }

func TestBodyLimitScopeLengthAndPayloadMatrix(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		for _, declaration := range []string{"actual", "unknown", "underreported", "overreported"} {
			for _, payload := range []string{"", "abc", "123456", "1234567", "金木"} {
				t.Run(fmt.Sprintf("group=%v/%s/bytes=%d", grouped, declaration, len(payload)), func(t *testing.T) {
					app := NewApplication()
					path, called := "/input", false
					body := &observedBody{reader: strings.NewReader(payload)}
					handler := func(ctx *Context) {
						called = true
						if body.closes != 1 {
							t.Fatalf("original body was not closed before controller: %d", body.closes)
						}
						data, err := io.ReadAll(ctx.Native().Request.Body)
						if err != nil {
							t.Fatal(err)
						}
						ctx.Text(200, string(data))
					}
					if grouped {
						group := app.Group("/api")
						if err := group.LimitBody(6); err != nil {
							t.Fatal(err)
						}
						group.Post(path, handler)
						path = "/api" + path
					} else {
						if err := app.LimitBody(6); err != nil {
							t.Fatal(err)
						}
						app.Post(path, handler)
					}
					request := httptest.NewRequest("POST", path, nil)
					request.Body = body
					request.ContentLength = int64(len(payload))
					switch declaration {
					case "unknown":
						request.ContentLength = -1
						request.TransferEncoding = []string{"chunked"}
					case "underreported":
						request.ContentLength = 0
					case "overreported":
						request.ContentLength = 7
					}
					declaredOversize := request.ContentLength > 6
					response := httptest.NewRecorder()
					app.Native().ServeHTTP(response, request)
					if len(payload) > 6 || declaredOversize {
						if response.Code != 413 || called || response.Body.String() != `{"error":"payload_too_large"}` {
							t.Fatalf("oversize response = %d %q, controller=%v", response.Code, response.Body.String(), called)
						}
					} else if response.Code != 200 || !called || response.Body.String() != payload {
						t.Fatalf("accepted response = %d %q, controller=%v", response.Code, response.Body.String(), called)
					}
					if declaredOversize {
						if body.reads != 0 {
							t.Fatal("declared oversized body was read")
						}
						// The unmodified request body remains owned by net/http.
						_ = body.Close()
					} else if body.closes != 1 || body.readBytes > 7 {
						t.Fatalf("bounded body: closes=%d bytes=%d", body.closes, body.readBytes)
					}
				})
			}
		}
	}
}

func TestBodyLimitZeroNilAndInvalidConfiguration(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		t.Run(fmt.Sprintf("group=%v", grouped), func(t *testing.T) {
			app := NewApplication()
			path := "/input"
			if grouped {
				group := app.Group("/api")
				if err := group.LimitBody(-1); err == nil {
					t.Fatal("negative limit accepted")
				}
				group.Post("/unlimited", func(ctx *Context) { ctx.Status(204) })
				if err := group.LimitBody(0); err != nil {
					t.Fatal(err)
				}
				group.Post(path, func(ctx *Context) { ctx.Status(204) })
				path = "/api" + path
			} else {
				if err := app.LimitBody(-1); err == nil {
					t.Fatal("negative limit accepted")
				}
				app.Post("/unlimited", func(ctx *Context) { ctx.Status(204) })
				if err := app.LimitBody(0); err != nil {
					t.Fatal(err)
				}
				app.Post(path, func(ctx *Context) { ctx.Status(204) })
			}
			unlimited := "/unlimited"
			if grouped {
				unlimited = "/api" + unlimited
			}
			if response := performRequest(app, "POST", unlimited, "arbitrarily long", nil); response.Code != 204 {
				t.Fatalf("negative config mutated routes: %d", response.Code)
			}
			for _, payload := range []string{"", "x"} {
				for _, unknown := range []bool{false, true} {
					request := httptest.NewRequest("POST", path, strings.NewReader(payload))
					if unknown {
						request.ContentLength = -1
					}
					response := httptest.NewRecorder()
					app.Native().ServeHTTP(response, request)
					want := 204
					if len(payload) > 0 {
						want = 413
					}
					if response.Code != want {
						t.Fatalf("zero limit payload=%q unknown=%v: %d", payload, unknown, response.Code)
					}
				}
			}
			request := httptest.NewRequest("POST", path, nil)
			request.Body = nil
			response := httptest.NewRecorder()
			app.Native().ServeHTTP(response, request)
			if response.Code != 204 {
				t.Fatalf("nil body status = %d", response.Code)
			}
		})
	}
}

type brokenBody struct {
	problem error
	closes  int
}

func (b *brokenBody) Read(p []byte) (int, error) { return 0, b.problem }
func (b *brokenBody) Close() error               { b.closes++; return nil }

func TestBodyLimitReadFailuresAndCommittedResponse(t *testing.T) {
	for _, committed := range []bool{false, true} {
		for _, custom := range []bool{false, true} {
			for _, overflow := range []bool{false, true} {
				t.Run(fmt.Sprintf("committed=%v/custom=%v/overflow=%v", committed, custom, overflow), func(t *testing.T) {
					app := NewApplication()
					called, errorCalls := false, 0
					problem := errors.New("private reader failure")
					if overflow {
						problem = fmt.Errorf("wrapped: %w", &http.MaxBytesError{Limit: 4})
					}
					if custom {
						app.OnError(func(ctx *Context, err error) {
							errorCalls++
							if err != problem {
								t.Errorf("error = %v", err)
							}
							ctx.Text(503, "unavailable")
						})
					}
					if committed {
						app.Use(func(ctx *Context) { ctx.Text(202, "original"); ctx.Next() })
					}
					if err := app.LimitBody(4); err != nil {
						t.Fatal(err)
					}
					app.Post("/input", func(ctx *Context) { called = true; ctx.Status(204) })
					body := &brokenBody{problem: problem}
					request := httptest.NewRequest("POST", "/input", nil)
					request.Body = body
					request.ContentLength = -1
					response := httptest.NewRecorder()
					app.Native().ServeHTTP(response, request)
					wantStatus, wantCalls := 500, 0
					if custom {
						wantStatus = 503
						wantCalls = 1
					}
					if overflow {
						wantStatus = 413
						wantCalls = 0
					}
					if committed {
						wantStatus = 202
						wantCalls = 0
					}
					if response.Code != wantStatus || errorCalls != wantCalls || called || body.closes != 1 || strings.Contains(response.Body.String(), "private") {
						t.Fatalf("response = %d %q, errors=%d controller=%v closes=%d", response.Code, response.Body.String(), errorCalls, called, body.closes)
					}
					if committed && response.Body.String() != "original" {
						t.Fatal("committed response overwritten")
					}
				})
			}
		}
	}
	// Content-Length preflight must also preserve an already-written response.
	app := NewApplication()
	app.Use(func(ctx *Context) { ctx.Text(202, "original"); ctx.Next() })
	if err := app.LimitBody(0); err != nil {
		t.Fatal(err)
	}
	app.Post("/input", func(ctx *Context) { t.Fatal("rejected request reached route") })
	response := performRequest(app, "POST", "/input", "x", nil)
	if response.Code != 202 || response.Body.String() != "original" {
		t.Fatalf("preflight overwrite = %d %q", response.Code, response.Body.String())
	}
}

func TestBodyLimitNestedScopesAndRequestIsolation(t *testing.T) {
	app := NewApplication()
	if err := app.LimitBody(8); err != nil {
		t.Fatal(err)
	}
	app.Post("/global", func(ctx *Context) { ctx.Status(204) })
	group := app.Group("/api")
	if err := group.LimitBody(4); err != nil {
		t.Fatal(err)
	}
	group.Group("/nested").Post("/input", func(ctx *Context) { ctx.Status(204) })
	for _, tc := range []struct {
		path, body string
		status     int
	}{
		{"/global", "12345678", 204}, {"/global", "123456789", 413},
		{"/api/nested/input", "1234", 204}, {"/api/nested/input", "12345", 413},
		{"/api/nested/input", "123456789", 413},
	} {
		if response := performRequest(app, "POST", tc.path, tc.body, nil); response.Code != tc.status {
			t.Fatalf("%s body=%q: %d", tc.path, tc.body, response.Code)
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			body, want := "1234", 204
			if i%2 != 0 {
				body = "12345"
				want = 413
			}
			if response := performRequest(app, "POST", "/api/nested/input", body, nil); response.Code != want {
				t.Errorf("request %d: %d", i, response.Code)
			}
		}(i)
	}
	wg.Wait()
}

func TestBodyLimitRealHTTPKnownAndChunkedMatrix(t *testing.T) {
	app := NewApplication()
	var declared atomic.Int64
	var calls atomic.Int64
	app.Use(func(ctx *Context) { declared.Store(ctx.Native().Request.ContentLength) })
	if err := app.LimitBody(8); err != nil {
		t.Fatal(err)
	}
	app.Post("/input", func(ctx *Context) {
		calls.Add(1)
		data, err := io.ReadAll(ctx.Native().Request.Body)
		if err != nil {
			t.Error(err)
			ctx.Status(500)
			return
		}
		ctx.Text(200, string(data))
	})
	server := httptest.NewServer(app.Native())
	defer server.Close()
	client := server.Client()
	client.Timeout = 3 * time.Second
	for _, chunked := range []bool{false, true} {
		for _, payload := range []string{"", "12345678", "123456789"} {
			t.Run(fmt.Sprintf("chunked=%v/bytes=%d", chunked, len(payload)), func(t *testing.T) {
				var source io.Reader = strings.NewReader(payload)
				if chunked {
					source = struct{ io.Reader }{source}
				}
				request, err := http.NewRequest("POST", server.URL+"/input", source)
				if err != nil {
					t.Fatal(err)
				}
				if chunked {
					request.TransferEncoding = []string{"chunked"}
				}
				before := calls.Load()
				response, err := client.Do(request)
				if err != nil {
					t.Fatal(err)
				}
				data, err := io.ReadAll(response.Body)
				response.Body.Close()
				if err != nil {
					t.Fatal(err)
				}
				wantStatus, wantCalls := 200, before+1
				if len(payload) > 8 {
					wantStatus = 413
					wantCalls = before
				}
				if response.StatusCode != wantStatus || calls.Load() != wantCalls {
					t.Fatalf("response = %d %q; controller calls = %d", response.StatusCode, data, calls.Load())
				}
				if wantStatus == 200 && string(data) != payload {
					t.Fatalf("buffered body changed: %q", data)
				}
				wantLength := int64(len(payload))
				if chunked {
					wantLength = -1
				}
				if declared.Load() != wantLength {
					t.Fatalf("server Content-Length = %d, want %d", declared.Load(), wantLength)
				}
			})
		}
	}
}
