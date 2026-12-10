package kranbelk

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"strings"
	"sync"
	"testing"
)

type csrfPart struct{ disposition, value, encoding string }

func csrfMultipartBody(t *testing.T, parts ...csrfPart) (string, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.SetBoundary("kranbelk-csrf-test-boundary"); err != nil {
		t.Fatal(err)
	}
	for _, part := range parts {
		header := textproto.MIMEHeader{"Content-Disposition": {part.disposition}}
		if part.encoding != "" {
			header.Set("Content-Transfer-Encoding", part.encoding)
		}
		target, err := writer.CreatePart(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(target, part.value); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return body.String(), writer.FormDataContentType()
}

func csrfMultipartRequest(app *Application, body, contentType string, edit func(*http.Request)) *httptest.ResponseRecorder {
	request := httptest.NewRequest("POST", "/upload", strings.NewReader(body))
	request.Header.Set("Content-Type", contentType)
	if edit != nil {
		edit(request)
	}
	response := httptest.NewRecorder()
	app.Native().ServeHTTP(response, request)
	return response
}

func TestMultipartCSRFConfiguration(t *testing.T) {
	defaults := defaultMultipartCSRFOptions()
	if defaults.HeaderName != "X-CSRF-Token" || defaults.FormField != "_token" || defaults.MaxBodyBytes != 1048576 || defaults.MaxParts != 128 {
		t.Fatal(defaults)
	}
	cases := []func(*MultipartCSRFOptions){
		func(o *MultipartCSRFOptions) { o.FormField = "" },
		func(o *MultipartCSRFOptions) { o.FormField = "with space" },
		func(o *MultipartCSRFOptions) { o.FormField = strings.Repeat("x", 129) },
		func(o *MultipartCSRFOptions) { o.HeaderName = "Cookie" },
		func(o *MultipartCSRFOptions) { o.MaxBodyBytes = 0 },
		func(o *MultipartCSRFOptions) { o.MaxBodyBytes = 67108865 },
		func(o *MultipartCSRFOptions) { o.MaxParts = 0 },
		func(o *MultipartCSRFOptions) { o.MaxParts = 1001 },
	}
	for _, grouped := range []bool{false, true} {
		for i, edit := range cases {
			t.Run(fmt.Sprintf("group=%v/invalid=%d", grouped, i), func(t *testing.T) {
				app := createApplication()
				options := defaults
				edit(&options)
				expected := func(*Context) (string, error) { t.Error("invalid policy called callback"); return "", nil }
				var err error
				if grouped {
					group := app.Group("/")
					err = group.CsrfMultipart(options, expected)
					group.Post("/upload", func(c *Context) { c.Status(204) })
				} else {
					err = app.CsrfMultipart(options, expected)
					app.Post("/upload", func(c *Context) { c.Status(204) })
				}
				if err == nil || csrfMultipartRequest(app, "", "", nil).Code != 204 {
					t.Fatal("invalid configuration partially installed", err)
				}
			})
		}
	}
	app := createApplication()
	if app.CsrfMultipart(defaults, nil) == nil || app.Group("/api").CsrfMultipart(defaults, nil) == nil {
		t.Fatal("nil callback accepted")
	}
	for _, maximum := range []int64{1, 67108864} {
		o := defaults
		o.MaxBodyBytes = maximum
		o.MaxParts = 1000
		if createApplication().CsrfMultipart(o, func(*Context) (string, error) { return "", nil }) != nil {
			t.Fatal("valid bounds refused")
		}
	}
}

func TestMultipartCSRFRoundtripAndScope(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		for _, tokenLast := range []bool{false, true} {
			token := createCSRFToken()
			tokenPart := csrfPart{disposition: `form-data; name="proof"`, value: token}
			parts := []csrfPart{{disposition: `form-data; name="name"`, value: "金木犀"}, {disposition: `form-data; name="avatar"; filename="sample.bin"`, value: "a\x00b\xff"}}
			if tokenLast {
				parts = append(parts, tokenPart)
			} else {
				parts = append([]csrfPart{tokenPart}, parts...)
			}
			body, kind := csrfMultipartBody(t, parts...)
			app := createApplication()
			calls, handlers := 0, 0
			options := defaultMultipartCSRFOptions()
			options.FormField = "proof"
			options.HeaderName = "X-Upload-CSRF"
			options.MaxParts = 3
			options.MaxBodyBytes = int64(len(body))
			expected := func(c *Context) (string, error) {
				calls++
				if c.Native().Request.MultipartForm != nil || c.Native().Request.PostForm != nil {
					t.Error("CSRF parsed form into native cache")
				}
				return token, nil
			}
			var route *RouteGroup
			if grouped {
				route = app.Group("/")
				if err := route.CsrfMultipart(options, expected); err != nil {
					t.Fatal(err)
				}
			} else if err := app.CsrfMultipart(options, expected); err != nil {
				t.Fatal(err)
			}
			options.FormField = "changed"
			options.HeaderName = "X-Changed"
			options.MaxParts = 1
			options.MaxBodyBytes = 1
			handler := func(c *Context) {
				handlers++
				raw, err := io.ReadAll(c.Native().Request.Body)
				if err != nil || string(raw) != body {
					t.Error("multipart body changed", err)
				}
				c.Native().Request.Body = io.NopCloser(bytes.NewReader(raw))
				content, err := c.UploadBytes("avatar", 10)
				if err != nil || string(content) != "a\x00b\xff" || c.Native().Request.PostFormValue("name") != "金木犀" {
					t.Error("upload/form unavailable after CSRF", err)
				}
				if c.Native().Request.MultipartForm != nil {
					defer c.Native().Request.MultipartForm.RemoveAll()
				}
				c.Status(201)
			}
			if grouped {
				route.Post("/upload", handler)
			} else {
				app.Post("/upload", handler)
			}
			response := csrfMultipartRequest(app, body, kind, nil)
			if response.Code != 201 || calls != 1 || handlers != 1 {
				t.Fatal(response.Code, response.Body.String(), calls, handlers)
			}
			if grouped {
				app.Post("/outside", func(c *Context) { c.Status(204) })
				if corsRequest(app, "POST", "/outside", nil).Code != 204 {
					t.Fatal("group policy leaked")
				}
			}
		}
	}
}

func TestMultipartCSRFRefusalsAndNoTemporaryFiles(t *testing.T) {
	// Each rejected request must leave the configured temporary directory empty.
	directory := t.TempDir()
	t.Setenv("TMPDIR", directory)
	t.Setenv("TMP", directory)
	t.Setenv("TEMP", directory)
	token := createCSRFToken()
	valid := csrfPart{disposition: `form-data; name="_token"`, value: token}
	file := csrfPart{disposition: `form-data; name="avatar"; filename="large.bin"`, value: strings.Repeat("x", 4096)}
	tests := []struct {
		name          string
		parts         []csrfPart
		edit          func(*http.Request)
		status, calls int
	}{
		{"missing", []csrfPart{file}, nil, 403, 0},
		{"duplicate", []csrfPart{valid, file, valid}, nil, 403, 0},
		{"wrong", []csrfPart{{disposition: valid.disposition, value: strings.Repeat("a", len(token))}, file}, nil, 403, 1},
		{"short", []csrfPart{{disposition: valid.disposition, value: "bad"}, file}, nil, 403, 0},
		{"long", []csrfPart{{disposition: valid.disposition, value: strings.Repeat("x", 129)}, file}, nil, 403, 0},
		{"token-file", []csrfPart{{disposition: `form-data; name="_token"; filename="proof.txt"`, value: token}, file}, nil, 403, 0},
		{"empty-filename", []csrfPart{{disposition: `form-data; name="_token"; filename=""`, value: token}, file}, nil, 403, 0},
		{"encoded-token", []csrfPart{{disposition: valid.disposition, value: token, encoding: "quoted-printable"}, file}, nil, 403, 0},
		{"invalid-disposition", []csrfPart{valid, {disposition: "not a valid disposition", value: ""}}, nil, 403, 0},
		{"wrong-disposition", []csrfPart{valid, {disposition: `attachment; name="avatar"`, value: ""}}, nil, 403, 0},
		{"unnamed", []csrfPart{valid, {disposition: "form-data", value: ""}}, nil, 403, 0},
		{"query-only", []csrfPart{file}, func(r *http.Request) { r.URL.RawQuery = "_token=" + token }, 403, 0},
		{"duplicate-type", []csrfPart{valid, file}, func(r *http.Request) { r.Header.Add("Content-Type", r.Header.Get("Content-Type")) }, 403, 0},
		{"invalid-type", []csrfPart{valid, file}, func(r *http.Request) { r.Header.Set("Content-Type", `multipart/form-data; boundary="`) }, 403, 0},
		{"wrong-type", []csrfPart{valid, file}, func(r *http.Request) { r.Header.Set("Content-Type", "application/json") }, 403, 0},
		{"missing-boundary", []csrfPart{valid, file}, func(r *http.Request) { r.Header.Set("Content-Type", "multipart/form-data") }, 403, 0},
		{"invalid-boundary", []csrfPart{valid, file}, func(r *http.Request) {
			r.Header.Set("Content-Type", `multipart/form-data; boundary="`+strings.Repeat("x", 71)+`"`)
		}, 403, 0},
		{"cached-form", []csrfPart{valid, file}, func(r *http.Request) { r.PostForm = map[string][]string{"_token": {token}} }, 403, 0},
		{"cached-query", []csrfPart{valid, file}, func(r *http.Request) { r.Form = map[string][]string{} }, 403, 0},
		{"cached-multipart", []csrfPart{valid, file}, func(r *http.Request) { r.MultipartForm = &multipart.Form{} }, 403, 0},
		{"nil-body", []csrfPart{valid, file}, func(r *http.Request) { r.Body = nil }, 403, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body, kind := csrfMultipartBody(t, test.parts...)
			app := createApplication()
			calls, handlers := 0, 0
			app.Native().MaxMultipartMemory = 1
			if err := app.CsrfMultipart(defaultMultipartCSRFOptions(), func(*Context) (string, error) { calls++; return token, nil }); err != nil {
				t.Fatal(err)
			}
			app.Post("/upload", func(c *Context) { handlers++; c.Status(204) })
			response := csrfMultipartRequest(app, body, kind, test.edit)
			entries, err := os.ReadDir(directory)
			if err != nil || len(entries) != 0 || response.Code != test.status || calls != test.calls || handlers != 0 || response.Body.String() != `{"error":"csrf_forbidden"}` || response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal(response.Code, response.Body.String(), calls, handlers, entries, err)
			}
		})
	}
	// Truncation after a valid token must not become a clean EOF while skipping a file.
	body, kind := csrfMultipartBody(t, valid, file)
	tokenOnly, _ := csrfMultipartBody(t, valid)
	for _, malformed := range []string{strings.TrimSuffix(tokenOnly, "\r\n--kranbelk-csrf-test-boundary--\r\n"), strings.TrimSuffix(body, "--kranbelk-csrf-test-boundary--\r\n"), strings.TrimSuffix(body, "\r\n--kranbelk-csrf-test-boundary--\r\n"), strings.Replace(body, "Content-Disposition: form-data; name=\"avatar\"", "Content-Disposition: form-data; name=\"avatar\"\r\nContent-Disposition: form-data; name=\"other\"", 1)} {
		app := createApplication()
		app.CsrfMultipart(defaultMultipartCSRFOptions(), func(*Context) (string, error) { t.Error("malformed multipart reached lookup"); return token, nil })
		app.Post("/upload", func(c *Context) { c.Status(204) })
		if r := csrfMultipartRequest(app, malformed, kind, nil); r.Code != 403 {
			t.Fatal("malformed multipart accepted", r.Code)
		}
	}
}

