package kranbelk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestServerOptionsDefaultsSnapshotAndHandler(t *testing.T) {
	app := NewApplication()
	app.Get("/health", func(ctx *Context) { ctx.Text(200, "healthy") })
	options := defaultServerOptions("127.0.0.1:0")
	if options.Address != "127.0.0.1:0" || options.ReadTimeout != 30*time.Second || options.ReadHeaderTimeout != 5*time.Second || options.WriteTimeout != 30*time.Second || options.IdleTimeout != 60*time.Second || options.MaxHeaderBytes != http.DefaultMaxHeaderBytes {
		t.Fatalf("defaults = %+v", options)
	}
	server, err := app.Server(options)
	if err != nil {
		t.Fatal(err)
	}
	native := server.Native()
	if native.Addr != options.Address || native.ReadTimeout != options.ReadTimeout || native.ReadHeaderTimeout != options.ReadHeaderTimeout || native.WriteTimeout != options.WriteTimeout || native.IdleTimeout != options.IdleTimeout || native.MaxHeaderBytes != options.MaxHeaderBytes || native.Handler == nil {
		t.Fatalf("native server = %+v", native)
	}
	options.Address = "changed"
	options.ReadTimeout = 0
	if native.Addr != "127.0.0.1:0" || native.ReadTimeout != 30*time.Second {
		t.Fatal("server options were not snapshotted")
	}
	response := httptest.NewRecorder()
	native.Handler.ServeHTTP(response, httptest.NewRequest("GET", "/health", nil))
	if response.Code != 200 || response.Body.String() != "healthy" {
		t.Fatalf("handler response = %d %q", response.Code, response.Body.String())
	}
}

func TestServerOptionsConfigurationMatrix(t *testing.T) {
	fields := []struct {
		name string
		set  func(*ServerOptions, int64)
	}{
		{"read", func(o *ServerOptions, n int64) { o.ReadTimeout = time.Duration(n) }},
		{"header", func(o *ServerOptions, n int64) { o.ReadHeaderTimeout = time.Duration(n) }},
		{"write", func(o *ServerOptions, n int64) { o.WriteTimeout = time.Duration(n) }},
		{"idle", func(o *ServerOptions, n int64) { o.IdleTimeout = time.Duration(n) }},
		{"header bytes", func(o *ServerOptions, n int64) { o.MaxHeaderBytes = int(n) }},
	}
	for _, field := range fields {
		for _, value := range []int64{-1, 0, 1} {
			t.Run(fmt.Sprintf("%s/%d", field.name, value), func(t *testing.T) {
				options := defaultServerOptions(":0")
				field.set(&options, value)
				server, err := NewApplication().Server(options)
				if value < 0 {
					if err == nil || server != nil {
						t.Fatal("negative configuration accepted")
					}
					return
				}
				if err != nil || server == nil {
					t.Fatalf("valid configuration rejected: %v", err)
				}
			})
		}
	}
	for _, address := range []string{"", " ", "\t\n", ":0", "127.0.0.1:0", "bad-address"} {
		t.Run("address/"+address, func(t *testing.T) {
			server, err := NewApplication().Server(defaultServerOptions(address))
			if (err != nil) != (strings.TrimSpace(address) == "") {
				t.Fatalf("address %q: %v", address, err)
			}
			if err != nil && server != nil {
				t.Fatal("failed configuration produced server")
			}
		})
	}
}

type failedListener struct {
	problem         error
	accepts, closes int
}

func (l *failedListener) Accept() (net.Conn, error) { l.accepts++; return nil, l.problem }
func (l *failedListener) Close() error              { l.closes++; return nil }
func (l *failedListener) Addr() net.Addr            { return &net.TCPAddr{} }

