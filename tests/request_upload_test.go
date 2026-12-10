package kranbelk

import (
	"bytes"
	"context"
	"mime/multipart"
	"strings"
	"testing"
)

func multipartBody(t *testing.T, title string, upload *string) (string, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("name", title); err != nil { t.Fatal(err) }
	if upload != nil {
		file, err := writer.CreateFormFile("avatar", "supplied.txt")
		if err != nil { t.Fatal(err) }
		if _, err := file.Write([]byte(*upload)); err != nil { t.Fatal(err) }
	}
	if err := writer.Close(); err != nil { t.Fatal(err) }
	return body.String(), writer.FormDataContentType()
}

func TestValidatedMultipartFormReadsOnlyLimitedUploadBytes(t *testing.T) {
	app := NewApplication()
	controllerCalls := 0
	form, err := testValidatedFormRequest(
		func() requestInput { return requestInput{} },
		func(ctx *Context, input requestInput) ([]validationIssue, error) {
			if input.Name == "" { t.Error("form field was not bound") }
			content, err := ctx.UploadBytes("avatar", 2)
			if err != nil { return nil, err }
			if content == nil { return []validationIssue{{Field: "avatar", Code: "required_file"}}, nil }
			if len(content) > 2 { return []validationIssue{{Field: "avatar", Code: "file_size"}}, nil }
			return nil, nil
		},
		func(ctx *Context, _ requestInput, issues []validationIssue) error { return ContextValidate(ctx, issues) },
		func(ctx *Context, input requestInput) error {
			controllerCalls++
			ctx.Text(201, input.Name)
			return nil
		})
	if err != nil { t.Fatal(err) }
	app.PostResult("/upload", form)
	short, long := "ok", "oversized"
	for _, tc := range []struct {
		file *string
		status int
		part string
	}{
		{nil, 422, "required_file"},
		{&long, 422, "file_size"},
		{&short, 201, "Saved"},
	} {
		body, contentType := multipartBody(t, "Saved", tc.file)
		response := performRequest(app, "POST", "/upload", body, map[string]string{"Content-Type": contentType})
		if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.part) {
			t.Fatalf("upload status=%d body=%q", response.Code, response.Body.String())
		}
	}
	if controllerCalls != 1 { t.Fatalf("controller ran %d times", controllerCalls) }
}

func TestUploadByteLimitConfigurationIsRejected(t *testing.T) {
	app := NewApplication()
	app.PostResult("/upload", func(ctx *Context) error {
		if _, err := ctx.UploadBytes(" ", 2); err == nil { t.Error("blank field accepted") }
		if _, err := ctx.UploadBytes("avatar", -1); err == nil { t.Error("negative byte limit accepted") }
		if _, err := ctx.UploadBytes("avatar", 33554433); err == nil { t.Error("unbounded byte limit accepted") }
		ctx.Text(204, "")
		return nil
	})
	response := performRequest(app, "POST", "/upload", "", nil)
	if response.Code != 204 { t.Fatalf("status=%d", response.Code) }
}

func TestMalformedMultipartUploadReturnsAnError(t *testing.T) {
	app := NewApplication()
	app.PostResult("/upload", func(ctx *Context) error {
		_, err := ctx.UploadBytes("avatar", 8)
		if err == nil { t.Error("malformed multipart upload accepted") }
		ctx.Text(400, "invalid multipart")
		return nil
	})
	response := performRequest(app, "POST", "/upload", "--broken", map[string]string{"Content-Type": "multipart/form-data; boundary=expected"})
	if response.Code != 400 { t.Fatalf("status=%d body=%q", response.Code, response.Body.String()) }
}

func TestCanceledMultipartUploadStopsBeforeParsing(t *testing.T) {
	app := NewApplication()
	app.Use(func(ctx *Context) {
		canceled, cancel := context.WithCancel(ctx.RequestContext())
		cancel()
		ctx.Native().Request = ctx.Native().Request.WithContext(canceled)
		ctx.Next()
	})
	app.PostResult("/upload", func(ctx *Context) error {
		_, err := ctx.UploadBytes("avatar", 8)
		if err == nil { t.Error("canceled upload succeeded") }
		return err
	})
	response := performRequest(app, "POST", "/upload", "", nil)
	if response.Code == 200 { t.Fatalf("canceled upload status=%d", response.Code) }
}
