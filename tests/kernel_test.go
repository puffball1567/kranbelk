package kranbelk

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestKernelProviderLifecycle(t *testing.T) {
	app := createApplication()
	k := createKernel(app)
	if k.Services() == nil {
		t.Fatal("missing container")
	}
	var events []string
	first := ServiceProvider{Name: "first"}
	first.Register = func(c *Container) error {
		events = append(events, "register:first")
		return singleton(c, "service", nil, func(*ServiceResolver) (*diService, error) {
			events = append(events, "construct")
			return &diService{Name: "ok"}, nil
		})
	}
	first.Boot = func(a *Application, r *ServiceResolver, ctx context.Context) error {
		events = append(events, "boot:first")
		if a != app || ctx.Value("key") != "value" {
			t.Fatal("lost boot context")
		}
		v, e := service(r, "service")
		if e != nil || v.Name != "ok" {
			t.Fatal(v, e)
		}
		a.Get("/", func(c *Context) {
			r, e := c.Services()
			if e != nil {
				t.Fatal(e)
			}
			v, e := service(r, "service")
			if e != nil {
				t.Fatal(e)
			}
			c.Text(200, v.Name)
		})
		return nil
	}
	first.Shutdown = func(ctx context.Context) error { events = append(events, "stop:first"); return ctx.Err() }
	second := ServiceProvider{Name: "second", Register: func(*Container) error { events = append(events, "register:second"); return nil }, Boot: func(*Application, *ServiceResolver, context.Context) error {
		events = append(events, "boot:second")
		return nil
	}, Shutdown: func(context.Context) error { events = append(events, "stop:second"); return nil }}
	if err := k.Add(first); err != nil {
		t.Fatal(err)
	}
	if err := k.Add(second); err != nil {
		t.Fatal(err)
	}
	requireError(t, k.Add(first), "duplicate")
	requireError(t, k.Add(ServiceProvider{Name: " "}), "name")
	started, err := k.Start(context.WithValue(context.Background(), "key", "value"), time.Second)
	if err != nil || started != app {
		t.Fatal(started, err)
	}
	requireError(t, k.Add(ServiceProvider{Name: "late"}), "before kernel")
	_, err = k.Start(context.Background(), time.Second)
	requireError(t, err, "once")
	response, err := app.TestClient().Get("/")
	if err != nil || response.Body() != "ok" {
		t.Fatal(response, err)
	}
	root, _ := k.Services().Resolver()
	if err := k.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := k.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []string{"register:first", "register:second", "construct", "boot:first", "boot:second", "stop:second", "stop:first"}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("events = %v", events)
	}
	_, err = service(root, "service")
	requireError(t, err, "closed")
}