func TestMultipartCSRFBoundsHeaderPrecedenceAndCancellation(t *testing.T) {
	token := createCSRFToken()
	body, kind := csrfMultipartBody(t, csrfPart{disposition: `form-data; name="_token"`, value: token}, csrfPart{disposition: `form-data; name="extra"`, value: "value"})
	for _, delta := range []int64{-1, 0, 1} {
		for _, declared := range []int64{-1, 0, int64(len(body)), 9999999} {
			app := createApplication()
			options := defaultMultipartCSRFOptions()
			options.MaxBodyBytes = int64(len(body)) + delta
			calls := 0
			app.CsrfMultipart(options, func(*Context) (string, error) { calls++; return token, nil })
			app.Post("/upload", func(c *Context) { c.Status(204) })
			observed := &observedBody{reader: strings.NewReader(body)}
			r := csrfMultipartRequest(app, body, kind, func(r *http.Request) { r.Body = observed; r.ContentLength = declared })
			want := 204
			if delta < 0 {
				want = 403
			}
			if r.Code != want || observed.closes != 1 || observed.readBytes > int(options.MaxBodyBytes)+1 || (calls == 1) != (want == 204) {
				t.Fatal("body bound/length mismatch", r.Code, calls, observed)
			}
		}
	}
	for _, maximum := range []int{1, 2} {
		app := createApplication()
		o := defaultMultipartCSRFOptions()
		o.MaxParts = maximum
		app.CsrfMultipart(o, func(*Context) (string, error) { return token, nil })
		app.Post("/upload", func(c *Context) { c.Status(204) })
		want := 403
		if maximum == 2 {
			want = 204
		}
		if r := csrfMultipartRequest(app, body, kind, nil); r.Code != want {
			t.Fatal("part budget", r.Code)
		}
	}
	for _, header := range [][]string{{token}, {"bad"}, {token, token}} {
		app := createApplication()
		app.CsrfMultipart(defaultMultipartCSRFOptions(), func(*Context) (string, error) { return token, nil })
		app.Post("/upload", func(c *Context) { c.Status(204) })
		observed := &observedBody{reader: strings.NewReader(body)}
		r := csrfMultipartRequest(app, body, kind, func(r *http.Request) { r.Body = observed; r.Header["X-Csrf-Token"] = header })
		want := 403
		if len(header) == 1 && header[0] == token {
			want = 204
		}
		if r.Code != want || observed.reads != 0 || observed.closes != 0 {
			t.Fatal("header precedence consumed body", r.Code, observed)
		}
	}
	for _, canceled := range []bool{false, true} {
		app := createApplication()
		calls := 0
		app.OnError(func(c *Context, err error) {
			if canceled && !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
			c.Status(503)
		})
		app.CsrfMultipart(defaultMultipartCSRFOptions(), func(*Context) (string, error) { calls++; return token, nil })
		app.Post("/upload", func(c *Context) { c.Status(204) })
		var cancel context.CancelFunc
		r := csrfMultipartRequest(app, body, kind, func(r *http.Request) {
			if canceled {
				var ctx context.Context
				ctx, cancel = context.WithCancel(r.Context())
				r2 := r.WithContext(ctx)
				*r = *r2
				r.Body = &cancelingMultipartBody{reader: strings.NewReader(body), cancel: cancel}
			} else {
				r.Body = &brokenBody{problem: errors.New("private read failure")}
			}
		})
		want := 403
		if canceled {
			want = 503
		}
		if r.Code != want || calls != 0 {
			t.Fatal("read failure/cancellation", r.Code, calls)
		}
	}
}

