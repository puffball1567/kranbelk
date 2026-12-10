package kranbelk

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gin-gonic/gin"
)

func frontendFixture() fstest.MapFS {
	return fstest.MapFS{
		"index.html":        {Data: []byte("<!doctype html><h1>App</h1>"), ModTime: time.Unix(1700000000, 0)},
		"assets/app.js":     {Data: []byte("console.log('app');"), ModTime: time.Unix(1700000000, 0)},
		"assets/金木犀.svg":    {Data: []byte("<svg></svg>")},
		"assets/100%.txt":   {Data: []byte("percent")},
		"empty.txt":         {Data: []byte{}},
		".env":              {Data: []byte("private-secret")},
		".git/config":       {Data: []byte("private-secret")},
		"assets/app.js.map": {Data: []byte("private-source")},
	}
}

func frontendApp(t *testing.T, files fs.FS) (*Application, *FrontendBundle) {
	t.Helper()
	bundle, err := createFrontendBundleFromFS(files)
	if err != nil {
		t.Fatal(err)
	}
	app := createApplication()
	app.GetResult("/", bundle.Index)
	app.GetResult("/reports/:id", bundle.Index)
	app.Get("/api/hello", func(c *Context) { c.Text(200, "api") })
	if app.NotFoundResult(bundle.Serve) != app {
		t.Fatal("notFoundResult lost fluent identity")
	}
	return app, bundle
}

func TestFrontendBundleRoutesStaticFilesAndAPIIsolation(t *testing.T) {
	app, _ := frontendApp(t, frontendFixture())
	for _, test := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/", "<!doctype html><h1>App</h1>", 200},
		{"GET", "/reports/42", "<!doctype html><h1>App</h1>", 200},
		{"GET", "/assets/app.js", "console.log('app');", 200},
		{"GET", "/assets/%E9%87%91%E6%9C%A8%E7%8A%80.svg", "<svg></svg>", 200},
		{"GET", "/assets/100%25.txt?ignored=secret", "percent", 200},
		{"HEAD", "/assets/app.js", "", 200},
		{"GET", "/empty.txt", "", 200},
		{"GET", "/api/hello", "api", 200},
		{"GET", "/api/missing", "", 404},
		{"GET", "/client-route-not-registered", "", 404},
		{"POST", "/missing", "", 404},
		{"POST", "/", "", 405},
		{"GET", "/.env", "", 404}, {"GET", "/.git/config", "", 404},
		{"GET", "/assets/app.js.map", "", 404}, {"GET", "/assets", "", 404},
		{"GET", "/../index.html", "", 404}, {"GET", "//index.html", "", 404},
		{"GET", "/assets%5Capp.js", "", 404}, {"GET", "/assets/%00file", "", 404},
	} {
		response := performRequest(app, test.method, test.path, "", map[string]string{"Accept": "text/html"})
		if response.Code != test.status || test.status == 200 && response.Body.String() != test.body || strings.Contains(response.Body.String(), "private-") {
			t.Fatal(test, response.Code, response.Body.String())
		}
	}
}

func TestFrontendBundleHTTPValidationHeadRangesAndCache(t *testing.T) {
	app, _ := frontendApp(t, frontendFixture())
	initial := performRequest(app, "GET", "/assets/app.js", "", nil)
	if initial.Header().Get("ETag") == "" || initial.Header().Get("X-Content-Type-Options") != "nosniff" || initial.Header().Get("Cache-Control") != "public, max-age=0, must-revalidate" || !strings.Contains(initial.Header().Get("Content-Type"), "javascript") {
		t.Fatal(initial.Header())
	}
	for _, test := range []struct {
		headers map[string]string
		status  int
		body    string
	}{
		{map[string]string{"If-None-Match": initial.Header().Get("ETag")}, 304, ""},
		{map[string]string{"If-Modified-Since": initial.Header().Get("Last-Modified")}, 304, ""},
		{map[string]string{"If-None-Match": "\"stale\""}, 200, "console.log('app');"},
		{map[string]string{"Range": "bytes=0-6"}, 206, "console"},
		{map[string]string{"Range": "bytes=999-1000"}, 416, ""},
	} {
		response := performRequest(app, "GET", "/assets/app.js", "", test.headers)
		if response.Code != test.status || test.status != 416 && response.Body.String() != test.body {
			t.Fatal(test, response.Code, response.Body.String())
		}
	}
	head := performRequest(app, "HEAD", "/assets/app.js", "", nil)
	if head.Header().Get("Content-Length") != fmt.Sprint(len(initial.Body.String())) || head.Body.Len() != 0 {
		t.Fatal(head.Header(), head.Body.String())
	}
	page := performRequest(app, "GET", "/reports/42", "", nil)
	if page.Header().Get("Cache-Control") != "no-cache" || !strings.HasPrefix(page.Header().Get("Content-Type"), "text/html") {
		t.Fatal(page.Header())
	}
}

