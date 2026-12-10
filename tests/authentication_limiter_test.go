package kranbelk

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const authLimitSecret = "test-only-key-32-bytes-or-longer!!"

func authLimitRequest(a *Application, ip, subject string) *httptest.ResponseRecorder {
	q := httptest.NewRequest("POST", "/login", nil)
	q.RemoteAddr = net.JoinHostPort(ip, "2345")
	q.Header.Set("X-Test-Subject", subject)
	q.Header.Set("X-Forwarded-For", "203.0.113.99")
	r := httptest.NewRecorder()
	a.Native().ServeHTTP(r, q)
	return r
}

func authLimitApp(t *testing.T, options AuthenticationLimitOptions, store RateLimitStore, secret string, reached *atomic.Int32) *Application {
	t.Helper()
	limiter, err := createAuthenticationLimiter(options, store, secret)
	if err != nil {
		t.Fatal(err)
	}
	a := createApplication()
	a.PostResult("/login", func(c *Context) error {
		allowed, err := limiter.Allow(c, c.Native().Request.Header.Get("X-Test-Subject"))
		if err != nil {
			return err
		}
		if !allowed {
			return nil
		}
		reached.Add(1)
		c.Status(401) // Even failed authentication consumes a budget.
		return nil
	})
	return a
}

func TestAuthenticationLimiterSharedSubjectsIPsAndExpiry(t *testing.T) {
	store := newRateStore(t, 128)
	now := time.Now()
	store.clock = func() time.Time { return now }
	options := defaultAuthenticationLimitOptions("login")
	options.IpLimit, options.SubjectLimit = 3, 2
	options.IpWindow, options.SubjectWindow = time.Minute, 15*time.Minute
	var reached atomic.Int32
	app := authLimitApp(t, options, store.Adapter(), authLimitSecret, &reached)
	for _, input := range []struct {
		ip, subject string
		want        int
	}{
		{"192.0.2.1", "alice", 401}, {"192.0.2.2", "alice", 401},
		{"192.0.2.3", "alice", 429}, // Subject quota follows the account across IPs.
		{"192.0.2.1", "bob", 401}, {"::ffff:192.0.2.1", "carol", 401},
		{"192.0.2.1", "dave", 429}, // IPv4-mapped addresses share the canonical IP key.
	} {
		r := authLimitRequest(app, input.ip, input.subject)
		if r.Code != input.want {
			t.Fatalf("%+v: %d %s", input, r.Code, r.Body.String())
		}
		if r.Code == 429 && (r.Header().Get("Retry-After") == "" || r.Header().Get("Cache-Control") != "no-store" || strings.Contains(r.Body.String(), input.subject)) {
			t.Fatal("unsafe refusal", r.Header(), r.Body.String())
		}
	}
	now = now.Add(time.Minute)
	if r := authLimitRequest(app, "192.0.2.1", "alice"); r.Code != 429 {
		t.Fatal("IP expiry reset subject quota", r.Code)
	}
	now = now.Add(14 * time.Minute)
	if r := authLimitRequest(app, "192.0.2.1", "alice"); r.Code != 401 {
		t.Fatal("expired quota did not recover", r.Code)
	}
	if reached.Load() != 5 {
		t.Fatal("refused request reached password work", reached.Load())
	}
}

func TestAuthenticationLimiterOpaqueBoundedKeysAndSnapshots(t *testing.T) {
	options := defaultAuthenticationLimitOptions("private")
	var records []struct{ namespace, key string }
	store := RateLimitStore{Consume: func(ctx context.Context, policy RateLimitOptions, key string) (*RateLimitDecision, error) {
		if ctx.Value("trace") != "preserved" {
			t.Fatal("lost request context")
		}
		records = append(records, struct{ namespace, key string }{policy.Namespace, key})
		return NewRateLimitDecision(true, 0), nil
	}}
	limiter, err := createAuthenticationLimiter(options, store, authLimitSecret)
	if err != nil {
		t.Fatal(err)
	}
	options.Namespace, options.IpLimit, store.Consume = "mutated", 0, nil
	a := createApplication()
	a.PostResult("/login", func(c *Context) error {
		_, err := limiter.Allow(c, c.Native().Request.Header.Get("X-Test-Subject"))
		return err
	})
	for _, subject := range []string{"alice", "alice", "", strings.Repeat("x", 513), " alice "} {
		q := httptest.NewRequest("POST", "/login", nil).WithContext(context.WithValue(context.Background(), "trace", "preserved"))
		q.RemoteAddr = "192.0.2.1:1234"
		q.Header.Set("X-Test-Subject", subject)
		a.Native().ServeHTTP(httptest.NewRecorder(), q)
	}
	if len(records) != 10 || records[0].namespace != "private/ip" || records[1].namespace != "private/subject" {
		t.Fatal(records)
	}
	mac := hmac.New(sha256.New, []byte(authLimitSecret))
	mac.Write([]byte("kranbelk.authentication:subject:alice"))
	if records[1].key != hex.EncodeToString(mac.Sum(nil)) || records[1].key != records[3].key {
		t.Fatal("unstable or incorrect keyed identity")
	}
	if records[5].key != records[7].key || records[7].key != records[9].key || records[5].key == records[1].key {
		t.Fatal("invalid identities do not share a separate bounded bucket")
	}
	for _, record := range records {
		if len(record.key) != 64 || strings.Contains(record.key, "alice") || strings.Contains(record.key, "192.0.2.1") {
			t.Fatal("identity leaked into quota key", record)
		}
	}
	var count atomic.Int32
	var otherKey string
	other := authLimitApp(t, defaultAuthenticationLimitOptions("private"), RateLimitStore{Consume: func(_ context.Context, p RateLimitOptions, key string) (*RateLimitDecision, error) {
		otherKey = key
		return NewRateLimitDecision(true, 0), nil
	}}, strings.Repeat("b", 32), &count)
	authLimitRequest(other, "192.0.2.1", "alice")
	if otherKey == records[1].key {
		t.Fatal("secret did not separate identity keys")
	}
}

