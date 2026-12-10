package kranbelk

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var rateOptions = RateLimitOptions{Namespace: "api/read", Limit: 2, Window: time.Minute}

func rateIP(c *Context) (string, error) { return c.ClientIP(), nil }
func rateRequest(a *Application, path, ip string) *httptest.ResponseRecorder {
	q := httptest.NewRequest("GET", path, nil)
	q.RemoteAddr = ip + ":1234"
	r := httptest.NewRecorder()
	a.Native().ServeHTTP(r, q)
	return r
}
func newRateStore(t *testing.T, capacity int) *MemoryRateLimitStore {
	t.Helper()
	s, e := createMemoryRateLimitStore(capacity)
	if e != nil {
		t.Fatal(e)
	}
	return s
}

func TestRateLimitScopeKeysAndSnapshots(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		t.Run(fmt.Sprint(grouped), func(t *testing.T) {
			a := createApplication()
			s := newRateStore(t, 16)
			options := rateOptions
			path := "/items"
			calls := 0
			handler := func(c *Context) { calls++; c.Text(200, "ok") }
			if grouped {
				g := a.Group("/api").Group("/v1")
				if e := g.RateLimit(options, rateIP, s.Adapter()); e != nil {
					t.Fatal(e)
				}
				g.Get(path, handler)
				g.Get("/other", handler)
				path = "/api/v1/items"
				a.Get("/outside", func(c *Context) { c.Status(204) })
			} else {
				if e := a.RateLimit(options, rateIP, s.Adapter()); e != nil {
					t.Fatal(e)
				}
				a.Get(path, handler)
			}
			options.Limit = 100
			options.Namespace = "mutated"
			options.Window = time.Second
			for i, want := range []int{200, 200, 429, 429} {
				r := rateRequest(a, path, "192.0.2.1")
				if r.Code != want {
					t.Fatalf("%d: %d %q", i, r.Code, r.Body.String())
				}
				if want == 429 {
					seconds, e := strconv.Atoi(r.Header().Get("Retry-After"))
					if e != nil || seconds < 1 || seconds > 60 || r.Header().Get("Cache-Control") != "no-store" || r.Body.String() != `{"error":"rate_limit_exceeded"}` {
						t.Fatal(r.Header(), r.Body.String())
					}
				}
			}
			if calls != 2 {
				t.Fatal("rejected request reached handler", calls)
			}
			if r := rateRequest(a, path, "192.0.2.2"); r.Code != 200 {
				t.Fatal("different key affected", r.Code)
			}
			if grouped {
				if rateRequest(a, "/outside", "192.0.2.1").Code != 204 {
					t.Fatal("outside affected")
				}
				if rateRequest(a, "/api/v1/other", "192.0.2.1").Code != 429 {
					t.Fatal("group budget not shared")
				}
				if rateRequest(a, "/unknown", "192.0.2.1").Code != 404 {
					t.Fatal("group limits fallback")
				}
			} else {
				if rateRequest(a, "/unknown", "192.0.2.1").Code != 429 {
					t.Fatal("app fallback bypassed limiter")
				}
			}
		})
	}
}

