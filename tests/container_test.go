package kranbelk

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func singleton(c *Container, name string, deps []string, factory func(*ServiceResolver) (*diService, error)) error {
	return testContainerSingleton(c, ServiceKey[*diService]{Name: name}, deps, factory)
}
func scoped(c *Container, name string, deps []string, factory func(*ServiceResolver) (*diService, error)) error {
	return testContainerScoped(c, ServiceKey[*diService]{Name: name}, deps, factory)
}
func service(r *ServiceResolver, name string) (*diService, error) {
	return testServiceResolverGet(r, ServiceKey[*diService]{Name: name})
}
func valueFactory(name string) func(*ServiceResolver) (*diService, error) {
	return func(*ServiceResolver) (*diService, error) { return &diService{Name: name}, nil }
}
func requireError(t *testing.T, err error, text string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), text) {
		t.Fatalf("error = %v, want %q", err, text)
	}
}

func TestContainerRegistrationAndGraphValidation(t *testing.T) {
	for _, name := range []string{"", " ", " padded"} {
		c := NewContainer()
		requireError(t, singleton(c, name, nil, valueFactory(name)), "name")
	}
	c := NewContainer()
	requireError(t, singleton(c, "nil", nil, nil), "factory")
	for _, deps := range [][]string{{""}, {" padded"}, {"same", "same"}} {
		requireError(t, singleton(c, "invalid", deps, valueFactory("invalid")), "dependency")
	}
	if err := singleton(c, "one", nil, valueFactory("one")); err != nil {
		t.Fatal(err)
	}
	requireError(t, singleton(c, "one", nil, valueFactory("duplicate")), "duplicate")
	if _, err := service(NewServiceResolver(c, nil, nil, false, nil), "one"); err == nil {
		t.Fatal("resolution before freeze succeeded")
	}
	if err := c.Freeze(); err != nil {
		t.Fatal(err)
	}
	if err := c.Freeze(); err != nil {
		t.Fatal(err)
	}
	requireError(t, singleton(c, "late", nil, valueFactory("late")), "frozen")
	r, _ := c.Resolver()
	_, err := service(r, "missing")
	requireError(t, err, "unregistered")
	_, err = testServiceResolverGet(r, ServiceKey[string]{Name: "one"})
	requireError(t, err, "type mismatch")
	_, err = service(NewServiceResolver(nil, nil, nil, false, nil), "one")
	requireError(t, err, "no container")
	c.closeForTest(t)
	_, err = service(r, "one")
	requireError(t, err, "closed")
	_, err = c.Scope()
	requireError(t, err, "closed")
	_, err = c.Resolver()
	requireError(t, err, "closed")
	requireError(t, c.Warmup(), "closed")
	requireError(t, singleton(c, "late", nil, valueFactory("late")), "closed")

	for _, test := range []struct {
		name  string
		scope bool
		deps  []string
		want  string
	}{
		{"missing", false, []string{"absent"}, "unregistered"},
		{"self", false, []string{"self"}, "circular"},
		{"first", false, []string{"second"}, "circular"},
		{"singleton", false, []string{"request"}, "singleton cannot"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := NewContainer()
			if err := singleton(c, test.name, test.deps, valueFactory(test.name)); err != nil {
				t.Fatal(err)
			}
			if test.name == "first" {
				singleton(c, "second", []string{"first"}, valueFactory("second"))
			}
			if test.name == "singleton" {
				scoped(c, "request", nil, valueFactory("request"))
			}
			requireError(t, c.Freeze(), test.want)
		})
	}
	// A missing registration can be supplied after failed validation.
	c = NewContainer()
	deps := []string{"base"}
	singleton(c, "outer", deps, func(r *ServiceResolver) (*diService, error) {
		v, e := service(r, "base")
		return &diService{Name: "outer", Dependency: v}, e
	})
	deps[0] = "mutated"
	requireError(t, c.Freeze(), "base")
	singleton(c, "base", nil, valueFactory("base"))
	if err := c.Warmup(); err != nil {
		t.Fatal(err)
	}
	r, _ = c.Resolver()
	got, err := service(r, "outer")
	if err != nil || got.Dependency.Name != "base" {
		t.Fatalf("dependency = %v, %v", got, err)
	}
}
func (c *Container) closeForTest(t *testing.T) { t.Helper(); c.Close(); c.Close() }