func TestKernelFailureCleanup(t *testing.T) {
	startupFailure := errors.New("startup failed")
	cleanupFailure := errors.New("cleanup failed")
	for _, stage := range []string{"register:first", "register:second", "graph", "factory", "boot:first", "boot:second", "cancel:register", "cancel:boot"} {
		t.Run(stage, func(t *testing.T) {
			k := NewKernel(createApplication())
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var events []string
			for _, name := range []string{"first", "second", "third"} {
				name := name
				p := ServiceProvider{Name: name, Register: func(c *Container) error {
					events = append(events, "register:"+name)
					if stage == "register:"+name {
						return startupFailure
					}
					if name == "first" && stage == "graph" {
						return singleton(c, "broken", []string{"missing"}, valueFactory("broken"))
					}
					if name == "first" && stage == "factory" {
						return singleton(c, "broken", nil, func(*ServiceResolver) (*diService, error) { return nil, startupFailure })
					}
					if name == "first" && stage == "cancel:register" {
						cancel()
					}
					return nil
				}, Boot: func(*Application, *ServiceResolver, context.Context) error {
					events = append(events, "boot:"+name)
					if stage == "boot:"+name {
						return startupFailure
					}
					if name == "first" && stage == "cancel:boot" {
						cancel()
					}
					return nil
				}, Shutdown: func(cleanup context.Context) error {
					events = append(events, "stop:"+name)
					if cleanup.Err() != nil {
						t.Fatal("cleanup inherited canceled startup context")
					}
					return cleanupFailure
				}}
				if err := k.Add(p); err != nil {
					t.Fatal(err)
				}
			}
			_, err := k.Start(ctx, time.Second)
			if err == nil {
				t.Fatal("startup succeeded")
			}
			if !errors.Is(err, cleanupFailure) {
				t.Fatalf("cleanup error lost: %v", err)
			}
			if stage == "graph" {
				requireError(t, err, "unregistered")
			} else if stage == "cancel:register" || stage == "cancel:boot" {
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			} else if !errors.Is(err, startupFailure) {
				t.Fatal(err)
			}
			var entered []string
			var stopped []string
			for _, event := range events {
				if len(event) >= 9 && event[:9] == "register:" {
					entered = append(entered, event[9:])
				}
				if len(event) >= 5 && event[:5] == "stop:" {
					stopped = append(stopped, event[5:])
				}
			}
			for i, name := range stopped {
				if name != entered[len(entered)-1-i] {
					t.Fatalf("cleanup order = %v; registered = %v", stopped, entered)
				}
			}
			if len(stopped) != len(entered) {
				t.Fatal(events)
			}
			if err := k.Shutdown(context.Background()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestKernelGuardsCancellationAndCleanupDeadline(t *testing.T) {
	_, err := NewKernel(nil).Start(context.Background(), time.Second)
	requireError(t, err, "application")
	k := NewKernel(createApplication())
	_, err = k.Start(nil, time.Second)
	requireError(t, err, "context")
	_, err = k.Start(context.Background(), 0)
	requireError(t, err, "positive")
	requireError(t, k.Shutdown(nil), "context")
	requireError(t, k.Shutdown(context.Background()), "not running")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = k.Start(ctx, time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	k = NewKernel(createApplication())
	k.Add(ServiceProvider{Name: "empty"})
	if _, err = k.Start(context.Background(), time.Second); err != nil {
		t.Fatal(err)
	}
	if err = k.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Cancellation from the last register/boot is caught before serving.
	for _, last := range []string{"register", "boot"} {
		k = NewKernel(createApplication())
		ctx, cancel = context.WithCancel(context.Background())
		p := ServiceProvider{Name: "last"}
		if last == "register" {
			p.Register = func(*Container) error { cancel(); return nil }
		} else {
			p.Boot = func(*Application, *ServiceResolver, context.Context) error { cancel(); return nil }
		}
		k.Add(p)
		_, err = k.Start(ctx, time.Second)
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
	// Every shutdown hook is attempted, even after the shared budget expires.
	var events []string
	k = NewKernel(createApplication())
	k.Add(ServiceProvider{Name: "first", Shutdown: func(ctx context.Context) error { events = append(events, "first"); return ctx.Err() }})
	k.Add(ServiceProvider{Name: "second", Shutdown: func(ctx context.Context) error { events = append(events, "second"); <-ctx.Done(); return ctx.Err() }})
	if _, err = k.Start(context.Background(), time.Second); err != nil {
		t.Fatal(err)
	}
	timeout, stop := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer stop()
	err = k.Shutdown(timeout)
	if !errors.Is(err, context.DeadlineExceeded) || !reflect.DeepEqual(events, []string{"second", "first"}) {
		t.Fatal(events, err)
	}
	// Partial startup cleanup has its own deadline and retains both errors.
	expected := errors.New("failed boot")
	k = NewKernel(createApplication())
	k.Add(ServiceProvider{Name: "failure", Boot: func(*Application, *ServiceResolver, context.Context) error { return expected }, Shutdown: func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }})
	_, err = k.Start(context.Background(), 10*time.Millisecond)
	if !errors.Is(err, expected) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	// Concurrent attempts never run hooks twice.
	k = NewKernel(createApplication())
	entered := make(chan struct{})
	release := make(chan struct{})
	k.Add(ServiceProvider{Name: "blocking", Boot: func(*Application, *ServiceResolver, context.Context) error { close(entered); <-release; return nil }})
	result := make(chan error, 1)
	go func() { _, e := k.Start(context.Background(), time.Second); result <- e }()
	<-entered
	_, err = k.Start(context.Background(), time.Second)
	requireError(t, err, "once")
	requireError(t, k.Shutdown(context.Background()), "not running")
	close(release)
	if err = <-result; err != nil {
		t.Fatal(err)
	}
	stopping := make(chan struct{})
	done := make(chan struct{})
	k = NewKernel(createApplication())
	k.Add(ServiceProvider{Name: "stop", Shutdown: func(context.Context) error { close(stopping); <-done; return nil }})
	k.Start(context.Background(), time.Second)
	go func() { result <- k.Shutdown(context.Background()) }()
	<-stopping
	requireError(t, k.Shutdown(context.Background()), "not running")
	close(done)
	if err = <-result; err != nil {
		t.Fatal(err)
	}
}

func TestKernelManagedHTTPDrainAndBudget(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		t.Run(map[bool]string{false: "drain", true: "timeout"}[timeout], func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			app := createApplication()
			kernel := NewKernel(app)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			entered := make(chan struct{})
			release := make(chan struct{})
			handlerDone := make(chan struct{})
			var once sync.Once
			defer once.Do(func() { close(release) })
			app.Get("/slow", func(c *Context) { close(entered); <-release; c.Text(200, "done"); close(handlerDone) })
			var remaining time.Duration
			var hookCanceled error
			kernel.Add(ServiceProvider{Name: "resource", Shutdown: func(c context.Context) error {
				deadline, ok := c.Deadline()
				if !ok {
					t.Error("missing shared deadline")
				}
				remaining = time.Until(deadline)
				hookCanceled = c.Err()
				if !timeout {
					select {
					case <-handlerDone:
					default:
						t.Error("resource closed before drain")
					}
				}
				return c.Err()
			}})
			options := defaultRuntimeOptions()
			options.ShutdownGrace = 500 * time.Millisecond
			if timeout {
				options.ShutdownGrace = 25 * time.Millisecond
			}
			finished := make(chan error, 1)
			go func() { finished <- kernel.ServeUntil(listener, ctx, options) }()
			request := make(chan error, 1)
			go func() {
				response, e := http.Get("http://" + listener.Addr().String() + "/slow")
				if e == nil {
					_, e = io.ReadAll(response.Body)
					response.Body.Close()
				}
				request <- e
			}()
			select {
			case <-entered:
			case <-time.After(2 * time.Second):
				t.Fatal("handler not reached")
			}
			cancel()
			if !timeout {
				time.Sleep(30 * time.Millisecond)
				select {
				case e := <-finished:
					t.Fatalf("stopped before request finished: %v", e)
				default:
				}
				once.Do(func() { close(release) })
			}
			select {
			case err = <-finished:
			case <-time.After(2 * time.Second):
				t.Fatal("kernel shutdown stuck")
			}
			if timeout {
				if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(hookCanceled, context.DeadlineExceeded) {
					t.Fatal(err, hookCanceled)
				}
				if remaining > 0 {
					t.Fatal("provider received a fresh timeout")
				}
				once.Do(func() { close(release) })
			} else if err != nil || remaining <= 0 || remaining >= options.ShutdownGrace {
				t.Fatal(err, remaining)
			}
			select {
			case <-request:
			case <-time.After(time.Second):
				t.Fatal("request stuck")
			}
			select {
			case <-handlerDone:
			case <-time.After(time.Second):
				t.Fatal("handler stuck")
			}
		})
	}
}

func TestKernelServingFailuresAndCanceledHandoff(t *testing.T) {
	k := NewKernel(createApplication())
	options := defaultRuntimeOptions()
	options.Server.Address = ""
	requireError(t, k.RunUntil(context.Background(), options), "address")
	requireError(t, k.ServeUntil(nil, context.Background(), defaultRuntimeOptions()), "listener")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listener.Close()
	stopped := 0
	k = NewKernel(createApplication())
	expected := errors.New("stop failed")
	k.Add(ServiceProvider{Name: "resource", Shutdown: func(context.Context) error { stopped++; return expected }})
	err = k.ServeUntil(listener, context.Background(), defaultRuntimeOptions())
	if err == nil || !errors.Is(err, expected) || stopped != 1 {
		t.Fatal(err, stopped)
	}
	k = NewKernel(createApplication())
	k.Add(ServiceProvider{Name: "bad", Boot: func(*Application, *ServiceResolver, context.Context) error { return expected }})
	if err = k.RunUntil(context.Background(), defaultRuntimeOptions()); !errors.Is(err, expected) {
		t.Fatal(err)
	}
	// Cancellation between successful initialization and Serve must still release resources.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stopped = 0
	lifetimeStopped := false
	err = managedServerUntil(&http.Server{}, ctx, time.Second, func() error { t.Fatal("served canceled context"); return nil }, func() {
		lifetimeStopped = true
	}, func(cleanup context.Context) error {
		stopped++
		if !lifetimeStopped {
			t.Fatal("cleanup started before the lifetime was canceled")
		}
		if cleanup.Err() != nil {
			t.Fatal("cleanup context canceled")
		}
		return expected
	})
	if !errors.Is(err, context.Canceled) || !errors.Is(err, expected) || stopped != 1 {
		t.Fatal(err, stopped)
	}
	// An empty kernel also closes resources on listener startup failure.
	k = NewKernel(createApplication())
	options = defaultRuntimeOptions()
	options.Server.Address = "invalid address"
	if err = k.RunUntil(context.Background(), options); err == nil {
		t.Fatal("bad listen address succeeded")
	}
}

func TestKernelRejectsPreconfiguredRequestScopes(t *testing.T) {
	app := createApplication()
	if err := app.ServiceScopes(NewContainer()); err != nil {
		t.Fatal(err)
	}
	k := NewKernel(app)
	stopped := false
	k.Add(ServiceProvider{Name: "owner", Shutdown: func(context.Context) error { stopped = true; return nil }})
	_, err := k.Start(context.Background(), time.Second)
	requireError(t, err, "already configured")
	if !stopped {
		t.Fatal("provider was not cleaned up")
	}
}
