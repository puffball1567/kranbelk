package kranbelk

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestMemorySessionRevocationExactSubjectAndConcurrentCalls(t *testing.T) {
	store := memorySessions(t, 128)
	defer store.Close()
	ctx := context.Background()
	var matching []*Session
	for i := 0; i < 32; i++ {
		s, err := store.Create(ctx, "Alice", sessionLife)
		if err != nil {
			t.Fatal(err)
		}
		matching = append(matching, s)
		if err := store.PutAttribute(ctx, s.Id(), "secret", "private"); err != nil {
			t.Fatal(err)
		}
		if err := store.PutFlash(ctx, s.Id(), "notice", "private"); err != nil {
			t.Fatal(err)
		}
	}
	var retained []*Session
	for _, subject := range []string{"", "alice", "ALICE", "Alice/あ", "Café", "Cafe", "e\u0301", "é"} {
		s, err := store.Create(ctx, subject, sessionLife)
		if err != nil {
			t.Fatal(err)
		}
		retained = append(retained, s)
	}
	adapter := store.RevocationAdapter()
	var removed atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			count, err := adapter.RevokeSubject(ctx, "Alice")
			if err != nil {
				t.Error(err)
			}
			removed.Add(count)
		}()
	}
	wg.Wait()
	if removed.Load() != 32 {
		t.Fatal("revocation was not atomic", removed.Load())
	}
	for _, s := range matching {
		if _, err := store.Load(ctx, s.Id()); !errors.Is(err, authenticationRequired()) {
			t.Fatal("revoked session survived", err)
		}
		if _, err := store.GetAttribute(ctx, s.Id(), "secret"); !errors.Is(err, authenticationRequired()) {
			t.Fatal("revoked attributes survived", err)
		}
		if _, err := store.TakeFlash(ctx, s.Id(), "notice"); !errors.Is(err, authenticationRequired()) {
			t.Fatal("revoked flash survived", err)
		}
	}
	for _, s := range retained {
		if _, err := store.Load(ctx, s.Id()); err != nil {
			t.Fatal("other subject revoked", s.Subject(), err)
		}
	}
	// New credential verification after the operation may establish a new session.
	fresh, err := store.Create(ctx, "Alice", sessionLife)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(ctx, fresh.Id()); err != nil {
		t.Fatal(err)
	}
}

func TestMemorySessionRevocationValidationAndExpiredRows(t *testing.T) {
	store := memorySessions(t, 8)
	now := time.Now()
	store.clock = func() time.Time { return now }
	ctx := context.Background()
	for _, subject := range []string{"", " leading", "trailing ", strings.Repeat("x", 513)} {
		if _, err := store.RevokeSubject(ctx, subject); err == nil {
			t.Fatal("invalid subject accepted")
		}
	}
	if _, err := store.RevokeSubject(nil, "alice"); err == nil {
		t.Fatal("nil context accepted")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := store.RevokeSubject(canceled, "alice"); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost", err)
	}
	expired, err := store.Create(ctx, "alice", sessionLife)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	if count, err := store.RevokeSubject(ctx, "alice"); err != nil || count != 1 {
		t.Fatal("expired stored row omitted", count, err)
	}
	if _, err := store.Load(ctx, expired.Id()); !errors.Is(err, authenticationRequired()) {
		t.Fatal(err)
	}
	if count, err := store.RevokeSubject(ctx, "absent"); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	store.Close()
	if _, err := store.RevocationAdapter().RevokeSubject(ctx, "alice"); err == nil {
		t.Fatal("closed store accepted")
	}
}