func TestContainerLifetimesAndConcurrentResolution(t *testing.T) {
	c := NewContainer()
	var sharedCalls, scopeCalls atomic.Int32
	singleton(c, "shared", nil, func(*ServiceResolver) (*diService, error) { sharedCalls.Add(1); return &diService{Name: "shared"}, nil })
	scoped(c, "request", []string{"shared"}, func(r *ServiceResolver) (*diService, error) {
		scopeCalls.Add(1)
		v, e := service(r, "shared")
		return &diService{Name: "request", Dependency: v}, e
	})
	root, _ := c.Resolver()
	_, err := service(root, "request")
	requireError(t, err, "requires a scope")
	if root.Context() != context.Background() {
		t.Fatal("root context is not Background")
	}
	if _, err = c.ScopeFor(nil); err == nil {
		t.Fatal("nil scope context accepted")
	}
	root.Close() // Closing the unscoped view does not close its container.
	scopes := make([]*ServiceResolver, 8)
	for i := range scopes {
		scopes[i], err = c.Scope()
		if err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	values := make([]*diService, 64)
	failures := make([]error, 64)
	for i := range values {
		wg.Add(1)
		go func(i int) { defer wg.Done(); values[i], failures[i] = service(scopes[i%8], "request") }(i)
	}
	wg.Wait()
	for i, v := range values {
		if failures[i] != nil {
			t.Fatal(failures[i])
		}
		if v != values[i%8] {
			t.Fatal("scope instance was duplicated")
		}
		if v.Dependency != values[0].Dependency {
			t.Fatal("singleton was duplicated")
		}
	}
	if sharedCalls.Load() != 1 || scopeCalls.Load() != 8 {
		t.Fatalf("calls = %d, %d", sharedCalls.Load(), scopeCalls.Load())
	}
	for i := 1; i < 8; i++ {
		if values[0] == values[i] {
			t.Fatal("request instances leaked between scopes")
		}
	}
	if scopes[0].Context() != context.Background() {
		t.Fatal("default scope context")
	}
	scopes[0].Close()
	scopes[0].Close()
	_, err = service(scopes[0], "shared")
	requireError(t, err, "closed")
	if _, err = service(scopes[1], "request"); err != nil {
		t.Fatal(err)
	}
}

func TestServiceFactoryFailureAndResolutionGuards(t *testing.T) {
	expected := errors.New("factory failed")
	c := NewContainer()
	calls := 0
	singleton(c, "failure", nil, func(*ServiceResolver) (*diService, error) { calls++; return nil, expected })
	singleton(c, "nil", nil, func(*ServiceResolver) (*diService, error) { return nil, nil })
	singleton(c, "hidden", nil, func(r *ServiceResolver) (*diService, error) { return service(r, "nil") })
	r, _ := c.Resolver()
	for i := 0; i < 2; i++ {
		_, err := service(r, "failure")
		if !errors.Is(err, expected) {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("failed constructor called %d times", calls)
	}
	_, err := service(r, "nil")
	requireError(t, err, "returned nil")
	_, err = service(r, "hidden")
	requireError(t, err, "undeclared")
	requireError(t, c.Warmup(), "factory failed")
	restricted := NewServiceResolver(c, nil, []string{"failure"}, true, []string{"failure"})
	_, err = service(restricted, "failure")
	requireError(t, err, "circular service resolution")
	// Defensive guards for invalid native Gin values and incomplete factories.
	_, err = testserviceValue[string](nil)
	requireError(t, err, "invalid")
	_, err = testserviceValue[string](storeValue(42))
	requireError(t, err, "invalid")
	_, err = testserviceValue[*diService](storeValue((*diService)(nil)))
	requireError(t, err, "invalid")
	cell := NewServiceCell()
	_, err = cell.Resolve(func() (*StoredValue, error) { return nil, nil })
	requireError(t, err, "did not complete")
}

func TestRequestServiceScopes(t *testing.T) {
	app := createApplication()
	requireError(t, app.ServiceScopes(nil), "nil")
	broken := NewContainer()
	singleton(broken, "broken", []string{"missing"}, valueFactory("broken"))
	requireError(t, app.ServiceScopes(broken), "unregistered")
	app.Get("/absent", func(ctx *Context) { _, err := ctx.Services(); requireError(t, err, "not configured"); ctx.Status(204) })
	for _, value := range []interface{}{nil, "wrong", (*ServiceResolver)(nil)} {
		other := createApplication()
		other.Get("/wrong", func(ctx *Context) {
			ctx.Native().Set("kranbelk.services", value)
			_, err := ctx.Services()
			requireError(t, err, "scope")
			ctx.Status(204)
		})
		response, err := other.TestClient().Get("/wrong")
		if err != nil || response.Status() != 204 {
			t.Fatal(err)
		}
	}
	response, err := app.TestClient().Get("/absent")
	if err != nil || response.Status() != 204 {
		t.Fatal(err)
	}
	app = createApplication()
	c := NewContainer()
	var count atomic.Int32
	scoped(c, "request", nil, func(*ServiceResolver) (*diService, error) { return &diService{Name: fmt.Sprint(count.Add(1))}, nil })
	if err := app.ServiceScopes(c); err != nil {
		t.Fatal(err)
	}
	requireError(t, app.ServiceScopes(c), "already configured")
	var saved *ServiceResolver
	app.GetResult("/scope", func(ctx *Context) error {
		r, e := ctx.Services()
		if e != nil {
			return e
		}
		saved = r
		v, e := service(r, "request")
		if e != nil {
			return e
		}
		same, e := service(r, "request")
		if v != same {
			t.Fatal("not cached")
		}
		ctx.Text(200, v.Name)
		return e
	})
	first, _ := app.TestClient().Get("/scope")
	second, _ := app.TestClient().Get("/scope")
	if first.Body() == second.Body() {
		t.Fatal("scope leaked")
	}
	_, err = service(saved, "request")
	requireError(t, err, "closed")
	// The scope is invalidated on errors and panic recovery too.
	for _, path := range []string{"/error", "/panic"} {
		app.GetResult(path, func(ctx *Context) error {
			saved, _ = ctx.Services()
			if path == "/panic" {
				panic("panic")
			}
			return errors.New("error")
		})
		response, err = app.TestClient().Get(path)
		if err != nil || response.Status() != 500 {
			t.Fatalf("response = %v, %v", response, err)
		}
		_, err = service(saved, "request")
		requireError(t, err, "closed")
	}
}

func TestScopedFactoryContextAndFailureCaching(t *testing.T) {
	c := NewContainer()
	expected := errors.New("scoped failure")
	var calls atomic.Int32
	scoped(c, "failure", nil, func(r *ServiceResolver) (*diService, error) {
		calls.Add(1)
		if r.Context().Value("key") != "value" {
			t.Fatal("scope context lost")
		}
		return nil, expected
	})
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), "key", "value"))
	defer cancel()
	for i := 0; i < 2; i++ {
		r, err := c.ScopeFor(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if r.Context() != ctx {
			t.Fatal("context identity lost")
		}
		for n := 0; n < 2; n++ {
			_, err := service(r, "failure")
			if !errors.Is(err, expected) {
				t.Fatal(err)
			}
		}
		r.Close()
	}
	if calls.Load() != 2 {
		t.Fatalf("constructor calls = %d", calls.Load())
	}
	cancel()
	r, _ := c.ScopeFor(ctx)
	if !errors.Is(r.Context().Err(), context.Canceled) {
		t.Fatal("cancellation lost")
	}
}