func TestAuthenticationLimiterFailuresStopCredentialWork(t *testing.T) {
	for _, scenario := range []string{"nil", "bad-allow", "bad-deny", "store-error", "second-error", "denied", "cancel", "missing-ip", "committed", "aborted", "store-commits", "store-aborts", "store-cancels"} {
		t.Run(scenario, func(t *testing.T) {
			cause := errors.New("store failed")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			var c *Context
			store := RateLimitStore{Consume: func(context.Context, RateLimitOptions, string) (*RateLimitDecision, error) {
				calls++
				switch scenario {
				case "nil":
					return nil, nil
				case "bad-allow":
					return NewRateLimitDecision(true, time.Second), nil
				case "bad-deny":
					return NewRateLimitDecision(false, 0), nil
				case "store-error":
					return nil, cause
				case "second-error":
					if calls == 2 {
						return nil, cause
					}
				case "denied":
					return NewRateLimitDecision(false, time.Millisecond), nil
				case "store-commits":
					c.Text(202, "kept")
				case "store-aborts":
					c.Native().Abort()
				case "store-cancels":
					cancel()
				}
				return NewRateLimitDecision(true, 0), nil
			}}
			limiter, err := createAuthenticationLimiter(defaultAuthenticationLimitOptions("failure"), store, authLimitSecret)
			if err != nil {
				t.Fatal(err)
			}
			a := createApplication()
			var outcome error
			a.PostResult("/login", func(value *Context) error {
				c = value
				if scenario == "committed" {
					c.Text(202, "kept")
				}
				if scenario == "aborted" {
					c.Native().Abort()
				}
				allowed, err := limiter.Allow(c, "alice")
				outcome = err
				if allowed {
					t.Fatal("failure permitted credential work")
				}
				return err
			})
			q := httptest.NewRequest("POST", "/login", nil).WithContext(ctx)
			if scenario != "missing-ip" {
				q.RemoteAddr = "192.0.2.1:2345"
			} else {
				q.RemoteAddr = ""
			}
			if scenario == "cancel" {
				cancel()
			}
			r := httptest.NewRecorder()
			a.Native().ServeHTTP(r, q)
			if strings.Contains(scenario, "error") && !errors.Is(outcome, cause) {
				t.Fatal("lost storage error", outcome)
			}
			if strings.Contains(scenario, "cancel") && !errors.Is(outcome, context.Canceled) {
				t.Fatal("lost cancellation", outcome)
			}
			if scenario == "denied" && (r.Code != 429 || r.Header().Get("Retry-After") != "1" || calls != 1) {
				t.Fatal(r.Code, r.Header(), calls)
			}
			if strings.Contains(scenario, "commit") && (r.Code != 202 || r.Body.String() != "kept") {
				t.Fatal("replaced committed response", r)
			}
			if (scenario == "committed" || scenario == "aborted" || scenario == "cancel" || scenario == "missing-ip") && calls != 0 {
				t.Fatal("precondition consumed a quota")
			}
			if scenario != "second-error" && calls > 1 {
				t.Fatal("failed first budget reached second")
			}
		})
	}
}

func TestAuthenticationLimiterFactoryAndConcurrentAdmission(t *testing.T) {
	options := defaultAuthenticationLimitOptions("factory")
	store := newRateStore(t, 32)
	for index := 0; index < 9; index++ {
		calls := 0
		o, adapter, secret := options, store.Adapter(), authLimitSecret
		adapter.Consume = func(context.Context, RateLimitOptions, string) (*RateLimitDecision, error) {
			calls++
			return NewRateLimitDecision(true, 0), nil
		}
		switch index {
		case 0:
			o.Namespace = ""
		case 1:
			o.Namespace = strings.Repeat("a", 121)
		case 2:
			o.IpLimit = 0
		case 3:
			o.IpWindow = 0
		case 4:
			o.SubjectLimit = 0
		case 5:
			o.SubjectWindow = 0
		case 6:
			adapter.Consume = nil
		case 7:
			secret = strings.Repeat("a", 31)
		case 8:
			secret = strings.Repeat("a", 1025)
		}
		if _, err := createAuthenticationLimiter(o, adapter, secret); err == nil {
			t.Fatal("invalid configuration accepted", index)
		}
		if calls != 0 {
			t.Fatal("invalid authentication-limit configuration invoked storage", index, calls)
		}
	}
	limiter, err := createAuthenticationLimiter(options, store.Adapter(), authLimitSecret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := limiter.Allow(nil, "alice"); err == nil {
		t.Fatal("nil context accepted")
	}
	options.IpLimit, options.SubjectLimit = 4, 2
	var reached atomic.Int32
	app := authLimitApp(t, options, store.Adapter(), authLimitSecret, &reached)
	var wait sync.WaitGroup
	for i := 0; i < 16; i++ {
		wait.Add(1)
		go func() { defer wait.Done(); authLimitRequest(app, "192.0.2.1", "alice") }()
	}
	wait.Wait()
	if reached.Load() != 2 {
		t.Fatal("concurrent subject admission was not atomic", reached.Load())
	}
	store.Close()
	if r := authLimitRequest(app, "192.0.2.1", "alice"); r.Code != 500 {
		t.Fatal("closed store failed open", r.Code)
	}
}