func TestRateLimitConfigurationAndDecisions(t *testing.T) {
	store := RateLimitStore{Consume: func(context.Context, RateLimitOptions, string) (*RateLimitDecision, error) {
		return NewRateLimitDecision(true, 0), nil
	}}
	for _, o := range []RateLimitOptions{{Limit: 1, Window: time.Second}, {Namespace: " bad", Limit: 1, Window: time.Second}, {Namespace: "é", Limit: 1, Window: time.Second}, {Namespace: strings.Repeat("a", 129), Limit: 1, Window: time.Second}, {Namespace: "a", Limit: 0, Window: time.Second}, {Namespace: "a", Limit: -1, Window: time.Second}, {Namespace: "a", Limit: 1}, {Namespace: "a", Limit: 1, Window: -1}} {
		a := createApplication()
		g := a.Group("/api")
		if a.RateLimit(o, rateIP, store) == nil || g.RateLimit(o, rateIP, store) == nil {
			t.Fatal("invalid options", o)
		}
		a.Get("/", func(c *Context) { c.Status(204) })
		if rateRequest(a, "/", "192.0.2.1").Code != 204 {
			t.Fatal("invalid setup installed middleware")
		}
		if _, e := newRateStore(t, 1).Consume(context.Background(), o, "key"); e == nil {
			t.Fatal("direct store accepted options")
		}
	}
	a := createApplication()
	requireError(t, a.RateLimit(rateOptions, nil, store), "callbacks")
	requireError(t, a.RateLimit(rateOptions, rateIP, RateLimitStore{}), "callbacks")
	for _, capacity := range []int{0, -1} {
		_, e := createMemoryRateLimitStore(capacity)
		requireError(t, e, "capacity")
	}
	_, e := NewMemoryRateLimitStore(0).Consume(context.Background(), rateOptions, "key")
	requireError(t, e, "capacity")
	for _, key := range []string{"", " padded", "padded ", "\t", strings.Repeat("x", 513)} {
		_, e := newRateStore(t, 1).Consume(context.Background(), rateOptions, key)
		requireError(t, e, "key")
		a := createApplication()
		a.RateLimit(rateOptions, func(*Context) (string, error) { return key, nil }, RateLimitStore{Consume: func(context.Context, RateLimitOptions, string) (*RateLimitDecision, error) {
			t.Fatal("invalid key reached store")
			return nil, nil
		}})
		a.Get("/", func(*Context) { t.Fatal("invalid key reached route") })
		if rateRequest(a, "/", "192.0.2.1").Code != 500 {
			t.Fatal("invalid key allowed")
		}
	}
	for _, d := range []*RateLimitDecision{nil, NewRateLimitDecision(true, 1), NewRateLimitDecision(true, -1), NewRateLimitDecision(false, 0), NewRateLimitDecision(false, -1)} {
		a := createApplication()
		a.RateLimit(rateOptions, rateIP, RateLimitStore{Consume: func(context.Context, RateLimitOptions, string) (*RateLimitDecision, error) { return d, nil }})
		a.Get("/", func(*Context) { t.Fatal("invalid decision reached route") })
		r := rateRequest(a, "/", "192.0.2.1")
		if r.Code != 500 || r.Header().Get("Retry-After") != "" {
			t.Fatal(r.Code, r.Header())
		}
	}
	for _, wait := range []time.Duration{1, time.Second, time.Second + 1, time.Duration(math.MaxInt64)} {
		a := createApplication()
		a.RateLimit(rateOptions, rateIP, RateLimitStore{Consume: func(context.Context, RateLimitOptions, string) (*RateLimitDecision, error) {
			return NewRateLimitDecision(false, wait), nil
		}})
		a.Get("/", func(*Context) { t.Fatal("denied reached route") })
		r := rateRequest(a, "/", "192.0.2.1")
		want := wait / time.Second
		if wait%time.Second != 0 {
			want++
		}
		if r.Code != 429 || r.Header().Get("Retry-After") != strconv.FormatInt(int64(want), 10) {
			t.Fatal(wait, r.Code, r.Header())
		}
	}
}