func TestFrontendBundleSnapshotsAndConcurrentReaders(t *testing.T) {
	files := frontendFixture()
	app, _ := frontendApp(t, files)
	files["assets/app.js"].Data[0] = 'X'
	files["index.html"].Data = []byte("changed")
	delete(files, "assets/金木犀.svg")
	var workers sync.WaitGroup
	for i := 0; i < 64; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			response, err := app.TestClient().Get("/assets/app.js")
			if err != nil || response.Status() != 200 || response.Body() != "console.log('app');" {
				t.Error(response, err)
			}
		}()
	}
	workers.Wait()
	if response := performRequest(app, "GET", "/", "", nil); response.Body.String() != "<!doctype html><h1>App</h1>" {
		t.Fatal("input mutation changed bundle", response.Body.String())
	}
}

func TestFrontendBundleDirectoryAndUnsafeFiles(t *testing.T) {
	directory := t.TempDir()
	if _, err := createFrontendBundle(filepath.Join(directory, "private-missing")); err == nil || strings.Contains(err.Error(), directory) {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "index.html"), []byte("snapshot"), 0600); err != nil {
		t.Fatal(err)
	}
	bundle, err := createFrontendBundle(directory)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "index.html"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	app := createApplication()
	app.GetResult("/", bundle.Index)
	if response := performRequest(app, "GET", "/", "", nil); response.Body.String() != "snapshot" {
		t.Fatal(response.Body.String())
	}
	files := frontendFixture()
	files["link.js"] = &fstest.MapFile{Mode: fs.ModeSymlink, Data: []byte("private-target")}
	if _, err := createFrontendBundleFromFS(files); err == nil || strings.Contains(err.Error(), "private-target") {
		t.Fatal(err)
	}
	if _, err := createFrontendBundleFromFS(nil); err == nil {
		t.Fatal("nil filesystem accepted")
	}
	if _, err := createFrontendBundleFromFS(fstest.MapFS{}); err == nil {
		t.Fatal("missing index accepted")
	}
}

type brokenFrontendFS struct {
	fs.FS
	mode   string
	closes *int
}

func (f brokenFrontendFS) Open(name string) (fs.File, error) {
	if name == "index.html" && f.mode == "open" {
		return nil, errors.New("private-open")
	}
	file, err := f.FS.Open(name)
	if err != nil || name != "index.html" {
		return file, err
	}
	return &brokenFrontendFile{File: file, mode: f.mode, closes: f.closes}, nil
}

type brokenFrontendFile struct {
	fs.File
	mode   string
	closes *int
}

func (f *brokenFrontendFile) Stat() (fs.FileInfo, error) {
	if f.mode == "stat" {
		return nil, errors.New("private-stat")
	}
	return f.File.Stat()
}
func (f *brokenFrontendFile) Read(p []byte) (int, error) {
	if f.mode == "read" {
		return 0, errors.New("private-read")
	}
	return f.File.Read(p)
}
func (f *brokenFrontendFile) Close() error {
	*f.closes++
	err := f.File.Close()
	if f.mode == "close" {
		return errors.New("private-close")
	}
	return err
}

func TestFrontendBundleReadFailuresAreClosedAndSanitized(t *testing.T) {
	for _, mode := range []string{"open", "stat", "read", "close"} {
		t.Run(mode, func(t *testing.T) {
			closes := 0
			_, err := createFrontendBundleFromFS(brokenFrontendFS{FS: frontendFixture(), mode: mode, closes: &closes})
			if err == nil || strings.Contains(err.Error(), "private-") {
				t.Fatal(err)
			}
			if mode != "open" && closes != 1 {
				t.Fatal("file was not closed", closes)
			}
		})
	}
	if _, err := createFrontendBundleFromFS(os.DirFS(filepath.Join(t.TempDir(), "private-missing"))); err == nil || strings.Contains(err.Error(), "private-missing") {
		t.Fatal(err)
	}
}