type cancelingMultipartBody struct {
	reader io.Reader
	cancel context.CancelFunc
}

func (b *cancelingMultipartBody) Read(p []byte) (int, error) { b.cancel(); return b.reader.Read(p) }
func (b *cancelingMultipartBody) Close() error               { return nil }

func TestMultipartCSRFStopsAfterBodyCommitsOrAborts(t *testing.T) {
	token := createCSRFToken()
	body, kind := csrfMultipartBody(t, csrfPart{disposition: `form-data; name="_token"`, value: token})
	for _, commit := range []bool{false, true} {
		app := createApplication()
		app.Use(func(c *Context) {
			c.Native().Request.Body = &cancelingMultipartBody{reader: strings.NewReader(body), cancel: func() {
				if commit {
					c.Text(202, "already sent")
				}
				c.Abort()
			}}
			c.Next()
		})
		app.CsrfMultipart(defaultMultipartCSRFOptions(), func(*Context) (string, error) { t.Error("body response did not stop token lookup"); return token, nil })
		app.Post("/upload", func(c *Context) { t.Error("body response reached upload handler"); c.Status(204) })
		response := csrfMultipartRequest(app, body, kind, nil)
		want := 200
		if commit {
			want = 202
		}
		if response.Code != want {
			t.Fatal(response.Code, response.Body.String())
		}
	}
}