func TestServerNilGuardsAndUntilConfiguration(t *testing.T) {
	broken := NewServer(nil)
	if broken.Native() != nil {
		t.Fatal("nil native server changed")
	}
	listener := &failedListener{problem: errors.New("listener failure")}
	for _, operation := range []func() error{
		broken.Run,
		func() error { return broken.Serve(listener) },
		func() error { return broken.Shutdown(context.Background()) },
		broken.Close,
		func() error { return broken.RunUntil(context.Background(), time.Second) },
		func() error { return broken.ServeUntil(listener, context.Background(), time.Second) },
	} {
		if err := operation(); err == nil {
			t.Fatal("nil native server accepted")
		}
	}
	if listener.accepts != 0 || listener.closes != 0 {
		t.Fatal("nil server mutated caller listener")
	}
	server, err := NewApplication().Server(defaultServerOptions("bad-address"))
	if err != nil {
		t.Fatal(err)
	}
	if server.Serve(nil) == nil || server.ServeUntil(nil, context.Background(), time.Second) == nil || server.Shutdown(nil) == nil {
		t.Fatal("nil listener/context accepted")
	}
	for _, operation := range []func() error{
		func() error { return server.RunUntil(nil, time.Second) },
		func() error { return server.RunUntil(context.Background(), 0) },
		func() error { return server.RunUntil(context.Background(), -time.Second) },
		func() error { return server.ServeUntil(listener, nil, time.Second) },
		func() error { return server.ServeUntil(listener, context.Background(), 0) },
	} {
		if operation() == nil {
			t.Fatal("invalid lifecycle configuration accepted")
		}
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := server.RunUntil(canceled, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled run = %v", err)
	}
	if err := server.ServeUntil(listener, canceled, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled serve = %v", err)
	}
	if listener.accepts != 0 || listener.closes != 0 {
		t.Fatal("failed preflight took ownership of listener")
	}
	if err := server.Run(); err == nil {
		t.Fatal("bad address accepted, or preflight shut server down")
	}
}

func TestServerTypedNilInterfaceGuards(t *testing.T) {
	server, err := NewApplication().Server(defaultServerOptions("bad-address"))
	if err != nil {
		t.Fatal(err)
	}
	var listener *net.TCPListener
	var stop *nilStopContext
	if server.Serve(listener) == nil || server.ServeUntil(listener, context.Background(), time.Second) == nil {
		t.Fatal("typed nil listener accepted")
	}
	if server.Shutdown(stop) == nil || server.RunUntil(stop, time.Second) == nil {
		t.Fatal("typed nil context accepted")
	}
	validListener := &failedListener{problem: errors.New("accept failed")}
	if server.ServeUntil(validListener, stop, time.Second) == nil || validListener.accepts != 0 {
		t.Fatal("typed nil context began serving")
	}
	if !nilInterface[context.Context](nil) || !nilInterface((*int)(nil)) || !nilInterface(map[string]string(nil)) || !nilInterface([]int(nil)) || !nilInterface((chan int)(nil)) || !nilInterface((func())(nil)) {
		t.Fatal("nil representation not detected")
	}
	if nilInterface(context.Background()) || nilInterface(new(int)) || nilInterface(map[string]string{}) || nilInterface([]int{}) || nilInterface(make(chan int)) || nilInterface(func() {}) {
		t.Fatal("valid representation rejected")
	}
}

type nilStopContext struct{}

func (*nilStopContext) Deadline() (time.Time, bool) { panic("typed nil context must not be accessed") }
func (*nilStopContext) Done() <-chan struct{}       { panic("typed nil context must not be accessed") }
func (*nilStopContext) Err() error                  { panic("typed nil context must not be accessed") }
func (*nilStopContext) Value(any) any               { panic("typed nil context must not be accessed") }

func TestServerStartupFailureAndClosedExitMatrix(t *testing.T) {
	for _, managed := range []bool{false, true} {
		for _, closed := range []bool{false, true} {
			for _, serving := range []bool{false, true} {
				t.Run(fmt.Sprintf("managed=%v/closed=%v/listener=%v", managed, closed, serving), func(t *testing.T) {
					server, err := NewApplication().Server(defaultServerOptions("bad-address"))
					if err != nil {
						t.Fatal(err)
					}
					if closed {
						if err := server.Close(); err != nil {
							t.Fatal(err)
						}
					}
					problem := errors.New("accept failed")
					listener := &failedListener{problem: problem}
					if serving {
						if managed {
							err = server.ServeUntil(listener, context.Background(), time.Second)
						} else {
							err = server.Serve(listener)
						}
					} else if managed {
						err = server.RunUntil(context.Background(), time.Second)
					} else {
						err = server.Run()
					}
					if closed {
						if err != nil {
							t.Fatalf("normal close reported as error: %v", err)
						}
					} else if err == nil || (serving && err != problem) {
						t.Fatalf("startup error = %v", err)
					}
					if serving && listener.closes != 1 {
						t.Fatalf("Serve listener close count = %d", listener.closes)
					}
				})
			}
		}
	}
	if err := serverOperationResult(fmt.Errorf("wrapped: %w", http.ErrServerClosed)); err != nil {
		t.Fatal(err)
	}
}

type closingListener struct {
	net.Listener
	once   sync.Once
	closed chan struct{}
}

type cancelingListener struct {
	cancel  context.CancelFunc
	closed  chan struct{}
	once    sync.Once
	problem error
}

func (l *cancelingListener) Accept() (net.Conn, error) {
	l.cancel()
	<-l.closed
	return nil, net.ErrClosed
}
func (l *cancelingListener) Close() error   { l.once.Do(func() { close(l.closed) }); return l.problem }
func (l *cancelingListener) Addr() net.Addr { return &net.TCPAddr{} }

func TestManagedServerCancellationDuringAcceptAndCloseFailure(t *testing.T) {
	for _, closeFailure := range []bool{false, true} {
		t.Run(fmt.Sprintf("closeFailure=%v", closeFailure), func(t *testing.T) {
			server, err := NewApplication().Server(defaultServerOptions(":0"))
			if err != nil {
				t.Fatal(err)
			}
			stop, cancel := context.WithCancel(context.Background())
			defer cancel()
			listener := &cancelingListener{cancel: cancel, closed: make(chan struct{})}
			if closeFailure {
				listener.problem = errors.New("listener close failed")
			}
			defer listener.Close()
			result := make(chan error, 1)
			go func() { result <- server.ServeUntil(listener, stop, time.Second) }()
			if err := awaitServerResult(t, result); err != listener.problem {
				t.Fatalf("canceled accept result = %v, want %v", err, listener.problem)
			}
			awaitServerEvent(t, listener.closed)
		})
	}
}

func (l *closingListener) Close() error {
	err := l.Listener.Close()
	l.once.Do(func() { close(l.closed) })
	return err
}

func newLifecycleServer(t *testing.T, handler func(*Context)) (*Server, *closingListener, *http.Client) {
	t.Helper()
	app := NewApplication()
	app.Get("/request", handler)
	server, err := app.Server(defaultServerOptions("127.0.0.1:0"))
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tracked := &closingListener{Listener: listener, closed: make(chan struct{})}
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	t.Cleanup(func() { _ = server.Close(); _ = listener.Close(); client.CloseIdleConnections() })
	return server, tracked, client
}

func awaitServerEvent(t *testing.T, event <-chan struct{}) {
	t.Helper()
	select {
	case <-event:
	case <-time.After(3 * time.Second):
		t.Fatal("server event did not occur")
	}
}
func awaitServerResult(t *testing.T, result <-chan error) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal("server operation did not finish")
		return nil
	}
}