func TestMemoryRateLimitExpiryCapacityAndNamespaces(t *testing.T) {
	now := time.Unix(1000, 0)
	s := newRateStore(t, 3)
	s.clock = func() time.Time { return now }
	ctx := context.Background()
	o := RateLimitOptions{Namespace: "a", Limit: 2, Window: 10 * time.Second}
	consume := func(options RateLimitOptions, key string) *RateLimitDecision {
		t.Helper()
		d, e := s.Consume(ctx, options, key)
		if e != nil {
			t.Fatal(e)
		}
		return d
	}
	if !consume(o, "bc").Allowed() || !consume(o, "bc").Allowed() {
		t.Fatal("early denial")
	}
	now = now.Add(3 * time.Second)
	d := consume(o, "bc")
	if d.Allowed() || d.RetryAfter() != 7*time.Second {
		t.Fatal(d)
	}
	o2 := o
	o2.Namespace = "ab"
	o2.Window = 20 * time.Second
	if !consume(o2, "c").Allowed() {
		t.Fatal("ambiguous namespace/key collision")
	}
	o3 := o
	o3.Namespace = "c"
	o3.Window = 5 * time.Second
	consume(o3, "short")
	_, e := s.Consume(ctx, o, "overflow")
	requireError(t, e, "capacity exhausted")
	// Capacity exhaustion leaves existing counters intact and does not extend expiry.
	now = now.Add(4 * time.Second)
	d = consume(o, "bc")
	if d.RetryAfter() != 3*time.Second {
		t.Fatal("denial extended window", d.RetryAfter())
	}
	_, e = s.Consume(ctx, o, "overflow")
	requireError(t, e, "capacity exhausted")
	now = now.Add(time.Second)
	consume(o, "new") // exact short-key expiry frees capacity
	now = now.Add(2 * time.Second)
	if !consume(o, "bc").Allowed() {
		t.Fatal("exact expiry did not reset")
	}
	d = consume(o2, "c")
	if !d.Allowed() {
		t.Fatal("live bucket lost during cleanup")
	}
	d = consume(o2, "c")
	if d.Allowed() || d.RetryAfter() != 13*time.Second {
		t.Fatal("mixed expiry invalid", d.RetryAfter())
	}
	changed := o
	changed.Limit++
	_, e = s.Consume(ctx, changed, "bc")
	requireError(t, e, "conflicts")
	changed = o
	changed.Window++
	_, e = s.Consume(ctx, changed, "bc")
	requireError(t, e, "conflicts")
	now = now.Add(time.Minute)
	if !consume(changed, "bc").Allowed() {
		t.Fatal("expired policy not replaceable")
	}
	s.Close()
	s.Close()
	_, e = s.Consume(ctx, o, "bc")
	requireError(t, e, "closed")
}

func TestMemoryRateLimitConcurrentQuota(t *testing.T) {
	s := newRateStore(t, 32)
	o := rateOptions
	o.Limit = 17
	o.Window = time.Hour
	var accepted, denied atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 128; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, e := s.Consume(context.Background(), o, "same")
			if e != nil {
				t.Error(e)
				return
			}
			if d.Allowed() {
				accepted.Add(1)
			} else {
				denied.Add(1)
			}
		}()
	}
	wg.Wait()
	if accepted.Load() != 17 || denied.Load() != 111 {
		t.Fatal(accepted.Load(), denied.Load())
	}
	var capacityAccepted, capacityFailed atomic.Int64
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			other := o
			other.Namespace = "other"
			d, e := s.Consume(context.Background(), other, fmt.Sprint(i))
			if e != nil {
				if !strings.Contains(e.Error(), "capacity") {
					t.Error(e)
				}
				capacityFailed.Add(1)
			} else {
				if !d.Allowed() {
					t.Error("new identity denied")
				}
				capacityAccepted.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if capacityAccepted.Load() != 31 || capacityFailed.Load() != 1 {
		t.Fatal(capacityAccepted.Load(), capacityFailed.Load())
	}

}

type rateWaitingContext struct {
	context.Context
	entered chan struct{}
	once    sync.Once
}