func TestMultipartCSRFConcurrentTokensAndSafeMethods(t *testing.T) {
	tokens := map[string]string{}
	for i := 0; i < 32; i++ {
		tokens[fmt.Sprint(i)] = createCSRFToken()
	}
	app := createApplication()
	app.CsrfMultipart(defaultMultipartCSRFOptions(), func(c *Context) (string, error) { return tokens[c.Header("X-Test-Session")], nil })
	app.Post("/upload", func(c *Context) { c.Status(204) })
	var group sync.WaitGroup
	for i := 0; i < 32; i++ {
		identity := fmt.Sprint(i)
		token := tokens[identity]
		want := 204
		if i%2 == 1 {
			token = tokens[fmt.Sprint((i+1)%32)]
			want = 403
		}
		body, kind := csrfMultipartBody(t, csrfPart{disposition: `form-data; name="_token"`, value: token})
		group.Add(1)
		go func() {
			defer group.Done()
			r := csrfMultipartRequest(app, body, kind, func(r *http.Request) { r.Header.Set("X-Test-Session", identity) })
			if r.Code != want {
				t.Error("concurrent token crossed requests", r.Code)
			}
		}()
	}
	group.Wait()
	for _, method := range []string{"GET", "HEAD", "OPTIONS"} {
		a := createApplication()
		a.CsrfMultipart(defaultMultipartCSRFOptions(), func(*Context) (string, error) { t.Error("safe method token lookup"); return "", nil })
		a.Handle(method, "/upload", func(c *Context) { c.Status(204) })
		body := &observedBody{reader: strings.NewReader("unparsed")}
		q := httptest.NewRequest(method, "/upload", nil)
		q.Body = body
		r := httptest.NewRecorder()
		a.Native().ServeHTTP(r, q)
		if r.Code != 204 || body.reads != 0 {
			t.Fatal("safe method parsed multipart", r.Code, body)
		}
	}
}