func TestServerGracefulShutdownWaitsForActiveRequest(t *testing.T) {
	for _, managed := range []bool{false, true} {
		t.Run(fmt.Sprintf("managed=%v", managed), func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			var releaseOnce sync.Once
			unblock := func() { releaseOnce.Do(func() { close(release) }) }
			defer unblock()
			server, listener, client := newLifecycleServer(t, func(ctx *Context) { close(entered); <-release; ctx.Text(200, "completed") })
			stop, cancel := context.WithCancel(context.Background())
			defer cancel()
			served, stopped, response := make(chan error, 1), make(chan error, 1), make(chan error, 1)
			if managed {
				go func() { stopped <- server.ServeUntil(listener, stop, 2*time.Second) }()
			} else {
				go func() { served <- server.Serve(listener) }()
			}
			go func() {
				result, err := client.Get("http://" + listener.Addr().String() + "/request")
				if err == nil {
					data, readErr := io.ReadAll(result.Body)
					result.Body.Close()
					err = readErr
					if err == nil && (result.StatusCode != 200 || string(data) != "completed") {
						err = fmt.Errorf("response = %d %q", result.StatusCode, data)
					}
				}
				response <- err
			}()
			awaitServerEvent(t, entered)
			if managed {
				cancel()
			} else {
				go func() {
					drain, stopDrain := context.WithTimeout(context.Background(), 2*time.Second)
					defer stopDrain()
					stopped <- server.Shutdown(drain)
				}()
			}
			awaitServerEvent(t, listener.closed)
			select {
			case err := <-stopped:
				t.Fatalf("shutdown returned before active request completed: %v", err)
			default:
			}
			unblock()
			if err := awaitServerResult(t, response); err != nil {
				t.Fatal(err)
			}
			if err := awaitServerResult(t, stopped); err != nil {
				t.Fatal(err)
			}
			if !managed {
				if err := awaitServerResult(t, served); err != nil {
					t.Fatal(err)
				}
			}
			if err := server.Shutdown(context.Background()); err != nil {
				t.Fatal(err)
			}
			if err := server.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestServerShutdownDeadlineAndForcedClose(t *testing.T) {
	for _, managed := range []bool{false, true} {
		t.Run(fmt.Sprintf("managed=%v", managed), func(t *testing.T) {
			entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
			defer close(release)
			server, listener, client := newLifecycleServer(t, func(ctx *Context) {
				close(entered)
				select {
				case <-ctx.Native().Request.Context().Done():
					close(canceled)
				case <-release:
				}
			})
			stop, cancel := context.WithCancel(context.Background())
			defer cancel()
			served, stopped, response := make(chan error, 1), make(chan error, 1), make(chan error, 1)
			if managed {
				go func() { stopped <- server.ServeUntil(listener, stop, 25*time.Millisecond) }()
			} else {
				go func() { served <- server.Serve(listener) }()
			}
			go func() {
				result, err := client.Get("http://" + listener.Addr().String() + "/request")
				if err == nil {
					result.Body.Close()
				}
				response <- err
			}()
			awaitServerEvent(t, entered)
			if managed {
				cancel()
			} else {
				go func() {
					drain, stopDrain := context.WithTimeout(context.Background(), 25*time.Millisecond)
					defer stopDrain()
					stopped <- server.Shutdown(drain)
				}()
			}
			if err := awaitServerResult(t, stopped); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("deadline result = %v", err)
			}
			if !managed {
				select {
				case <-canceled:
					t.Fatal("manual Shutdown forcibly closed active request")
				default:
				}
				if err := server.Close(); err != nil {
					t.Fatal(err)
				}
				if err := awaitServerResult(t, served); err != nil {
					t.Fatal(err)
				}
			}
			awaitServerEvent(t, canceled)
			if err := awaitServerResult(t, response); err == nil {
				t.Fatal("force-closed request unexpectedly succeeded")
			}
		})
	}
}

func TestServerCanceledShutdownContextAndIdleManagedExit(t *testing.T) {
	server, listener, client := newLifecycleServer(t, func(ctx *Context) { ctx.Status(204) })
	stop, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- server.ServeUntil(listener, stop, time.Second) }()
	response, err := client.Get("http://" + listener.Addr().String() + "/request")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	cancel()
	if err := awaitServerResult(t, done); err != nil {
		t.Fatal(err)
	}
	if err := server.Run(); err != nil {
		t.Fatalf("closed server exit = %v", err)
	}
	// A canceled manual context still reports cancellation when work remains.
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	active, activeListener, activeClient := newLifecycleServer(t, func(ctx *Context) { close(entered); <-release })
	served := make(chan error, 1)
	go func() { served <- active.Serve(activeListener) }()
	requestDone := make(chan error, 1)
	go func() {
		r, err := activeClient.Get("http://" + activeListener.Addr().String() + "/request")
		if r != nil {
			r.Body.Close()
		}
		requestDone <- err
	}()
	awaitServerEvent(t, entered)
	canceled, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if err := active.Shutdown(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled shutdown = %v", err)
	}
	if err := active.Close(); err != nil {
		t.Fatal(err)
	}
	if err := awaitServerResult(t, served); err != nil {
		t.Fatal(err)
	}
	_ = awaitServerResult(t, requestDone)
}

func TestServerRealHTTPHeaderTimeoutAndSizeLimit(t *testing.T) {
	var calls atomic.Int64
	server, listener, client := newLifecycleServer(t, func(ctx *Context) { calls.Add(1); ctx.Text(200, "handler") })
	server.Native().ReadHeaderTimeout = 25 * time.Millisecond
	server.Native().MaxHeaderBytes = 128
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	conn, err := net.DialTimeout("tcp", listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, "GET /request HTTP/1.1\r\nHost: example.com\r\n"); err != nil {
		t.Fatal(err)
	}
	if data, err := io.ReadAll(conn); err != nil || calls.Load() != 0 || strings.Contains(string(data), "handler") {
		t.Fatalf("slow header result = %q %v, calls=%d", data, err, calls.Load())
	}
	for _, tc := range []struct{ size, status int }{{16, 200}, {8192, 431}} {
		request, err := http.NewRequest("GET", "http://"+listener.Addr().String()+"/request", nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("X-Large", strings.Repeat("x", tc.size))
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if response.StatusCode != tc.status {
			t.Fatalf("header bytes=%d status=%d", tc.size, response.StatusCode)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("rejected headers reached controller: calls=%d", calls.Load())
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	if err := awaitServerResult(t, done); err != nil {
		t.Fatal(err)
	}
}
