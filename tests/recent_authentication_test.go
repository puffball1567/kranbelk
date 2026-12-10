package kranbelk

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const recentSecret = "recent-auth-test-only-key-32-bytes-long"

func recentFixture(t *testing.T) (*MemorySessionStore, *SessionManager, *CredentialSessions, *RecentAuthentication) {
	t.Helper()
	store, manager, credentials := credentialSessionFixture(t, func(context.Context, string) (string, error) { return "v1", nil })
	recent, err := createRecentAuthentication(credentials, store.AttributeAdapter(), defaultRecentAuthenticationOptions(), recentSecret)
	if err != nil {
		t.Fatal(err)
	}
	return store, manager, credentials, recent
}

func recentLogin(t *testing.T, store *MemorySessionStore, recent *RecentAuthentication, subject string) *Session {
	t.Helper()
	anonymous, err := store.Create(context.Background(), "", sessionLife)
	if err != nil {
		t.Fatal(err)
	}
	ctx, response := sessionContext(credentialCookie(anonymous.Id()))
	authenticated, err := recent.Rotate(ctx, subject, "v1")
	if err != nil || len(response.Result().Cookies()) != 1 {
		t.Fatal("verified login failed", err)
	}
	if !authenticated.AbsoluteExpires().Equal(anonymous.AbsoluteExpires()) || !authenticated.Created().Equal(anonymous.Created()) {
		t.Fatal("proof renewal extended the session lifetime")
	}
	if _, err := store.Load(context.Background(), anonymous.Id()); !errors.Is(err, authenticationRequired()) {
		t.Fatal("old session survived rotation", err)
	}
	return authenticated
}

func assertRecent(t *testing.T, recent *RecentAuthentication, session *Session, want bool) {
	t.Helper()
	ctx, response := sessionContext(credentialCookie(session.Id()))
	allowed, err := recent.Allow(ctx)
	if err != nil || allowed != want {
		t.Fatal("incorrect recent proof outcome", allowed, err)
	}
	if len(response.Result().Cookies()) != 0 {
		t.Fatal("ordinary proof checks rotated the cookie")
	}
	if !want && (response.Code != 403 || response.Header().Get("Cache-Control") != "no-store" || response.Body.String() != `{"error":"reauthentication_required"}`) {
		t.Fatal("unsafe reauthentication refusal", response.Code, response.Body.String())
	}
}

func TestRecentAuthenticationBoundToSessionSubjectAndSecret(t *testing.T) {
	store, manager, credentials, recent := recentFixture(t)
	alice := recentLogin(t, store, recent, "alice")
	assertRecent(t, recent, alice, true)
	proof, err := store.GetAttribute(context.Background(), alice.Id(), recentAuthenticationKey)
	if err != nil || !proof.Found() || strings.Contains(proof.Value(), "alice") || strings.Contains(proof.Value(), alice.Id()) {
		t.Fatal("invalid or leaking proof", err)
	}
	second := recentLogin(t, store, recent, "alice")
	bob := recentLogin(t, store, recent, "bob")
	for _, target := range []*Session{second, bob} {
		if err := store.PutAttribute(context.Background(), target.Id(), recentAuthenticationKey, proof.Value()); err != nil {
			t.Fatal(err)
		}
		assertRecent(t, recent, target, false)
	}
	for _, raw := range []bool{false, true} {
		source := recentLogin(t, store, recent, "alice")
		ctx, _ := sessionContext(credentialCookie(source.Id()))
		var renewed *Session
		if raw {
			renewed, err = manager.Rotate(ctx, "alice")
		} else {
			renewed, err = credentials.Rotate(ctx, "alice", "v1")
		}
		if err != nil {
			t.Fatal(err)
		}
		assertRecent(t, recent, renewed, false) // An ordinary renewal cannot refresh or transfer the proof.
	}
	sameKey, _ := createRecentAuthentication(credentials, store.AttributeAdapter(), defaultRecentAuthenticationOptions(), recentSecret)
	assertRecent(t, sameKey, alice, true)
	otherKey, _ := createRecentAuthentication(credentials, store.AttributeAdapter(), defaultRecentAuthenticationOptions(), strings.Repeat("b", 32))
	assertRecent(t, otherKey, alice, false)
}

