package kranbelk

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func credentialTestHasher() PasswordHasher {
	return PasswordHasher{
		Hash:        func(value string) (string, error) { return "hash:" + value, nil },
		Verify:      func(value, hash string) (bool, error) { return hash == "hash:"+value, nil },
		NeedsRehash: func(string) (bool, error) { return false, nil },
	}
}

func TestPasswordChangeOrchestrationAndFailures(t *testing.T) {
	for _, scenario := range []string{"ok", "wrong", "empty-current", "large-current", "empty-subject", "bad-subject", "missing", "nil", "other", "empty-hash", "large-hash", "bad-version", "verify-error", "policy", "hash-error", "empty-replacement", "same-replacement", "large-replacement", "replace-error", "conflict"} {
		t.Run(scenario, func(t *testing.T) {
			cause := errors.New("backend or policy failure")
			hasher := credentialTestHasher()
			loads, policies, writes := 0, 0, 0
			subject, current := "alice", "old"
			switch scenario {
			case "empty-current":
				current = ""
			case "large-current":
				current = strings.Repeat("x", 1025)
			case "empty-subject":
				subject = ""
			case "bad-subject":
				subject = " alice "
			case "verify-error":
				hasher.Verify = func(string, string) (bool, error) { return false, cause }
			case "hash-error":
				hasher.Hash = func(string) (string, error) { return "", cause }
			case "empty-replacement":
				hasher.Hash = func(string) (string, error) { return "", nil }
			case "same-replacement":
				hasher.Hash = func(string) (string, error) { return "hash:old", nil }
			case "large-replacement":
				hasher.Hash = func(string) (string, error) { return strings.Repeat("x", 4097), nil }
			}
			store := PasswordChangeStore{
				Load: func(string) (*PasswordCredential, error) {
					loads++
					name, hash, version := "alice", "hash:old", "v1"
					switch scenario {
					case "missing":
						return nil, authenticationRequired()
					case "nil":
						return nil, nil
					case "other":
						name = "bob"
					case "empty-hash":
						hash = ""
					case "large-hash":
						hash = strings.Repeat("x", 4097)
					case "bad-version":
						version = " "
					}
					return NewPasswordCredential(name, hash, version), nil
				},
				Replace: func(expected *PasswordCredential, replacement string) (bool, error) {
					writes++
					if expected.Subject() != "alice" || expected.Version() != "v1" || replacement != "hash:new" {
						t.Fatal("wrong replacement or expected snapshot")
					}
					if scenario == "replace-error" {
						return false, cause
					}
					return scenario != "conflict", nil
				},
			}
			changer, err := createPasswordChanger(hasher, store, func(password string) error {
				policies++
				if password != "new" {
					t.Fatal("policy saw the wrong password")
				}
				if scenario == "policy" {
					return cause
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "wrong" {
				current = "incorrect"
			}
			err = changer.Change(subject, current, "new")
			if (err == nil) != (scenario == "ok") {
				t.Fatal("incorrect change outcome", err)
			}
			if scenario == "conflict" && !errors.Is(err, credentialsChanged()) {
				t.Fatal("lost conflict identity", err)
			}
			if strings.HasSuffix(scenario, "error") || scenario == "policy" {
				if !errors.Is(err, cause) {
					t.Fatal("lost operational failure", err)
				}
			}
			if scenario == "wrong" && (policies != 0 || writes != 0) {
				t.Fatal("wrong current password reached policy or storage")
			}
			if strings.Contains(scenario, "current") && loads != 0 {
				t.Fatal("invalid current password reached storage")
			}
			if scenario != "ok" && scenario != "conflict" && scenario != "replace-error" && writes != 0 {
				t.Fatal("failed verification/policy produced a write")
			}
		})
	}
	for index := 0; index < 6; index++ {
		calls := 0
		h := credentialTestHasher()
		h.Hash = func(string) (string, error) { calls++; return "hash", nil }
		h.Verify = func(string, string) (bool, error) { calls++; return true, nil }
		h.NeedsRehash = func(string) (bool, error) { calls++; return false, nil }
		store := PasswordChangeStore{Load: func(string) (*PasswordCredential, error) { calls++; return nil, nil }, Replace: func(*PasswordCredential, string) (bool, error) { calls++; return true, nil }}
		policy := func(string) error { calls++; return nil }
		switch index {
		case 0:
			h.Hash = nil
		case 1:
			h.Verify = nil
		case 2:
			h.NeedsRehash = nil
		case 3:
			store.Load = nil
		case 4:
			store.Replace = nil
		case 5:
			policy = nil
		}
		if _, err := createPasswordChanger(h, store, policy); err == nil {
			t.Fatal("nil change callback accepted", index)
		}
		if calls != 0 {
			t.Fatal("invalid password-change configuration invoked a callback", index, calls)
		}
	}
}

func TestConcurrentPasswordChangesHaveOneWinner(t *testing.T) {
	var mutex sync.Mutex
	current := NewPasswordCredential("alice", "hash:old", "v1")
	ready, release := make(chan struct{}, 2), make(chan struct{})
	store := PasswordChangeStore{
		Load: func(string) (*PasswordCredential, error) {
			mutex.Lock()
			value := current
			mutex.Unlock()
			ready <- struct{}{}
			<-release
			return value, nil
		},
		Replace: func(expected *PasswordCredential, replacement string) (bool, error) {
			mutex.Lock()
			defer mutex.Unlock()
			if expected.Version() != current.Version() {
				return false, nil
			}
			current = NewPasswordCredential("alice", replacement, "v2")
			return true, nil
		},
	}
	changer, err := createPasswordChanger(credentialTestHasher(), store, func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	go func() { results <- changer.Change("alice", "old", "left") }()
	go func() { results <- changer.Change("alice", "old", "right") }()
	<-ready
	<-ready
	close(release)
	first, second := <-results, <-results
	if !((first == nil && errors.Is(second, credentialsChanged())) || (second == nil && errors.Is(first, credentialsChanged()))) {
		t.Fatal("changes overwrote one another", first, second)
	}
}

func credentialSessionFixture(t *testing.T, version func(context.Context, string) (string, error)) (*MemorySessionStore, *SessionManager, *CredentialSessions) {
	t.Helper()
	store := memorySessions(t, 32)
	manager := sessionManager(t, store.Adapter())
	guard, err := createCredentialSessions(manager, store.AttributeAdapter(), version)
	if err != nil {
		t.Fatal(err)
	}
	return store, manager, guard
}

func credentialCookie(id string) string { return "__Host-kranbelk_session=" + id }

func TestCredentialSessionsInvalidateEveryOldLogin(t *testing.T) {
	versions := map[string]string{"alice": "1", "bob": "1"}
	store, manager, guard := credentialSessionFixture(t, func(ctx context.Context, subject string) (string, error) { return versions[subject], nil })
	login := func(subject string) *Session {
		t.Helper()
		anonymous, _ := store.Create(context.Background(), "", sessionLife)
		ctx, response := sessionContext(credentialCookie(anonymous.Id()))
		session, err := guard.Rotate(ctx, subject, versions[subject])
		if err != nil || len(response.Result().Cookies()) != 1 {
			t.Fatal("login failed", err)
		}
		return session
	}
	first, second, other := login("alice"), login("alice"), login("bob")
	ctx, _ := sessionContext(credentialCookie(first.Id()))
	if _, err := guard.Authenticate(ctx); err != nil {
		t.Fatal(err)
	}
	versions["alice"] = "2"
	for _, session := range []*Session{first, second} {
		ctx, _ := sessionContext(credentialCookie(session.Id()))
		if _, err := guard.Authenticate(ctx); !errors.Is(err, authenticationRequired()) {
			t.Fatal("old credential session survived", err)
		}
	}
	ctx, _ = sessionContext(credentialCookie(other.Id()))
	if _, err := guard.Authenticate(ctx); err != nil {
		t.Fatal("another subject was invalidated", err)
	}
	fresh := login("alice")
	ctx, _ = sessionContext(credentialCookie(fresh.Id()))
	if _, err := guard.Authenticate(ctx); err != nil {
		t.Fatal(err)
	}
	// Raw rotation cannot transfer a binding to another subject with the same version.
	versions["alice"] = "1"
	alice := login("alice")
	ctx, _ = sessionContext(credentialCookie(alice.Id()))
	transferred, err := manager.Rotate(ctx, "bob")
	if err != nil {
		t.Fatal(err)
	}
	ctx, _ = sessionContext(credentialCookie(transferred.Id()))
	if _, err := guard.Authenticate(ctx); !errors.Is(err, authenticationRequired()) {
		t.Fatal("binding was transferable between subjects", err)
	}
}

func TestCredentialSessionRotationFailsBeforeIssuingCookie(t *testing.T) {
	for _, scenario := range []string{"stale", "changed-during-bind", "put-error", "cleanup-error", "version-error", "invalid-version", "canceled"} {
		t.Run(scenario, func(t *testing.T) {
			cause, cleanup := errors.New("backend failed"), errors.New("cleanup failed")
			store := memorySessions(t, 8)
			base := store.Adapter()
			if scenario == "cleanup-error" {
				base.Revoke = func(context.Context, string) error { return cleanup }
			}
			manager := sessionManager(t, base)
			attributes := store.AttributeAdapter()
			version := "1"
			originalPut := attributes.Put
			var replacementID string
			attributes.Put = func(ctx context.Context, id, key, value string) error {
				replacementID = id
				if scenario == "put-error" || scenario == "cleanup-error" {
					return cause
				}
				if scenario == "changed-during-bind" {
					version = "2"
				}
				return originalPut(ctx, id, key, value)
			}
			guard, err := createCredentialSessions(manager, attributes, func(context.Context, string) (string, error) {
				if scenario == "version-error" {
					return "", cause
				}
				if scenario == "invalid-version" {
					return "", nil
				}
				return version, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			anonymous, _ := store.Create(context.Background(), "", sessionLife)
			ctx, response := sessionContext(credentialCookie(anonymous.Id()))
			if scenario == "stale" {
				version = "2"
			}
			if scenario == "canceled" {
				canceled, cancel := context.WithCancel(context.Background())
				cancel()
				ctx.Native().Request = ctx.Native().Request.WithContext(canceled)
			}
			_, err = guard.Rotate(ctx, "alice", "1")
			if err == nil || len(response.Result().Cookies()) != 0 {
				t.Fatal("failed binding issued a cookie", err)
			}
			if scenario == "put-error" || scenario == "cleanup-error" || scenario == "version-error" {
				if !errors.Is(err, cause) {
					t.Fatal(err)
				}
			}
			if scenario == "cleanup-error" && !errors.Is(err, cleanup) {
				t.Fatal("cleanup failure was lost", err)
			}
			if replacementID != "" && scenario != "cleanup-error" {
				if _, err := store.Load(context.Background(), replacementID); !errors.Is(err, authenticationRequired()) {
					t.Fatal("failed binding retained a reachable record", err)
				}
			}
		})
	}
}

func TestCredentialSessionValidationAndReadFailures(t *testing.T) {
	store, manager, _ := credentialSessionFixture(t, func(context.Context, string) (string, error) { return "1", nil })
	for index := 0; index < 5; index++ {
		calls := 0
		attributes := store.AttributeAdapter()
		attributes.Put = func(context.Context, string, string, string) error { calls++; return nil }
		attributes.Get = func(context.Context, string, string) (*SessionAttributeRead, error) { calls++; return nil, nil }
		attributes.Remove = func(context.Context, string, string) error { calls++; return nil }
		owner := manager
		version := func(context.Context, string) (string, error) { calls++; return "1", nil }
		switch index {
		case 0:
			owner = nil
		case 1:
			attributes.Put = nil
		case 2:
			attributes.Get = nil
		case 3:
			attributes.Remove = nil
		case 4:
			version = nil
		}
		if _, err := createCredentialSessions(owner, attributes, version); err == nil {
			t.Fatal("invalid binding configuration", index)
		}
		if calls != 0 {
			t.Fatal("invalid credential-session configuration invoked a callback", index, calls)
		}
	}
	for _, scenario := range []string{"unbound", "nil-result", "get-error", "invalid-binding", "bad-current", "version-error", "canceled-read"} {
		t.Run(scenario, func(t *testing.T) {
			cause := errors.New("reader unavailable")
			attributes := store.AttributeAdapter()
			ctx, response := sessionContext("")
			session, err := manager.Start(ctx, "alice")
			if err != nil || len(response.Result().Cookies()) != 1 {
				t.Fatal(err)
			}
			ctx, _ = sessionContext(credentialCookie(session.Id()))
			canceled, cancel := context.WithCancel(context.Background())
			defer cancel()
			attributes.Get = func(context.Context, string, string) (*SessionAttributeRead, error) {
				switch scenario {
				case "unbound":
					return NewSessionAttributeRead("", false), nil
				case "nil-result":
					return nil, nil
				case "get-error":
					return nil, cause
				case "canceled-read":
					cancel()
				}
				return NewSessionAttributeRead("invalid", true), nil
			}
			if scenario == "canceled-read" {
				ctx.Native().Request = ctx.Native().Request.WithContext(canceled)
			}
			guard, _ := createCredentialSessions(manager, attributes, func(context.Context, string) (string, error) {
				if scenario == "bad-current" {
					return " ", nil
				}
				if scenario == "version-error" {
					return "", cause
				}
				return "1", nil
			})
			if _, err := guard.Authenticate(ctx); err == nil {
				t.Fatal("invalid credential binding authenticated")
			}
			for _, bad := range []string{"", " ", strings.Repeat("v", 513)} {
				if _, err := guard.Rotate(ctx, "alice", bad); err == nil {
					t.Fatal("invalid supplied version accepted")
				}
			}
			if _, err := guard.Rotate(nil, "alice", "1"); err == nil {
				t.Fatal("nil context accepted")
			}
			if _, err := guard.Rotate(ctx, "", "1"); err == nil {
				t.Fatal("anonymous credential binding accepted")
			}
			if _, err := guard.Rotate(ctx, " alice ", "1"); err == nil {
				t.Fatal("invalid subject accepted")
			}
		})
	}
	if passwordHashVersion("hash:a") == passwordHashVersion("hash:b") || len(passwordHashVersion("hash:a")) != 64 {
		t.Fatal(fmt.Sprint("credential fingerprint was not stable and distinct"))
	}
}
