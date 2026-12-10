package kranbelk

import (
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

func viewFiles() fs.FS {
	return fstest.MapFS{
		"shared/layout.html": &fstest.MapFile{Data: []byte(`{{define "layout"}}<!doctype html><html><head><title>{{.Title}}</title></head><body>{{template "header" .}}{{template "body" .}}</body></html>{{end}}`)},
		"shared/header.html": &fstest.MapFile{Data: []byte(`{{define "header"}}<header>Kranbelk</header>{{end}}`)},
		"pages/note.html":    &fstest.MapFile{Data: []byte(`{{define "body"}}<a href="{{.Target}}">{{.Name}}</a>{{end}}`)},
	}
}

func TestViewSetRendersEscapedLayoutAndComponent(t *testing.T) {
	views := NewViewSet()
	if err := views.AddPage("notes.show", viewFiles(), "shared/*.html", "pages/note.html", "layout"); err != nil {
		t.Fatal(err)
	}
	app := NewApplication()
	if err := app.GetNamedResult("notes.show", "/notes/:id", func(ctx *Context) error {
		return ViewSetRender(views, ctx, 200, "notes.show", struct{ Title, Name, Target string }{
			Title:  "<Notes>",
			Name:   "<script>alert(1)</script>",
			Target: "javascript:alert(1)",
		})
	}); err != nil {
		t.Fatal(err)
	}
	path, err := app.UrlFor("notes.show", map[string]string{"id": "42"})
	if err != nil {
		t.Fatal(err)
	}
	response := performRequest(app, http.MethodGet, path, "", nil)
	body := response.Body.String()
	if response.Code != 200 || response.Header().Get("Content-Type") != "text/html; charset=utf-8" ||
		!strings.Contains(body, "<header>Kranbelk</header>") ||
		!strings.Contains(body, "&lt;Notes&gt;") ||
		!strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") ||
		strings.Contains(body, "href=\"javascript:") || strings.Contains(body, "<script>") {
		t.Fatalf("view was not composed and escaped: %d %q %q", response.Code, response.Header().Get("Content-Type"), body)
	}
}

func TestViewSetRegistrationAndRenderFailures(t *testing.T) {
	views := NewViewSet()
	files := viewFiles()
	if err := views.AddPage("bad", nil, "shared/*.html", "pages/note.html", "layout"); err == nil {
		t.Fatal("nil filesystem accepted")
	}
	if err := views.AddPage("bad", files, "shared/*.html", "", "layout"); err == nil {
		t.Fatal("blank page path accepted")
	}
	if err := views.AddPage("bad", files, "shared/*.html", "pages/missing.html", "layout"); err == nil {
		t.Fatal("missing page accepted")
	}
	if err := views.AddPage("bad", files, "shared/*.html", "pages/note.html", "missing"); err == nil {
		t.Fatal("missing layout accepted")
	}
	if err := views.AddParsed("", template.New("layout"), "layout"); err == nil {
		t.Fatal("blank view name accepted")
	}
	if err := views.AddParsed("bad", nil, "layout"); err == nil {
		t.Fatal("nil parsed template accepted")
	}
	if err := views.AddPage("notes.show", files, "shared/*.html", "pages/note.html", "layout"); err != nil {
		t.Fatal(err)
	}
	standalone := fstest.MapFS{
		"standalone.html": &fstest.MapFile{Data: []byte(`{{define "page"}}<p>{{.}}</p>{{end}}`)},
	}
	if err := views.AddPage("standalone", standalone, "", "standalone.html", "page"); err != nil {
		t.Fatal(err)
	}
	if err := views.AddPage("notes.show", files, "shared/*.html", "pages/note.html", "layout"); err == nil {
		t.Fatal("duplicate view name accepted")
	}
	if err := ViewSetRender(views, nil, 200, "notes.show", "data"); err == nil {
		t.Fatal("nil request context accepted")
	}
	app := NewApplication()
	app.GetResult("/missing", func(ctx *Context) error { return ViewSetRender(views, ctx, 200, "missing", "data") })
	app.GetResult("/status", func(ctx *Context) error { return ViewSetRender(views, ctx, 204, "notes.show", "data") })
	app.GetResult("/reset", func(ctx *Context) error { return ViewSetRender(views, ctx, 205, "notes.show", "data") })
	app.GetResult("/standalone", func(ctx *Context) error { return ViewSetRender(views, ctx, 200, "standalone", "<safe>") })
	app.GetResult("/committed", func(ctx *Context) error {
		ctx.Text(202, "already sent")
		return ViewSetRender(views, ctx, 200, "notes.show", "data")
	})
	if response := performRequest(app, http.MethodGet, "/missing", "", nil); response.Code != 500 {
		t.Fatalf("unknown view response = %d", response.Code)
	}
	if response := performRequest(app, http.MethodGet, "/status", "", nil); response.Code != 500 {
		t.Fatalf("bodyless HTML status response = %d", response.Code)
	}
	if response := performRequest(app, http.MethodGet, "/reset", "", nil); response.Code != 500 {
		t.Fatalf("reset-content HTML status response = %d", response.Code)
	}
	if response := performRequest(app, http.MethodGet, "/standalone", "", nil); response.Code != 200 || !strings.Contains(response.Body.String(), "&lt;safe&gt;") {
		t.Fatalf("standalone HTML view = %d %q", response.Code, response.Body.String())
	}
	if response := performRequest(app, http.MethodGet, "/committed", "", nil); response.Code != 202 || response.Body.String() != "already sent" {
		t.Fatalf("committed response was replaced: %d %q", response.Code, response.Body.String())
	}
}

func TestViewSetExecutionFailureDoesNotCommitPartialHTML(t *testing.T) {
	compiled, err := template.New("layout").Funcs(template.FuncMap{
		"fail": func() (string, error) { return "", errors.New("private template failure") },
	}).Parse(`{{define "layout"}}partial HTML {{fail}}{{end}}`)
	if err != nil {
		t.Fatal(err)
	}
	views := NewViewSet()
	if err := views.AddParsed("broken", compiled, "layout"); err != nil {
		t.Fatal(err)
	}
	app := NewApplication()
	app.GetResult("/broken", func(ctx *Context) error { return ViewSetRender(views, ctx, 200, "broken", "data") })
	response := performRequest(app, http.MethodGet, "/broken", "", nil)
	if response.Code != 500 || strings.Contains(response.Body.String(), "partial HTML") || strings.Contains(response.Body.String(), "private template") {
		t.Fatalf("partial or private template output escaped: %d %q", response.Code, response.Body.String())
	}
}

func TestViewSetConcurrentRendering(t *testing.T) {
	views := NewViewSet()
	if err := views.AddPage("notes.show", viewFiles(), "shared/*.html", "pages/note.html", "layout"); err != nil {
		t.Fatal(err)
	}
	app := NewApplication()
	app.GetResult("/notes/:id", func(ctx *Context) error {
		return ViewSetRender(views, ctx, 200, "notes.show", struct{ Title, Name, Target string }{
			Title: "Notes", Name: ctx.Param("id"), Target: "/notes/" + ctx.Param("id"),
		})
	})
	var wait sync.WaitGroup
	results := make(chan error, 32)
	for index := 0; index < 32; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			response := performRequest(app, http.MethodGet, "/notes/42", "", nil)
			if response.Code != 200 || !strings.Contains(response.Body.String(), ">42</a>") {
				results <- errors.New("concurrent view lost request data")
			}
		}()
	}
	wait.Wait()
	close(results)
	for err := range results {
		t.Fatal(err)
	}
}
