package kranbelk

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestValidatedUploadStoresOnlyAcceptedFiles(t *testing.T) {
	store, directory := localStorage(t, "/uploads")
	app := NewApplication()
	handled, rejected := 0, 0
	upload, err := testValidatedUploadRequest(
		func() requestInput { return requestInput{} }, "avatar", 4,
		func(_ *Context, input requestInput, contents []byte) ([]validationIssue, error) {
			var issues []validationIssue
			if input.Name == "" { issues = append(issues, validationIssue{Field: "name", Code: "required"}) }
			if contents == nil { issues = append(issues, validationIssue{Field: "avatar", Code: "required_file"}) }
			return issues, nil
		},
		func(ctx *Context, _ requestInput, issues []validationIssue) error {
			rejected++
			return ContextValidate(ctx, issues)
		},
		func(ctx *Context, input requestInput, contents []byte) error {
			handled++
			if err := store.Put(ctx.RequestContext(), "notes/"+input.Name+".txt", contents); err != nil { return err }
			ctx.Text(201, "stored")
			return nil
		})
	if err != nil { t.Fatal(err) }
	app.PostResult("/upload", upload)

	valid := "Hi"
	oversized := "hello"
	for _, tc := range []struct {
		name string
		file *string
		status int
		part string
	}{
		{"", &valid, 422, "required"},
		{"alice", nil, 422, "required_file"},
		{"alice", &oversized, 413, "upload_too_large"},
		{"alice", &valid, 201, "stored"},
	} {
		body, contentType := multipartBody(t, tc.name, tc.file)
		response := performRequest(app, "POST", "/upload", body, map[string]string{"Content-Type": contentType})
		if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.part) {
			t.Fatalf("name=%q file=%v: status=%d body=%q", tc.name, tc.file, response.Code, response.Body.String())
		}
		if tc.status != 201 {
			if _, err := os.Stat(filepath.Join(directory, "notes", "alice.txt")); !os.IsNotExist(err) {
				t.Fatalf("rejected upload left a file: %v", err)
			}
		}
	}
	if handled != 1 || rejected != 2 {
		t.Fatalf("handlers: saved=%d rejected=%d", handled, rejected)
	}
	content, err := os.ReadFile(filepath.Join(directory, "notes", "alice.txt"))
	if err != nil || string(content) != "Hi" {
		t.Fatalf("saved content=%q, %v", content, err)
	}
	if err := store.Close(); err != nil { t.Fatal(err) }
	body, contentType := multipartBody(t, "alice", &valid)
	failed := performRequest(app, "POST", "/upload", body, map[string]string{"Content-Type": contentType})
	if failed.Code != 500 || strings.Contains(failed.Body.String(), "closed") {
		t.Fatalf("backend failure leaked detail: %d %q", failed.Code, failed.Body.String())
	}
}

func TestValidatedUploadConfigurationAndBodyLimit(t *testing.T) {
	rules := func(_ *Context, _ requestInput, _ []byte) ([]validationIssue, error) { return nil, nil }
	onInvalid := func(ctx *Context, _ requestInput, issues []validationIssue) error { return ContextValidate(ctx, issues) }
	handle := func(ctx *Context, _ requestInput, _ []byte) error { ctx.Status(204); return nil }
	create := func() requestInput { return requestInput{} }
	for _, field := range []string{"", " ", "a\nb", strings.Repeat("x", 129)} {
		if _, err := testValidatedUploadRequest(create, field, 4, rules, onInvalid, handle); err == nil {
			t.Fatalf("invalid field accepted: %q", field)
		}
	}
	for _, size := range []int64{-1, 33554433} {
		if _, err := testValidatedUploadRequest(create, "avatar", size, rules, onInvalid, handle); err == nil {
			t.Fatalf("invalid limit accepted: %d", size)
		}
	}
	if _, err := testValidatedUploadRequest[requestInput, validationIssue](nil, "avatar", 4, rules, onInvalid, handle); err == nil { t.Fatal("nil factory accepted") }
	if _, err := testValidatedUploadRequest[requestInput, validationIssue](create, "avatar", 4, nil, onInvalid, handle); err == nil { t.Fatal("nil rules accepted") }
	if _, err := testValidatedUploadRequest[requestInput, validationIssue](create, "avatar", 4, rules, nil, handle); err == nil { t.Fatal("nil invalid handler accepted") }
	if _, err := testValidatedUploadRequest[requestInput, validationIssue](create, "avatar", 4, rules, onInvalid, nil); err == nil { t.Fatal("nil success handler accepted") }

	store, directory := localStorage(t, "")
	app := NewApplication()
	if err := app.LimitBody(200); err != nil { t.Fatal(err) }
	upload, err := testValidatedUploadRequest(create, "avatar", 4,
		func(_ *Context, _ requestInput, _ []byte) ([]validationIssue, error) { return nil, nil }, onInvalid,
		func(ctx *Context, _ requestInput, contents []byte) error { return store.Put(ctx.RequestContext(), "too-large", contents) })
	if err != nil { t.Fatal(err) }
	app.PostResult("/upload", upload)
	data := "content"
	body, contentType := multipartBody(t, "alice", &data)
	response := performRequest(app, "POST", "/upload", body, map[string]string{"Content-Type": contentType})
	if response.Code != 413 { t.Fatalf("request body limit status=%d", response.Code) }
	if _, err := os.Stat(filepath.Join(directory, "too-large")); !os.IsNotExist(err) {
		t.Fatalf("body limit wrote file: %v", err)
	}
}

func TestValidatedUploadKeepsPerRequestBytesSeparate(t *testing.T) {
	store, _ := localStorage(t, "")
	app := NewApplication()
	upload, err := testValidatedUploadRequest(
		func() requestInput { return requestInput{} }, "avatar", 32,
		func(_ *Context, _ requestInput, _ []byte) ([]validationIssue, error) { return nil, nil },
		func(ctx *Context, _ requestInput, issues []validationIssue) error { return ContextValidate(ctx, issues) },
		func(ctx *Context, input requestInput, contents []byte) error {
			if err := store.Put(ctx.RequestContext(), input.Name, contents); err != nil { return err }
			ctx.Status(204)
			return nil
		})
	if err != nil { t.Fatal(err) }
	app.PostResult("/upload", upload)
	type requestCase struct { key, body, contentType, want string }
	cases := make([]requestCase, 16)
	for i := range cases {
		key := fmt.Sprintf("file%d", i)
		want := fmt.Sprintf("content%d", i)
		body, contentType := multipartBody(t, key, &want)
		cases[i] = requestCase{key, body, contentType, want}
	}
	var group sync.WaitGroup
	for _, tc := range cases {
		group.Add(1)
		go func(tc requestCase) {
			defer group.Done()
			response := performRequest(app, "POST", "/upload", tc.body, map[string]string{"Content-Type": tc.contentType})
			if response.Code != 204 { t.Errorf("%s: status=%d", tc.key, response.Code) }
		}(tc)
	}
	group.Wait()
	for _, tc := range cases {
		read, err := store.Get(context.Background(), tc.key)
		if err != nil || !read.Found() || string(read.Bytes()) != tc.want {
			t.Fatalf("%s got %q, %v", tc.key, read.Bytes(), err)
		}
	}
}