func (c *rateWaitingContext) Err() error {
	err := c.Context.Err()
	c.once.Do(func() { close(c.entered) })
	return err
}
func TestRateLimitCancellationAndOperationalFailures(t *testing.T) {
	s := newRateStore(t, 1)
	_, e := s.Consume(nil, rateOptions, "key")
	requireError(t, e, "context")
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	_, e = s.Consume(canceled, rateOptions, "key")
	if !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	parent, stop := context.WithCancel(context.Background())
	waiting := &rateWaitingContext{Context: parent, entered: make(chan struct{})}
	result := make(chan error, 1)
	s.mutex.Lock()
	go func() { _, e := s.Consume(waiting, rateOptions, "key"); result <- e }()
	<-waiting.entered
	stop()
	s.mutex.Unlock()
	if e := <-result; !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if len(s.buckets) != 0 {
		t.Fatal("canceled request consumed budget")
	}
	for _, failure := range []string{"key", "store", "canceled", "deadline"} {
		a := createApplication()
		keyCalls, storeCalls, errorCalls := 0, 0, 0
		a.OnError(func(c *Context, e error) { errorCalls++; c.Text(503, "unavailable") })
		if failure == "deadline" {
			a.RequestTimeout(10 * time.Millisecond)
		}
		a.RateLimit(rateOptions, func(c *Context) (string, error) {
			keyCalls++
			if failure == "key" {
				return "", errors.New("private identity detail")
			}
			return "identity", nil
		}, RateLimitStore{Consume: func(ctx context.Context, o RateLimitOptions, key string) (*RateLimitDecision, error) {
			storeCalls++
			if ctx.Value(requestContextKey{}) != "value" {
				t.Error("lost context values")
			}
			if failure == "deadline" {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return nil, errors.New("private store detail")
		}})
		a.Get("/", func(*Context) { t.Fatal("failure reached route") })
		ctx := context.WithValue(context.Background(), requestContextKey{}, "value")
		if failure == "canceled" {
			ctx = canceled
		}
		r := httptest.NewRecorder()
		a.Native().ServeHTTP(r, httptest.NewRequest("GET", "/", nil).WithContext(ctx))
		wantStatus, wantErrors := 503, 1
		if failure == "deadline" {
			wantStatus, wantErrors = 504, 0
		}
		if r.Code != wantStatus || errorCalls != wantErrors || strings.Contains(r.Body.String(), "private") {
			t.Fatal(failure, r.Code, r.Body.String(), errorCalls)
		}
		if failure == "canceled" && keyCalls != 0 {
			t.Fatal("canceled key callback")
		}
		if failure == "key" && storeCalls != 0 {
			t.Fatal("store after key failure")
		}
	}
}

func TestRateLimitCommittedResponsesAndCallbackAborts(t *testing.T) {
	for _, stage := range []string{"before", "key", "store", "key-error", "store-error"} {
		a := createApplication()
		calls := 0
		if stage == "before" {
			a.Use(func(c *Context) { c.Text(202, "kept") })
		}
		a.RateLimit(rateOptions, func(c *Context) (string, error) {
			calls++
			if strings.HasPrefix(stage, "key") {
				c.Text(202, "kept")
				if stage == "key-error" {
					return "", errors.New("failure")
				}
			}
			return "key", nil
		}, RateLimitStore{Consume: func(ctx context.Context, o RateLimitOptions, key string) (*RateLimitDecision, error) {
			calls++
			return NewRateLimitDecision(false, time.Second), nil
		}})
		// A store adapter may be app-owned and can retain its request Context; verify preservation.
		if strings.HasPrefix(stage, "store") {
			var active *Context
			a = createApplication()
			a.RateLimit(rateOptions, func(c *Context) (string, error) { active = c; calls++; return "key", nil }, RateLimitStore{Consume: func(context.Context, RateLimitOptions, string) (*RateLimitDecision, error) {
				calls++
				active.Text(202, "kept")
				if stage == "store-error" {
					return nil, errors.New("failure")
				}
				return NewRateLimitDecision(false, 0), nil
			}})
		}
		a.Get("/", func(*Context) { t.Fatal("committed request reached route") })
		r := rateRequest(a, "/", "192.0.2.1")
		if r.Code != 202 || r.Body.String() != "kept" || r.Header().Get("Retry-After") != "" {
			t.Fatal(stage, r.Code, r.Body.String(), r.Header())
		}
		if stage == "before" && calls != 0 {
			t.Fatal("callbacks after commit")
		}
	}
	for _, stage := range []string{"key", "store"} {
		a := createApplication()
		var active *Context
		a.RateLimit(rateOptions, func(c *Context) (string, error) {
			active = c
			if stage == "key" {
				c.Abort()
			}
			return "key", nil
		}, RateLimitStore{Consume: func(context.Context, RateLimitOptions, string) (*RateLimitDecision, error) {
			if stage == "key" {
				t.Fatal("store after abort")
			}
			active.Abort()
			return NewRateLimitDecision(true, 0), nil
		}})
		a.Get("/", func(*Context) { t.Fatal("route after abort") })
		if r := rateRequest(a, "/", "192.0.2.1"); r.Code != 200 || r.Body.Len() != 0 {
			t.Fatal(r.Code, r.Body.String())
		}
	}
}

func TestRateLimitAuthenticationCORSAndObservability(t *testing.T) {
	a := createApplication()
	a.SecurityHeaders(defaultSecurityHeadersOptions())
	a.RequestIDs(false)
	a.Cors(defaultCORSOptions([]string{"https://web.example"}))
	a.TrustedProxies(nil)
	var logs []RequestLog
	a.OnRequestLog(func(entry RequestLog) { logs = append(logs, entry) })
	s := newRateStore(t, 8)
	g := a.Group("/api")
	if e := testRouteGroupAuthenticate(g, authKey, authOptions, func(c *Context) (*authUser, error) {
		name, e := c.BearerToken()
		if e != nil {
			return nil, e
		}
		return &authUser{Name: name}, nil
	}); e != nil {
		t.Fatal(e)
	}
	o := rateOptions
	o.Limit = 1
	g.RateLimit(o, func(c *Context) (string, error) {
		u, e := testContextPrincipal(c, authKey)
		if e != nil {
			return "", e
		}
		return u.Name, nil
	}, s.Adapter())
	g.Get("/items", func(c *Context) { c.Text(200, "ok") })
	preflight := http.Header{"Origin": {"https://web.example"}, "Access-Control-Request-Method": {"GET"}}
	if r := corsRequest(a, "OPTIONS", "/api/items", preflight); r.Code != 204 || len(s.buckets) != 0 {
		t.Fatal("preflight consumed budget", r.Code)
	}
	h := http.Header{"Origin": {"https://web.example"}}
	if r := corsRequest(a, "GET", "/api/items", h); r.Code != 401 || len(s.buckets) != 0 {
		t.Fatal("anonymous consumed account budget", r.Code)
	}
	h.Set("Authorization", "Bearer alice")
	if corsRequest(a, "GET", "/api/items", h).Code != 200 {
		t.Fatal("first account request")
	}
	r := corsRequest(a, "GET", "/api/items", h)
	if r.Code != 429 || r.Header().Get("Access-Control-Allow-Origin") != "https://web.example" || r.Header().Get("X-Content-Type-Options") != "nosniff" || r.Header().Get("X-Request-ID") == "" {
		t.Fatal(r.Code, r.Header())
	}
	last := logs[len(logs)-1]
	if last.Status != 429 || last.ErrorCount != 0 || last.Bytes != r.Body.Len() {
		t.Fatal(last)
	}
	h.Set("Authorization", "Bearer bob")
	if corsRequest(a, "GET", "/api/items", h).Code != 200 {
		t.Fatal("account isolation")
	}
}

func TestRateLimitTestClientIPAndProxyTrust(t *testing.T) {
	a := createApplication()
	a.Get("/", func(c *Context) { c.Text(200, c.ClientIP()) })
	client := a.TestClient()
	r, e := client.Get("/")
	if e != nil || r.Body() != "" {
		t.Fatal("default peer changed", r, e)
	}
	for _, pair := range [][2]string{{"192.0.2.1", "192.0.2.1"}, {"2001:db8::1", "2001:db8::1"}, {"::ffff:192.0.2.2", "192.0.2.2"}} {
		configured, e := client.FromIP(pair[0])
		if e != nil || configured != client {
			t.Fatal(configured, e)
		}
		r, e = client.Request("GET", "/", "", map[string]string{"X-Forwarded-For": "203.0.113.1"})
		if e != nil || r.Body() != pair[1] {
			t.Fatal(r, e)
		}
	}
	for _, invalid := range []string{"", "localhost", "192.0.2.1:80", " 192.0.2.1", "[::1]", "192.0.2.1/24"} {
		_, e = client.FromIP(invalid)
		requireError(t, e, "IP")
		r, e = client.Get("/")
		if e != nil || r.Body() != "192.0.2.2" {
			t.Fatal("invalid IP changed client", r, e)
		}
	}
	for _, trusted := range []bool{false, true} {
		a := createApplication()
		if trusted {
			a.TrustedProxies([]string{"192.0.2.1"})
		}
		s := newRateStore(t, 4)
		o := rateOptions
		o.Limit = 1
		a.RateLimit(o, rateIP, s.Adapter())
		a.Get("/", func(c *Context) { c.Status(204) })
		client, _ := a.TestClient().FromIP("192.0.2.1")
		for i, forwarded := range []string{"203.0.113.1", "203.0.113.2"} {
			r, e := client.Request("GET", "/", "", map[string]string{"X-Forwarded-For": forwarded})
			want := 204
			if !trusted && i == 1 {
				want = 429
			}
			if e != nil || r.Status() != want {
				t.Fatal(trusted, i, r, e)
			}
		}
	}
}