func TestMultipartCSRFRealChunkedUploadAndOuterLimit(t *testing.T) {
	token := createCSRFToken()
	body, kind := csrfMultipartBody(t,
		csrfPart{disposition: `form-data; name="_token"`, value: token},
		csrfPart{disposition: `form-data; name="avatar"; filename="sample.txt"`, value: "uploaded"})
	for _, outer := range []bool{false, true} {
		app := createApplication()
		limit := int64(len(body))
		if outer {
			if err := app.LimitBody(limit - 1); err != nil {
				t.Fatal(err)
			}
		}
		options := defaultMultipartCSRFOptions()
		options.MaxBodyBytes = limit
		if err := app.CsrfMultipart(options, func(*Context) (string, error) { return token, nil }); err != nil {
			t.Fatal(err)
		}
		app.PostResult("/upload", func(c *Context) error {
			content, err := c.UploadBytes("avatar", 20)
			if c.Native().Request.MultipartForm != nil {
				defer c.Native().Request.MultipartForm.RemoveAll()
			}
			if err != nil {
				return err
			}
			c.Text(201, string(content))
			return nil
		})
		server := httptest.NewServer(app.Native())
		for _, extra := range []string{"", "x"} {
			request, err := http.NewRequest("POST", server.URL+"/upload", io.NopCloser(strings.NewReader(body+extra)))
			if err != nil {
				server.Close()
				t.Fatal(err)
			}
			request.ContentLength = -1
			request.Header.Set("Content-Type", kind)
			response, err := server.Client().Do(request)
			if err != nil {
				server.Close()
				t.Fatal(err)
			}
			payload, readErr := io.ReadAll(response.Body)
			response.Body.Close()
			want := 201
			if extra != "" {
				want = 403
			}
			if outer {
				want = 413
			}
			if response.StatusCode != want || readErr != nil || (want == 201 && string(payload) != "uploaded") {
				server.Close()
				t.Fatal("chunked upload", response.StatusCode, string(payload), readErr)
			}
		}
		server.Close()
	}
}