func TestFrontendBundleBounds(t *testing.T) {
	t.Run("file", func(t *testing.T) {
		files := fstest.MapFS{"index.html": {Data: bytes.Repeat([]byte{'x'}, 8388608)}}
		if _, err := createFrontendBundleFromFS(files); err != nil {
			t.Fatal(err)
		}
		files["index.html"].Data = append(files["index.html"].Data, 'x')
		if _, err := createFrontendBundleFromFS(files); err == nil {
			t.Fatal("file overflow accepted")
		}
	})
	t.Run("total", func(t *testing.T) {
		files := fstest.MapFS{"index.html": {Data: []byte{}}}
		data := bytes.Repeat([]byte{'x'}, 8388608)
		for i := 0; i < 8; i++ {
			files[fmt.Sprintf("%d.js", i)] = &fstest.MapFile{Data: data}
		}
		if _, err := createFrontendBundleFromFS(files); err != nil {
			t.Fatal(err)
		}
		files["extra.js"] = &fstest.MapFile{Data: []byte{'x'}}
		if _, err := createFrontendBundleFromFS(files); err == nil {
			t.Fatal("total overflow accepted")
		}
	})
	t.Run("count", func(t *testing.T) {
		files := fstest.MapFS{"index.html": {Data: []byte{}}}
		for i := 0; i < 8191; i++ {
			files[fmt.Sprintf("%d.js", i)] = &fstest.MapFile{}
		}
		if _, err := createFrontendBundleFromFS(files); err != nil {
			t.Fatal(err)
		}
		files["extra.js"] = &fstest.MapFile{}
		if _, err := createFrontendBundleFromFS(files); err == nil {
			t.Fatal("file-count overflow accepted")
		}
	})
}

func TestFrontendResultFallbackErrorsAndResponsePreservation(t *testing.T) {
	_, bundle := frontendApp(t, frontendFixture())
	if err := bundle.Index(nil); err == nil {
		t.Fatal("nil context accepted")
	}
	if err := bundle.Serve(nil); err == nil {
		t.Fatal("nil context accepted")
	}
	for _, aborted := range []bool{false, true} {
		app := createApplication()
		app.GetResult("/", func(c *Context) error {
			if aborted {
				c.Abort()
			} else {
				c.Text(202, "owned")
			}
			return bundle.Index(c)
		})
		response := performRequest(app, "GET", "/", "", nil)
		if aborted && response.Body.Len() != 0 || !aborted && (response.Code != 202 || response.Body.String() != "owned") {
			t.Fatal(response.Code, response.Body.String())
		}
	}
	app := createApplication()
	var entry RequestLog
	app.OnRequestLog(func(value RequestLog) { entry = value })
	app.NotFoundResult(func(*Context) error { return errors.New("private-failure") })
	response := performRequest(app, "GET", "/missing", "", nil)
	if response.Code != 500 || strings.Contains(response.Body.String(), "private-") || entry.ErrorCount != 1 {
		t.Fatal(response.Code, response.Body.String(), entry)
	}
	app.OnError(func(c *Context, err error) { c.Text(503, "mapped") })
	response = performRequest(app, "GET", "/missing", "", nil)
	if response.Code != 503 || response.Body.String() != "mapped" {
		t.Fatal(response.Code, response.Body.String())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	native, _ := gin.CreateTestContext(newResponseRecorder())
	native.Request, _ = http.NewRequestWithContext(ctx, "GET", "/", nil)
	if err := bundle.Index(NewContext(native)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// Keep request-writer creation independent from test-client internals.
func newResponseRecorder() http.ResponseWriter {
	return &frontendDiscardWriter{header: make(http.Header)}
}

type frontendDiscardWriter struct{ header http.Header }

func (w *frontendDiscardWriter) Header() http.Header         { return w.header }
func (w *frontendDiscardWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *frontendDiscardWriter) WriteHeader(int)             {}

var _ io.Reader = (*brokenFrontendFile)(nil)

func TestRequestHandlerAdapterPreservesContextAndFailure(t *testing.T) {
	request, _ := sessionContext("")
	failure := errors.New("adapter operation failed")
	calls := 0
	handler := createRequestHandler(func(ctx *Context) error {
		calls++
		if ctx != request {
			t.Fatal("adapter replaced request context")
		}
		return failure
	})
	if err := handler(request); err != failure || calls != 1 {
		t.Fatal("adapter lost error identity or repeated work", err, calls)
	}
}