func TestRecentAuthenticationExpiryFutureAndNoSlidingRefresh(t *testing.T) {
	store, _, _, recent := recentFixture(t)
	issued := time.Now().Truncate(time.Second)
	now := issued
	recent.clock = func() time.Time { return now }
	session := recentLogin(t, store, recent, "alice")
	original, _ := store.GetAttribute(context.Background(), session.Id(), recentAuthenticationKey)
	now = issued.Add(5*time.Minute - time.Nanosecond)
	assertRecent(t, recent, session, true)
	afterRead, _ := store.GetAttribute(context.Background(), session.Id(), recentAuthenticationKey)
	if afterRead.Value() != original.Value() {
		t.Fatal("ordinary reads refreshed proof")
	}
	now = issued.Add(5 * time.Minute)
	assertRecent(t, recent, session, false)
	now = issued.Add(-time.Second)
	assertRecent(t, recent, session, false)
	now = issued.Add(6 * time.Minute)
	ctx, response := sessionContext(credentialCookie(session.Id()))
	refreshed, err := recent.Rotate(ctx, "alice", "v1")
	if err != nil || len(response.Result().Cookies()) != 1 || refreshed.Id() == session.Id() || refreshed.CsrfToken() == session.CsrfToken() {
		t.Fatal("fresh verification did not rotate", err)
	}
	assertRecent(t, recent, refreshed, true)
}

func TestRecentAuthenticationMalformedProofAndBackendFailures(t *testing.T) {
	store, _, credentials, recent := recentFixture(t)
	session := recentLogin(t, store, recent, "alice")
	original, _ := store.GetAttribute(context.Background(), session.Id(), recentAuthenticationKey)
	parts := strings.Split(original.Value(), ".")
	for _, value := range []string{"", strings.Repeat("x", 129), "missing-dot", "1.short", "not-a-time." + parts[1], "0." + parts[1], "01." + parts[1], "999999999999999999999999." + parts[1], parts[0] + "." + strings.Repeat("0", 64)} {
		if err := store.PutAttribute(context.Background(), session.Id(), recentAuthenticationKey, value); err != nil {
			t.Fatal(err)
		}
		assertRecent(t, recent, session, false)
	}
	store.RemoveAttribute(context.Background(), session.Id(), recentAuthenticationKey)
	assertRecent(t, recent, session, false)
	store.PutAttribute(context.Background(), session.Id(), recentAuthenticationKey, original.Value())
	cause := errors.New("attribute backend unavailable")
	for _, scenario := range []string{"get-error", "nil-result", "binding-error", "binding-nil", "binding-missing", "binding-short", "canceled", "clock-zero", "clock-too-large"} {
		t.Run(scenario, func(t *testing.T) {
			attributes := store.AttributeAdapter()
			read := attributes.Get
			attributes.Get = func(ctx context.Context, id, key string) (*SessionAttributeRead, error) {
				switch scenario {
				case "get-error":
					if key == recentAuthenticationKey {
						return nil, cause
					}
				case "nil-result":
					if key == recentAuthenticationKey {
						return nil, nil
					}
				case "binding-error":
					if key == credentialSessionVersionKey {
						return nil, cause
					}
				case "binding-nil":
					if key == credentialSessionVersionKey {
						return nil, nil
					}
				case "binding-missing":
					if key == credentialSessionVersionKey {
						return NewSessionAttributeRead("", false), nil
					}
				case "binding-short":
					if key == credentialSessionVersionKey {
						return NewSessionAttributeRead("short", true), nil
					}
				}
				return read(ctx, id, key)
			}
			checker, _ := createRecentAuthentication(credentials, attributes, defaultRecentAuthenticationOptions(), recentSecret)
			if scenario == "clock-zero" {
				checker.clock = func() time.Time { return time.Unix(0, 0) }
			}
			if scenario == "clock-too-large" {
				checker.clock = func() time.Time { return time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) }
			}
			ctx, response := sessionContext(credentialCookie(session.Id()))
			if scenario == "canceled" {
				canceled, cancel := context.WithCancel(ctx.RequestContext())
				cancel()
				ctx.Native().Request = ctx.Native().Request.WithContext(canceled)
			}
			allowed, err := checker.Allow(ctx)
			if allowed || err == nil || len(response.Result().Cookies()) != 0 {
				t.Fatal("failed check was admitted", allowed, err)
			}
			if strings.HasSuffix(scenario, "error") && !errors.Is(err, cause) {
				t.Fatal("lost backend error", err)
			}
			if scenario == "canceled" && !errors.Is(err, context.Canceled) {
				t.Fatal("lost cancellation", err)
			}
		})
	}
	if _, err := recent.Allow(nil); err == nil {
		t.Fatal("nil context accepted")
	}
}