func TestSessionRevokerBoundSubjectSnapshotAndCookie(t *testing.T) {
	store, manager, credentials, recent := recentFixture(t)
	defer store.Close()
	first := recentLogin(t, store, recent, "alice")
	peer := recentLogin(t, store, recent, "alice")
	other := recentLogin(t, store, recent, "bob")
	adapter := store.RevocationAdapter()
	revoker, err := createSessionRevoker(manager, credentials, adapter)
	if err != nil {
		t.Fatal(err)
	}
	adapter.RevokeSubject = func(context.Context, string) (int64, error) { t.Fatal("adapter was not captured"); return 0, nil }
	c, response := sessionContext(credentialCookie(first.Id()))
	c.Native().Request.Header.Set("X-Subject", "bob")
	count, err := revoker.LogoutAll(c)
	if err != nil || count != 2 {
		t.Fatal(count, err)
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 || cookies[0].MaxAge != -1 || cookies[0].Name != "__Host-kranbelk_session" || !cookies[0].Secure || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("invalid logout cookie", cookies)
	}
	for _, s := range []*Session{first, peer} {
		if _, err := store.Load(context.Background(), s.Id()); !errors.Is(err, authenticationRequired()) {
			t.Fatal("peer remained authenticated", err)
		}
	}
	if _, err := store.Load(context.Background(), other.Id()); err != nil {
		t.Fatal("client-selected subject revoked", err)
	}
	for _, input := range []struct {
		manager     *SessionManager
		credentials *CredentialSessions
		store       SessionRevocationStore
	}{{nil, credentials, store.RevocationAdapter()}, {manager, nil, store.RevocationAdapter()}, {manager, credentials, SessionRevocationStore{}}} {
		calls := 0
		if input.store.RevokeSubject != nil {
			input.store.RevokeSubject = func(context.Context, string) (int64, error) { calls++; return 0, nil }
		}
		if _, err := createSessionRevoker(input.manager, input.credentials, input.store); err == nil {
			t.Fatal("invalid factory input")
		}
		if calls != 0 {
			t.Fatal("invalid revoker configuration invoked storage", calls)
		}
	}
}

func TestSessionRevokerFailuresDoNotIssueCookie(t *testing.T) {
	for _, mode := range []string{"error", "negative", "cancel", "committed", "aborted", "stale-version", "auth-committed", "auth-aborted", "nil-context", "anonymous", "missing-cookie"} {
		t.Run(mode, func(t *testing.T) {
			version := "v1"
			var current *Context
			store, manager, credentials := credentialSessionFixture(t, func(context.Context, string) (string, error) {
				if current != nil && mode == "auth-committed" {
					current.Native().JSON(202, map[string]bool{"accepted": true})
				}
				if current != nil && mode == "auth-aborted" {
					current.Native().Abort()
				}
				return version, nil
			})
			defer store.Close()
			recent, err := createRecentAuthentication(credentials, store.AttributeAdapter(), defaultRecentAuthenticationOptions(), recentSecret)
			if err != nil {
				t.Fatal(err)
			}
			session := recentLogin(t, store, recent, "alice")
			c, response := sessionContext(credentialCookie(session.Id()))
			ctx, cancel := context.WithCancel(c.RequestContext())
			defer cancel()
			c.Native().Request = c.Native().Request.WithContext(ctx)
			cause := errors.New("revocation unavailable")
			calls := 0
			adapter := SessionRevocationStore{RevokeSubject: func(context.Context, string) (int64, error) {
				calls++
				switch mode {
				case "error":
					return 0, cause
				case "negative":
					return -1, nil
				case "cancel":
					cancel()
				case "committed":
					c.Native().JSON(202, map[string]bool{"accepted": true})
				case "aborted":
					c.Native().Abort()
				}
				return 0, nil
			}}
			revoker, err := createSessionRevoker(manager, credentials, adapter)
			if err != nil {
				t.Fatal(err)
			}
			current = c
			switch mode {
			case "stale-version":
				version = "v2"
			case "nil-context":
				c = nil
			case "anonymous":
				anon, e := store.Create(context.Background(), "", sessionLife)
				if e != nil {
					t.Fatal(e)
				}
				c.Native().Request.Header.Set("Cookie", credentialCookie(anon.Id()))
			case "missing-cookie":
				c.Native().Request.Header.Del("Cookie")
			}
			if _, err := revoker.LogoutAll(c); err == nil {
				t.Fatal("failure was reported as successful")
			} else if mode == "error" && !errors.Is(err, cause) {
				t.Fatal("error identity lost", err)
			} else if mode == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			if len(response.Result().Cookies()) != 0 {
				t.Fatal("failed revocation changed cookie")
			}
			if (mode == "stale-version" || mode == "auth-committed" || mode == "auth-aborted" || mode == "nil-context" || mode == "anonymous" || mode == "missing-cookie") && calls != 0 {
				t.Fatal("invalid authentication reached revocation")
			}
		})
	}
}

func TestSQLDialectBackendIdentity(t *testing.T) {
	for _, kind := range []string{"sqlite", "postgres", "mysql", "mariadb", "unsupported"} {
		if NewSQLDialect(kind).Backend() != kind {
			t.Fatal("dialect kind changed")
		}
	}
}
