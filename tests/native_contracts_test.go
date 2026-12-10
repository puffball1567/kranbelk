package kranbelk

import (
	"context"
	"strings"
	"testing"
)

func TestNativeServiceAndEventContracts(t *testing.T) {
	if err := testSourceContracts(); err != nil {
		t.Fatal(err)
	}
}

func TestGoProjectionCannotManufactureNativeProof(t *testing.T) {
	c := NewContainer()
	key := ServiceKey[string]{Name: "raw-go"}
	if err := ContainerSingleton(c, key, nil, func(*ServiceResolver) (string, error) { return "text", nil }); err != nil {
		t.Fatal(err)
	}
	r, err := c.Resolver()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ServiceResolverGet(r, key); err == nil {
		t.Fatal("unknown Go proof accepted by native storage")
	}
	bus := createEventDispatcher()
	event := EventKey[string]{Name: "raw-go"}
	if err := EventDispatcherOn(bus, event, func(context.Context, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := EventDispatcherDispatch(bus, context.Background(), event, "text"); err == nil {
		t.Fatal("unknown Go proof accepted by listener")
	}
}

func TestStagedNativeRequestInput(t *testing.T) {
	app := testStagedInputApplication()
	for _, body := range []string{`{"name":"partial","count":"bad"}`, `{"name":"unknown","extra":true}`, `{"name":"trailing"} {}`} {
		before := testConstructionCount()
		response := performRequest(app, "POST", "/json", body, nil)
		if response.Code != 400 || testConstructionCount() != before {
			t.Fatalf("invalid JSON constructed native value: %q, %d", body, response.Code)
		}
	}
	response := performRequest(app, "POST", "/json", `{"name":"日本語","count":2}`, nil)
	if response.Code != 201 || !strings.Contains(response.Body.String(), "日本語") {
		t.Fatalf("native JSON: %d %s", response.Code, response.Body.String())
	}
	if response := performRequest(app, "GET", "/query?name=%FF", "", nil); response.Code != 400 {
		t.Fatal("invalid query UTF-8 accepted", response.Code)
	}
	if response := performRequest(app, "GET", "/query?name=Alice", "", nil); response.Code != 200 || response.Body.String() != "Alice" {
		t.Fatal(response.Code, response.Body.String())
	}
	if response := performRequest(app, "GET", "/uri/Alice", "", nil); response.Code != 200 || response.Body.String() != "Alice" {
		t.Fatal(response.Code, response.Body.String())
	}
	if response := performRequest(app, "POST", "/form", "name=Alice", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}); response.Code != 200 {
		t.Fatal(response.Code, response.Body.String())
	}
}
