package kranbelk

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func mailLimitFixture(t *testing.T, options MailDeliveryLimitOptions) (*MailDeliveryLimiter, *MemoryRateLimitStore) {
	t.Helper()
	store, err := createMemoryRateLimitStore(1000)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	limiter, err := createMailDeliveryLimiter(options, store.Adapter(), strings.Repeat("s", 32))
	if err != nil {
		t.Fatal(err)
	}
	return limiter, store
}
func TestMailDeliveryAccountDestinationAndTotalBudgets(t *testing.T) {
	for _, axis := range []string{"account", "destination", "total"} {
		t.Run(axis, func(t *testing.T) {
			options := defaultMailDeliveryLimitOptions("mail/confirmation")
			options.AccountLimit = 100
			options.DestinationLimit = 100
			options.TotalLimit = 100
			switch axis {
			case "account":
				options.AccountLimit = 1
			case "destination":
				options.DestinationLimit = 1
			case "total":
				options.TotalLimit = 1
			}
			limiter, store := mailLimitFixture(t, options)
			now := time.Now()
			store.clock = func() time.Time { return now }
			first, err := limiter.Consume(context.Background(), "Alice", "First Name <USER@EXAMPLE.TEST>")
			if err != nil || !first.Allowed() || first.RetryAfter() != 0 {
				t.Fatal(first, err)
			}
			subject, address := "Bob", "different@example.test"
			if axis == "account" {
				subject = "Alice"
			}
			if axis == "destination" {
				address = "user@example.test"
			}
			second, err := limiter.Consume(context.Background(), subject, address)
			if err != nil || second.Allowed() || second.RetryAfter() <= 0 {
				t.Fatal("budget or mailbox folding bypassed", err)
			}
			now = now.Add(time.Hour)
			after, err := limiter.Consume(context.Background(), subject, address)
			if err != nil || !after.Allowed() {
				t.Fatal("exact window expiry did not renew budget", err)
			}
		})
	}
}
func TestMailDeliveryReservationsAreKeyedOrderedAndNeverRefunded(t *testing.T) {
	var namespaces, keys []string
	cause := errors.New("private quota outage")
	store := RateLimitStore{Consume: func(ctx context.Context, options RateLimitOptions, key string) (*RateLimitDecision, error) {
		namespaces = append(namespaces, options.Namespace)
		keys = append(keys, key)
		if len(keys) == 3 {
			return nil, cause
		}
		return NewRateLimitDecision(true, 0), nil
	}}
	options := defaultMailDeliveryLimitOptions("mail/test")
	limiter, _ := createMailDeliveryLimiter(options, store, strings.Repeat("k", 32))
	if _, err := limiter.Consume(context.Background(), "private-owner", "private@example.test"); !errors.Is(err, cause) {
		t.Fatal("quota failure became an allowance", err)
	}
	if strings.Join(namespaces, ",") != "mail/test/account,mail/test/destination,mail/test/total" {
		t.Fatal("unexpected reservation order")
	}
	for _, key := range keys {
		if raw, err := hex.DecodeString(key); err != nil || len(raw) != 32 || strings.Contains(key, "private") {
			t.Fatal("raw identity persisted")
		}
	}
	if keys[0] == keys[1] || keys[0] == keys[2] || keys[1] == keys[2] {
		t.Fatal("key domains collapsed")
	}
	before := keys[0]
	keys = nil
	namespaces = nil
	other, _ := createMailDeliveryLimiter(options, store, strings.Repeat("x", 32))
	other.Consume(context.Background(), "private-owner", "private@example.test")
	if before == keys[0] {
		t.Fatal("key rotation did not separate references")
	}
	// Destination refusal retains the preceding account reservation.
	options.AccountLimit = 2
	options.DestinationLimit = 1
	options.TotalLimit = 100
	actual, _ := mailLimitFixture(t, options)
	actual.Consume(context.Background(), "Alice", "one@example.test")
	denied, err := actual.Consume(context.Background(), "Bob", "one@example.test")
	if err != nil || denied.Allowed() {
		t.Fatal(err)
	}
	allowed, err := actual.Consume(context.Background(), "Bob", "two@example.test")
	if err != nil || !allowed.Allowed() {
		t.Fatal(err)
	}
	denied, err = actual.Consume(context.Background(), "Bob", "three@example.test")
	if err != nil || denied.Allowed() {
		t.Fatal("earlier account reservation was refunded", err)
	}
}
func TestMailDeliveryLimiterConfigurationInputAndStoreFailures(t *testing.T) {
	options := defaultMailDeliveryLimitOptions("mail/test")
	store := RateLimitStore{Consume: func(context.Context, RateLimitOptions, string) (*RateLimitDecision, error) {
		return NewRateLimitDecision(true, 0), nil
	}}
	for i := 0; i < 9; i++ {
		bad, adapter, key := options, store, strings.Repeat("k", 32)
		calls := 0
		adapter.Consume = func(context.Context, RateLimitOptions, string) (*RateLimitDecision, error) {
			calls++
			return NewRateLimitDecision(true, 0), nil
		}
		switch i {
		case 0:
			bad.Namespace = "bad namespace"
		case 1:
			adapter.Consume = nil
		case 2:
			key = "short"
		case 3:
			key = strings.Repeat("k", 1025)
		case 4:
			bad.AccountLimit = 0
		case 5:
			bad.AccountWindow = 0
		case 6:
			bad.DestinationLimit = 0
		case 7:
			bad.TotalLimit = 0
		case 8:
			bad.TotalWindow = 0
		}
		if _, err := createMailDeliveryLimiter(bad, adapter, key); err == nil {
			t.Fatal("bad budget accepted", i)
		}
		if calls != 0 {
			t.Fatal("invalid mail-budget configuration invoked storage", i, calls)
		}
	}
	limiter, _ := createMailDeliveryLimiter(options, store, strings.Repeat("k", 32))
	for _, subject := range []string{"", " Alice ", "bad\xff", strings.Repeat("s", 513)} {
		if _, err := limiter.Consume(context.Background(), subject, "a@example.test"); err == nil {
			t.Fatal("invalid subject admitted")
		}
	}
	for _, address := range []string{"invalid", "a@example.test\r\nBcc: b@example.test", "bad\xff@example.test", strings.Repeat("a", 1025)} {
		if _, err := limiter.Consume(context.Background(), "Alice", address); err == nil {
			t.Fatal("invalid address admitted")
		}
	}
	if _, err := limiter.Consume(nil, "Alice", "a@example.test"); err == nil {
		t.Fatal("nil context admitted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := limiter.Consume(ctx, "Alice", "a@example.test"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, decision := range []*RateLimitDecision{nil, NewRateLimitDecision(true, time.Second), NewRateLimitDecision(false, 0), NewRateLimitDecision(false, -time.Second)} {
		bad, _ := createMailDeliveryLimiter(options, RateLimitStore{Consume: func(context.Context, RateLimitOptions, string) (*RateLimitDecision, error) { return decision, nil }}, strings.Repeat("k", 32))
		if _, err := bad.Consume(context.Background(), "Alice", "a@example.test"); err == nil {
			t.Fatal("invalid store decision admitted")
		}
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	bad, _ := createMailDeliveryLimiter(options, RateLimitStore{Consume: func(context.Context, RateLimitOptions, string) (*RateLimitDecision, error) {
		cancel()
		return NewRateLimitDecision(true, 0), nil
	}}, strings.Repeat("k", 32))
	if _, err := bad.Consume(ctx, "Alice", "a@example.test"); !errors.Is(err, context.Canceled) {
		t.Fatal("post-reservation cancellation ignored", err)
	}
}
func TestMailDeliveryLimiterConcurrentAccountCap(t *testing.T) {
	options := defaultMailDeliveryLimitOptions("mail/concurrent")
	limiter, _ := mailLimitFixture(t, options)
	var allowed atomic.Int32
	var workers sync.WaitGroup
	for i := 0; i < 32; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			decision, err := limiter.Consume(context.Background(), "Alice", fmt.Sprintf("user%d@example.test", i))
			if err != nil {
				t.Error(err)
			} else if decision.Allowed() {
				allowed.Add(1)
			}
		}(i)
	}
	workers.Wait()
	if allowed.Load() != 3 {
		t.Fatal("concurrent account cap exceeded", allowed.Load())
	}
}
