package kranbelk

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
)

func registration(c *Container, name string, mode Scope, deps []string, factory func(*ServiceResolver) (*diService, error)) error {
	return testContainerRegister(c, ServiceKey[*diService]{Name: name}, ServiceRegistration[*diService]{
		Scope: mode, Dependencies: deps, Factory: factory,
	})
}

func TestUnifiedServiceScopes(t *testing.T) {
	c := NewContainer()
	var sharedCalls, transientCalls atomic.Int32
	if err := registration(c, "shared", ScopeDEFAULT, nil, func(*ServiceResolver) (*diService, error) {
		sharedCalls.Add(1)
		return &diService{Name: "shared"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := registration(c, "fresh", ScopeTRANSIENT, nil, func(*ServiceResolver) (*diService, error) {
		transientCalls.Add(1)
		return &diService{Name: "fresh"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first", "second"} {
		if err := registration(c, name, ScopeDEFAULT, []string{"fresh"}, func(r *ServiceResolver) (*diService, error) {
			first, err := service(r, "fresh")
			if err != nil {
				return nil, err
			}
			second, err := service(r, "fresh")
			if first != second {
				t.Error("one consumer received different transient instances")
			}
			return &diService{Dependency: first}, err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := registration(c, "request", ScopeREQUEST, []string{"shared"}, func(r *ServiceResolver) (*diService, error) {
		dep, err := service(r, "shared")
		return &diService{Dependency: dep}, err
	}); err != nil {
		t.Fatal(err)
	}
	existing := &diService{Name: "existing"}
	if err := testContainerRegister(c, ServiceKey[*diService]{Name: "existing"}, ServiceRegistration[*diService]{Scope: ScopeINSTANCE, Value: NewServiceInstance(existing)}); err != nil {
		t.Fatal(err)
	}
	if err := c.Warmup(); err != nil {
		t.Fatal(err)
	}
	if sharedCalls.Load() != 1 || transientCalls.Load() != 2 {
		t.Fatalf("warmup calls shared=%d transient=%d", sharedCalls.Load(), transientCalls.Load())
	}
	root, _ := c.Resolver()
	resolved, err := testContainerResolve(c, ServiceKey[*diService]{Name: "existing"}, nil, nil)
	if err != nil || func() *diService { value, _ := testserviceValue[*diService](resolved); return value }() != existing {
		t.Fatalf("existing resolution API = %v, %v", resolved, err)
	}
	first, _ := service(root, "first")
	second, _ := service(root, "second")
	if first.Dependency == second.Dependency {
		t.Fatal("different consumers shared a transient")
	}
	freshA, _ := service(root, "fresh")
	freshB, _ := service(root, "fresh")
	if freshA == freshB || transientCalls.Load() != 4 {
		t.Fatal("explicit transient resolution reused an instance")
	}
	a, _ := c.Scope()
	b, _ := c.Scope()
	a1, _ := service(a, "request")
	a2, _ := service(a, "request")
	b1, _ := service(b, "request")
	if a1 != a2 || a1 == b1 || a1.Dependency != b1.Dependency {
		t.Fatal("request or singleton sharing contract failed")
	}
	for _, resolver := range []*ServiceResolver{root, a, b} {
		got, err := service(resolver, "existing")
		if err != nil || got != existing {
			t.Fatalf("existing instance = %v, %v", got, err)
		}
	}
	_, err = service(root, "request")
	requireError(t, err, "requires a scope")
	_, err = testServiceResolverGet(root, ServiceKey[string]{Name: "existing"})
	requireError(t, err, "type mismatch")
	a.Close()
	_, err = service(a, "existing")
	requireError(t, err, "closed")
}

func TestUnifiedRegistrationValidation(t *testing.T) {
	for _, test := range []struct {
		name string
		def  ServiceRegistration[*diService]
		want string
	}{
		{"scope", ServiceRegistration[*diService]{Scope: Scope(99)}, "scope"},
		{"nil factory", ServiceRegistration[*diService]{}, "factory"},
		{"nil instance", ServiceRegistration[*diService]{Scope: ScopeINSTANCE}, "nil"},
		{"instance factory", ServiceRegistration[*diService]{Scope: ScopeINSTANCE, Value: NewServiceInstance(&diService{}), Factory: valueFactory("x")}, "factory"},
		{"instance dependencies", ServiceRegistration[*diService]{Scope: ScopeINSTANCE, Value: NewServiceInstance(&diService{}), Dependencies: []string{"other"}}, "dependencies"},
		{"factory value", ServiceRegistration[*diService]{Scope: ScopeTRANSIENT, Value: NewServiceInstance(&diService{}), Factory: valueFactory("x")}, "instance value"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := NewContainer()
			key := ServiceKey[*diService]{Name: "service"}
			requireError(t, testContainerRegister(c, key, test.def), test.want)
			if err := testContainerRegister(c, key, ServiceRegistration[*diService]{Scope: ScopeINSTANCE, Value: NewServiceInstance(&diService{})}); err != nil {
				t.Fatalf("invalid registration mutated container: %v", err)
			}
		})
	}
	c := NewContainer()
	key := ServiceKey[int]{Name: "zero"}
	if err := testContainerRegister(c, key, ServiceRegistration[int]{Scope: ScopeINSTANCE, Value: NewServiceInstance(0)}); err != nil {
		t.Fatal(err)
	}
	requireError(t, testContainerRegister(c, key, ServiceRegistration[int]{Scope: ScopeINSTANCE, Value: NewServiceInstance(1)}), "duplicate")
	root, _ := c.Resolver()
	value, err := testServiceResolverGet(root, key)
	if err != nil || value != 0 {
		t.Fatalf("zero-valued instance = %d, %v", value, err)
	}
	requireError(t, registration(c, "late", ScopeTRANSIENT, nil, valueFactory("late")), "frozen")
	c.Close()
	requireError(t, testContainerRegister(c, key, ServiceRegistration[int]{Scope: ScopeINSTANCE, Value: NewServiceInstance(0)}), "closed")
	// A typed nil hidden behind an interface is not a usable existing instance.
	typedNil := (*scopeOwnedResource)(nil)
	requireError(t, testContainerRegister(NewContainer(), ServiceKey[io.Closer]{Name: "nil"}, ServiceRegistration[io.Closer]{Scope: ScopeINSTANCE, Value: NewServiceInstance[io.Closer](typedNil)}), "nil")
}

func TestTransientRequestDependenciesAndJobContexts(t *testing.T) {
	for _, outerScope := range []Scope{ScopeDEFAULT, ScopeREQUEST, ScopeTRANSIENT} {
		c := NewContainer()
		var calls atomic.Int32
		registration(c, "request", ScopeREQUEST, nil, func(r *ServiceResolver) (*diService, error) {
			return &diService{Name: r.Context().Value("job").(string)}, nil
		})
		registration(c, "middle", ScopeTRANSIENT, []string{"request"}, func(r *ServiceResolver) (*diService, error) {
			calls.Add(1)
			return service(r, "request")
		})
		registration(c, "outer", outerScope, []string{"middle"}, func(r *ServiceResolver) (*diService, error) { return service(r, "middle") })
		if outerScope == ScopeDEFAULT {
			requireError(t, c.Freeze(), "singleton cannot")
			continue
		}
		root, _ := c.Resolver()
		_, err := service(root, "outer")
		requireError(t, err, "requires a scope")
		if calls.Load() != 0 {
			t.Fatal("scope-dependent factory ran without a scope")
		}
		for _, name := range []string{"first job", "second job"} {
			ctx, cancel := context.WithCancel(context.WithValue(context.Background(), "job", name))
			cancel()
			resolver, _ := c.ScopeFor(ctx)
			got, err := service(resolver, "outer")
			if err != nil || got.Name != name || resolver.Context().Err() != context.Canceled {
				t.Fatalf("job context = %v, %v", got, err)
			}
			resolver.Close()
		}
	}
}

func TestConcurrentTransientConsumers(t *testing.T) {
	c := NewContainer()
	var calls atomic.Int32
	registration(c, "fresh", ScopeTRANSIENT, nil, func(*ServiceResolver) (*diService, error) {
		calls.Add(1)
		return &diService{}, nil
	})
	registration(c, "consumer", ScopeREQUEST, []string{"fresh"}, func(r *ServiceResolver) (*diService, error) {
		var wg sync.WaitGroup
		values := make([]*diService, 16)
		failures := make([]error, len(values))
		for i := range values {
			wg.Add(1)
			go func(i int) { defer wg.Done(); values[i], failures[i] = service(r, "fresh") }(i)
		}
		wg.Wait()
		for i, value := range values {
			if failures[i] != nil || value != values[0] {
				return nil, errors.New("concurrent consumer resolution was not cached")
			}
		}
		return &diService{Dependency: values[0]}, nil
	})
	resolvers := make([]*ServiceResolver, 8)
	values := make([]*diService, len(resolvers))
	var wg sync.WaitGroup
	for i := range resolvers {
		resolvers[i], _ = c.Scope()
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var err error
			values[i], err = service(resolvers[i], "consumer")
			if err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if calls.Load() != int32(len(resolvers)) {
		t.Fatalf("transient calls = %d", calls.Load())
	}
	for i := 1; i < len(values); i++ {
		if values[i] == nil || values[i-1] == nil || values[i].Dependency == values[i-1].Dependency {
			t.Fatal("transient leaked between request consumers")
		}
	}
}

type scopeOwnedResource struct{ closed bool }

func (r *scopeOwnedResource) Close() error { r.closed = true; return nil }

func TestInstanceOwnershipAndTransientFailure(t *testing.T) {
	c := NewContainer()
	owned := &scopeOwnedResource{}
	if err := testContainerRegister(c, ServiceKey[io.Closer]{Name: "resource"}, ServiceRegistration[io.Closer]{Scope: ScopeINSTANCE, Value: NewServiceInstance[io.Closer](owned)}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	expected := errors.New("try again")
	registration(c, "retry", ScopeTRANSIENT, nil, func(*ServiceResolver) (*diService, error) {
		if calls.Add(1) == 1 {
			return nil, expected
		}
		return &diService{}, nil
	})
	registration(c, "nil", ScopeTRANSIENT, nil, func(*ServiceResolver) (*diService, error) { return nil, nil })
	if err := c.Warmup(); err != nil || calls.Load() != 0 {
		t.Fatalf("warmup = %v, calls=%d", err, calls.Load())
	}
	root, _ := c.Resolver()
	_, err := service(root, "retry")
	if !errors.Is(err, expected) {
		t.Fatalf("transient failure = %v", err)
	}
	if _, err = service(root, "retry"); err != nil {
		t.Fatal(err)
	}
	_, err = service(root, "nil")
	requireError(t, err, "returned nil")
	c.Close()
	if owned.closed {
		t.Fatal("container took ownership of an existing resource")
	}
}

func TestTransientFailureIsCachedPerConsumer(t *testing.T) {
	c := NewContainer()
	var calls atomic.Int32
	expected := errors.New("dependency unavailable")
	registration(c, "failure", ScopeTRANSIENT, nil, func(*ServiceResolver) (*diService, error) {
		calls.Add(1)
		return nil, expected
	})
	registration(c, "consumer", ScopeREQUEST, []string{"failure"}, func(r *ServiceResolver) (*diService, error) {
		for i := 0; i < 2; i++ {
			if _, err := service(r, "failure"); !errors.Is(err, expected) {
				return nil, errors.New("transient failure was lost")
			}
		}
		return &diService{}, nil
	})
	for i := 0; i < 2; i++ {
		scope, err := c.Scope()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = service(scope, "consumer"); err != nil {
			t.Fatal(err)
		}
		scope.Close()
	}
	if calls.Load() != 2 {
		t.Fatalf("failed dependency ran %d times, want once per consumer", calls.Load())
	}
}

func TestServiceScopeCloseCancelsOnlyOwnedContext(t *testing.T) {
	parent := context.WithValue(context.Background(), "scope-lifetime", "request")
	container := NewContainer()
	scope, err := container.ScopeFor(parent)
	if err != nil {
		t.Fatal(err)
	}
	if scope.Context().Value("scope-lifetime") != "request" {
		t.Fatal("scope lost context values")
	}
	scope.Close()
	if scope.LifetimeContext().Err() != context.Canceled || parent.Err() != nil {
		t.Fatal("scope did not cancel its owned context independently")
	}
	if scope.Context() != parent {
		t.Fatal("original context identity changed")
	}
	scope.Close()
	root, err := container.Resolver()
	if err != nil || root.LifetimeContext() != context.Background() {
		t.Fatal("root lifetime context changed", err)
	}
}