func TestRecentAuthenticationPreparationFailureIssuesNoCookie(t *testing.T) {
	for _, scenario := range []string{"put-error", "version-race", "committed", "aborted"} {
		t.Run(scenario, func(t *testing.T) {
			cause := errors.New("proof write failed")
			store := memorySessions(t, 8)
			adapter := store.Adapter()
			originalRotate := adapter.Rotate
			replacementID := ""
			adapter.Rotate = func(ctx context.Context, id, subject string) (*Session, error) {
				next, err := originalRotate(ctx, id, subject)
				if next != nil {
					replacementID = next.Id()
				}
				return next, err
			}
			manager := sessionManager(t, adapter)
			version := "v1"
			credentials, _ := createCredentialSessions(manager, store.AttributeAdapter(), func(context.Context, string) (string, error) { return version, nil })
			attributes := store.AttributeAdapter()
			put := attributes.Put
			var ctx *Context
			attributes.Put = func(c context.Context, id, key, value string) error {
				if key == recentAuthenticationKey {
					switch scenario {
					case "put-error":
						return cause
					case "version-race":
						version = "v2"
					case "committed":
						ctx.Text(202, "kept")
					case "aborted":
						ctx.Native().Abort()
					}
				}
				return put(c, id, key, value)
			}
			recent, _ := createRecentAuthentication(credentials, attributes, defaultRecentAuthenticationOptions(), recentSecret)
			anonymous, _ := store.Create(context.Background(), "", sessionLife)
			request, recorder := sessionContext(credentialCookie(anonymous.Id()))
			ctx = request
			_, err := recent.Rotate(ctx, "alice", "v1")
			if err == nil || len(recorder.Result().Cookies()) != 0 {
				t.Fatal("failed preparation issued cookie", err)
			}
			if scenario == "put-error" && !errors.Is(err, cause) {
				t.Fatal("lost proof failure", err)
			}
			if replacementID == "" {
				t.Fatal("test did not exercise rotated-session cleanup")
			}
			if _, err := store.Load(context.Background(), replacementID); !errors.Is(err, authenticationRequired()) {
				t.Fatal("failed replacement remained valid", err)
			}
			if scenario == "committed" && (recorder.Code != 202 || recorder.Body.String() != "kept") {
				t.Fatal("replaced committed response")
			}
		})
	}
}

func TestRecentAuthenticationFactoryAndConcurrentRotation(t *testing.T) {
	store, _, credentials, _ := recentFixture(t)
	for index := 0; index < 9; index++ {
		calls := 0
		guard, attrs, options, secret := credentials, store.AttributeAdapter(), defaultRecentAuthenticationOptions(), recentSecret
		attrs.Put = func(context.Context, string, string, string) error { calls++; return nil }
		attrs.Get = func(context.Context, string, string) (*SessionAttributeRead, error) { calls++; return nil, nil }
		attrs.Remove = func(context.Context, string, string) error { calls++; return nil }
		switch index {
		case 0:
			guard = nil
		case 1:
			attrs.Get = nil
		case 2:
			attrs.Put = nil
		case 3:
			attrs.Remove = nil
		case 4:
			options.MaxAge = 0
		case 5:
			options.MaxAge = time.Hour + time.Second
		case 6:
			options.MaxAge = time.Second + time.Nanosecond
		case 7:
			secret = strings.Repeat("x", 31)
		case 8:
			secret = strings.Repeat("x", 1025)
		}
		if _, err := createRecentAuthentication(guard, attrs, options, secret); err == nil {
			t.Fatal("invalid factory configuration", index)
		}
		if calls != 0 {
			t.Fatal("invalid recent-authentication configuration invoked a callback", index, calls)
		}
	}
	options := defaultRecentAuthenticationOptions()
	recent, _ := createRecentAuthentication(credentials, store.AttributeAdapter(), options, recentSecret)
	options.MaxAge = 0 // Factory captured the original policy.
	anonymous, _ := store.Create(context.Background(), "", sessionLife)
	results := make(chan error, 2)
	for index := 0; index < 2; index++ {
		go func() {
			ctx, _ := sessionContext(credentialCookie(anonymous.Id()))
			_, err := recent.Rotate(ctx, "alice", "v1")
			results <- err
		}()
	}
	first, second := <-results, <-results
	if (first == nil) == (second == nil) {
		t.Fatal("concurrent old-ID rotation did not have one winner", first, second)
	}
}
