package kranbelk

import (
	"context"
	"errors"
	"html/template"
	"io"
	"math"
	"strings"
	"testing"
)

func TestInputAdapterConfigurationGuards(t *testing.T) {
	app := createApplication()
	app.Post("/input", func(ctx *Context) {
		if _, err := ContextBindJSON(ctx, RequestInput[string]{}); err == nil {
			t.Error("nil input reader accepted")
		}
		if _, err := NewInputSource(ctx, "query", false).JsonDecoder(); err == nil {
			t.Error("query source supplied JSON decoder")
		}
		strict := NewInputSource(ctx, "json", true)
		if err := strict.Finish(); err == nil {
			t.Error("strict JSON reader skipped decoder")
		}
		empty := createRequestInput[int, int](nil, func(v int) (int, error) { return v, nil })
		if _, err := ContextBindJSON(ctx, empty); err == nil {
			t.Error("nil raw reader accepted")
		}
		noConstructor := createRequestInput[int, int](func(*InputSource) (int, error) { return 1, nil }, nil)
		if _, err := ContextBindJSON(ctx, noConstructor); err == nil {
			t.Error("nil constructor accepted")
		}
		ctx.Status(204)
	})
	performRequest(app, "POST", "/input", `{}`, nil)
}

func TestJSONSnapshotFailureBeforeResponseCommit(t *testing.T) {
	app := createApplication()
	app.Get("/snapshot", func(ctx *Context) { ContextJson(ctx, 201, math.NaN()) })
	response := performRequest(app, "GET", "/snapshot", "", nil)
	if response.Code != 500 || strings.Contains(response.Body.String(), "NaN") {
		t.Fatal(response.Code, response.Body.String())
	}
	for _, code := range []int{204, 304} {
		app := createApplication()
		app.Get("/bodyless", func(ctx *Context) { ContextJson(ctx, code, make(chan int)) })
		response := performRequest(app, "GET", "/bodyless", "", nil)
		if response.Code != code || response.Body.Len() != 0 {
			t.Fatal(response.Code, response.Body.String())
		}
	}
}

func TestExplicitViewRendererKeepsTypedGoData(t *testing.T) {
	views := createViewSet()
	compiled, err := template.New("page").Parse(`{{define "page"}}{{.}}{{end}}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := views.AddParsed("custom", compiled, "page"); err != nil {
		t.Fatal(err)
	}
	app := createApplication()
	app.GetResult("/custom", func(ctx *Context) error {
		return views.RenderWith(ctx, 200, "custom", func(compiled *template.Template, layout string, output io.Writer) error {
			return compiled.ExecuteTemplate(output, layout, template.HTML("<b>trusted constant</b>"))
		})
	})
	response := performRequest(app, "GET", "/custom", "", nil)
	if response.Code != 200 || response.Body.String() != "<b>trusted constant</b>" {
		t.Fatal(response.Code, response.Body.String())
	}
	app.GetResult("/nil", func(ctx *Context) error { return views.RenderWith(ctx, 200, "custom", nil) })
	if response := performRequest(app, "GET", "/nil", "", nil); response.Code != 500 {
		t.Fatal(response.Code)
	}
	app.GetResult("/bad-data", func(ctx *Context) error { return ViewSetRender(views, ctx, 200, "custom", make(chan int)) })
	if response := performRequest(app, "GET", "/bad-data", "", nil); response.Code != 500 {
		t.Fatal(response.Code)
	}
}

func TestStoredValueAndDecoderGuards(t *testing.T) {
	if _, err := testserviceValue[string](NewStoredValue()); err == nil {
		t.Fatal("untyped base stored value accepted")
	}
	if _, err := getCachedJSON[int](CacheStore{}, context.Background(), "a", "b", 0, nil); err == nil {
		t.Fatal("nil cache decoder accepted")
	}
	if _, err := takeFormFeedback[int](SessionFlashStore{}, nil, nil, "key", 0, nil); err == nil {
		t.Fatal("nil flash decoder accepted")
	}
	// The reader's original operational error is preserved by staged input.
	source := NewInputSource(NewContext(nil), "unused", false)
	original := errors.New("reader failed")
	input := createRequestInput(func(*InputSource) (int, error) { return 0, original }, func(v int) (int, error) { t.Error("failed read reached constructor"); return v, nil })
	if _, err := input.Read(source); !errors.Is(err, original) {
		t.Fatal(err)
	}
}
