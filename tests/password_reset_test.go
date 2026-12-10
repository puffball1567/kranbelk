package kranbelk

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type resetFixture struct {
	mu         sync.Mutex
	clock      atomic.Int64
	credential *PasswordCredential
	challenge  *PasswordResetChallenge
	writes     int
}

func newResetFixture() *resetFixture {
	f := &resetFixture{credential: NewPasswordCredential("Alice", "hash:old", "version-1")}
	f.clock.Store(time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC).UnixMilli())
	return f
}
func (f *resetFixture) now() time.Time { return time.UnixMilli(f.clock.Load()) }
func (f *resetFixture) adapter() PasswordResetStore {
	return PasswordResetStore{
		Load: func(subject string) (*PasswordCredential, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.credential == nil || f.credential.Subject() != subject {
				return nil, nil
			}
			return f.credential, nil
		},
		Save: func(expected *PasswordCredential, digest string, expires time.Time) (bool, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.credential == nil || f.credential.Version() != expected.Version() || f.credential.PasswordHash() != expected.PasswordHash() || !expires.After(f.now()) {
				return false, nil
			}
			f.challenge = NewPasswordResetChallenge(expected.Subject(), expected.Version(), digest, expires)
			return true, nil
		},
		Find: func(subject string) (*PasswordResetChallenge, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.challenge == nil || f.challenge.Subject() != subject {
				return nil, nil
			}
			return f.challenge, nil
		},
		Replace: func(expected *PasswordResetChallenge, replacement string) (bool, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.challenge == nil || f.challenge.Digest() != expected.Digest() || !f.challenge.Expires().Equal(expected.Expires()) || !f.challenge.Expires().After(f.now()) || f.credential == nil || f.credential.Version() != expected.Version() {
				return false, nil
			}
			f.credential = NewPasswordCredential(expected.Subject(), replacement, passwordHashVersion(replacement))
			f.challenge = nil
			f.writes++
			return true, nil
		},
	}
}
func resetBroker(t *testing.T, f *resetFixture) *PasswordResetBroker {
	t.Helper()
	broker, err := createPasswordResetBrokerWithClock(credentialTestHasher(), f.adapter(), func(string) error { return nil }, defaultPasswordResetOptions(), f.now)
	if err != nil {
		t.Fatal(err)
	}
	return broker
}

func TestPasswordResetIssueRotationReplayAndVersion(t *testing.T) {
	f := newResetFixture()
	broker := resetBroker(t, f)
	if ticket, err := broker.Issue("missing"); err != nil || ticket != nil {
		t.Fatal(ticket, err)
	}
	first, err := broker.Issue("Alice")
	if err != nil {
		t.Fatal(err)
	}
	if !validPasswordResetToken(first.Token()) || len(first.Token()) != 43 || !first.Expires().Equal(f.now().Add(15*time.Minute)) || strings.Contains(f.challenge.Digest(), first.Token()) || len(f.challenge.Digest()) != 64 {
		t.Fatal("invalid persisted proof/ticket")
	}
	second, err := broker.Issue("Alice")
	if err != nil || second.Token() == first.Token() {
		t.Fatal(err)
	}
	if err := broker.Reset("Alice", first.Token(), "new"); !errors.Is(err, passwordResetRejected()) {
		t.Fatal("old ticket worked", err)
	}
	if err := broker.Reset("alice", second.Token(), "new"); !errors.Is(err, passwordResetRejected()) {
		t.Fatal("subject case lost", err)
	}
	if err := broker.Reset("Alice", second.Token(), "new"); err != nil {
		t.Fatal(err)
	}
	if f.credential.PasswordHash() != "hash:new" || f.credential.Version() == "version-1" || f.challenge != nil || f.writes != 1 {
		t.Fatal("non-atomic reset")
	}
	if err := broker.Reset("Alice", second.Token(), "another"); !errors.Is(err, passwordResetRejected()) || f.writes != 1 {
		t.Fatal("ticket replay", err)
	}
	ticket, _ := broker.Issue("Alice")
	f.credential = NewPasswordCredential("Alice", "hash:changed", "unrelated-change")
	if err := broker.Reset("Alice", ticket.Token(), "new"); !errors.Is(err, passwordResetRejected()) {
		t.Fatal("credential change did not invalidate ticket", err)
	}
}

func TestPasswordResetConfiguration(t *testing.T) {
	f := newResetFixture()
	passwords := credentialTestHasher()
	store := f.adapter()
	validate := func(string) error { return nil }
	for _, lifetime := range []time.Duration{0, time.Minute - 1, time.Hour + 1, time.Minute + 1} {
		if _, err := createPasswordResetBrokerWithClock(passwords, store, validate, PasswordResetOptions{Lifetime: lifetime}, f.now); err == nil {
			t.Fatal("bad lifetime", lifetime)
		}
	}
	for _, lifetime := range []time.Duration{time.Minute, time.Hour} {
		if _, err := createPasswordResetBrokerWithClock(passwords, store, validate, PasswordResetOptions{Lifetime: lifetime}, f.now); err != nil {
			t.Fatal(err)
		}
	}
	for index := 0; index < 9; index++ {
		calls := 0
		p, s := passwords, store
		p.Hash = func(string) (string, error) { calls++; return "hash", nil }
		p.Verify = func(string, string) (bool, error) { calls++; return true, nil }
		p.NeedsRehash = func(string) (bool, error) { calls++; return false, nil }
		s.Load = func(string) (*PasswordCredential, error) { calls++; return nil, nil }
		s.Save = func(*PasswordCredential, string, time.Time) (bool, error) { calls++; return true, nil }
		s.Find = func(string) (*PasswordResetChallenge, error) { calls++; return nil, nil }
		s.Replace = func(*PasswordResetChallenge, string) (bool, error) { calls++; return true, nil }
		v := func(string) error { calls++; return nil }
		clock := func() time.Time { calls++; return f.now() }
		switch index {
		case 0:
			p.Hash = nil
		case 1:
			p.Verify = nil
		case 2:
			p.NeedsRehash = nil
		case 3:
			s.Load = nil
		case 4:
			s.Save = nil
		case 5:
			s.Find = nil
		case 6:
			s.Replace = nil
		case 7:
			v = nil
		case 8:
			clock = nil
		}
		if _, err := createPasswordResetBrokerWithClock(p, s, v, defaultPasswordResetOptions(), clock); err == nil {
			t.Fatal("nil callback", index)
		}
		if calls != 0 {
			t.Fatal("invalid reset configuration invoked a callback", index, calls)
		}
	}
	if _, err := createPasswordResetBroker(passwords, store, validate, defaultPasswordResetOptions()); err != nil {
		t.Fatal(err)
	}
}

func TestPasswordResetInputAndStoredRecordBounds(t *testing.T) {
	for _, subject := range []string{"", " Alice", strings.Repeat("a", 513)} {
		f := newResetFixture()
		broker := resetBroker(t, f)
		if _, err := broker.Issue(subject); !errors.Is(err, passwordResetRejected()) {
			t.Fatal(err)
		}
		if err := broker.Reset(subject, strings.Repeat("A", 43), "new"); !errors.Is(err, passwordResetRejected()) {
			t.Fatal(err)
		}
	}
	for _, token := range []string{"", strings.Repeat("A", 42), strings.Repeat("A", 44), strings.Repeat("A", 42) + "!", strings.Repeat("A", 42) + "B"} {
		if validPasswordResetToken(token) {
			t.Fatal("noncanonical token", token)
		}
		f := newResetFixture()
		if err := resetBroker(t, f).Reset("Alice", token, "new"); !errors.Is(err, passwordResetRejected()) {
			t.Fatal(err)
		}
	}
	for _, password := range []string{"", strings.Repeat("x", 1025)} {
		f := newResetFixture()
		if err := resetBroker(t, f).Reset("Alice", strings.Repeat("A", 43), password); !errors.Is(err, passwordRejected()) {
			t.Fatal(err)
		}
	}
	for _, scenario := range []string{"other-subject", "empty-version", "space-version", "large-version", "bad-digest", "future-expiry", "expiry-tamper", "version-tamper", "other-credential", "bad-current-hash", "missing-credential", "invalid-clock"} {
		t.Run(scenario, func(t *testing.T) {
			f := newResetFixture()
			broker := resetBroker(t, f)
			ticket, _ := broker.Issue("Alice")
			c := f.challenge
			subject, version, digest, expires := c.Subject(), c.Version(), c.Digest(), c.Expires()
			switch scenario {
			case "other-subject":
				subject = "Bob"
			case "empty-version":
				version = ""
			case "space-version":
				version = " "
			case "large-version":
				version = strings.Repeat("x", 513)
			case "bad-digest":
				digest = "malformed"
			case "future-expiry":
				expires = f.now().Add(time.Hour)
			case "expiry-tamper":
				expires = expires.Add(-time.Millisecond)
			case "version-tamper":
				version = "other"
			case "other-credential":
				f.credential = NewPasswordCredential("Bob", "hash:old", version)
			case "bad-current-hash":
				f.credential = NewPasswordCredential("Alice", "", version)
			case "missing-credential":
				f.credential = nil
			case "invalid-clock":
				f.clock.Store(time.Date(1960, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli())
			}
			f.challenge = NewPasswordResetChallenge(subject, version, digest, expires)
			if err := broker.Reset("Alice", ticket.Token(), "new"); err == nil || f.writes != 0 {
				t.Fatal("bad stored state reset", err)
			}
		})
	}
	for _, record := range []*PasswordCredential{NewPasswordCredential("Bob", "hash:old", "version"), NewPasswordCredential("Alice", "", "version"), NewPasswordCredential("Alice", strings.Repeat("x", 4097), "version"), NewPasswordCredential("Alice", "hash:old", ""), NewPasswordCredential("Alice", "hash:old", " "), NewPasswordCredential("Alice", "hash:old", strings.Repeat("x", 513))} {
		f := newResetFixture()
		store := f.adapter()
		store.Load = func(string) (*PasswordCredential, error) { return record, nil }
		broker, _ := createPasswordResetBrokerWithClock(credentialTestHasher(), store, func(string) error { return nil }, defaultPasswordResetOptions(), f.now)
		if _, err := broker.Issue("Alice"); err == nil {
			t.Fatal("invalid credential issued ticket")
		}
	}
}

func TestPasswordResetFailureOrderingAndExpiry(t *testing.T) {
	for _, scenario := range []string{"policy", "hash-error", "empty-hash", "large-hash", "plaintext-hash", "same-hash", "find-error", "load-error", "replace-error", "replace-conflict", "expires-before", "expires-during-hash", "clock-backwards", "invalid-clock-after-hash"} {
		t.Run(scenario, func(t *testing.T) {
			f := newResetFixture()
			store := f.adapter()
			passwords := credentialTestHasher()
			cause := errors.New("private-backend-failure")
			broker := resetBroker(t, f)
			ticket, _ := broker.Issue("Alice")
			hashCalls, writes := 0, 0
			passwords.Hash = func(value string) (string, error) {
				hashCalls++
				switch scenario {
				case "hash-error":
					return "", cause
				case "empty-hash":
					return "", nil
				case "large-hash":
					return strings.Repeat("x", 4097), nil
				case "plaintext-hash":
					return value, nil
				case "same-hash":
					return "hash:old", nil
				case "expires-during-hash":
					f.clock.Store(ticket.Expires().UnixMilli())
				case "clock-backwards":
					f.clock.Add(-1)
				case "invalid-clock-after-hash":
					f.clock.Store(time.Date(1960, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli())
				}
				return "hash:" + value, nil
			}
			policy := func(string) error {
				if scenario == "policy" {
					return cause
				}
				return nil
			}
			if scenario == "find-error" {
				store.Find = func(string) (*PasswordResetChallenge, error) { return nil, cause }
			}
			if scenario == "load-error" {
				store.Load = func(string) (*PasswordCredential, error) { return nil, cause }
			}
			base := store.Replace
			store.Replace = func(c *PasswordResetChallenge, replacement string) (bool, error) {
				writes++
				if scenario == "replace-error" {
					return false, cause
				}
				if scenario == "replace-conflict" {
					return false, nil
				}
				return base(c, replacement)
			}
			broker, _ = createPasswordResetBrokerWithClock(passwords, store, policy, defaultPasswordResetOptions(), f.now)
			if scenario == "expires-before" {
				f.clock.Store(ticket.Expires().UnixMilli())
			}
			err := broker.Reset("Alice", ticket.Token(), "new")
			if err == nil || f.writes != 0 || f.challenge == nil {
				t.Fatal("failed reset consumed token", err)
			}
			if strings.HasSuffix(scenario, "error") || scenario == "policy" {
				if !errors.Is(err, cause) {
					t.Fatal("backend identity lost", err)
				}
			}
			if scenario != "replace-error" && scenario != "replace-conflict" && writes != 0 {
				t.Fatal("failure reached atomic replacement")
			}
			if (scenario == "policy" || scenario == "find-error" || scenario == "load-error" || scenario == "expires-before") && hashCalls != 0 {
				t.Fatal("unverified/policy failure hashed password")
			}
		})
	}
	for _, scenario := range []string{"load", "save", "conflict", "clock"} {
		f := newResetFixture()
		store := f.adapter()
		cause := errors.New("issue unavailable")
		if scenario == "load" {
			store.Load = func(string) (*PasswordCredential, error) { return nil, cause }
		}
		if scenario == "save" {
			store.Save = func(*PasswordCredential, string, time.Time) (bool, error) { return false, cause }
		}
		if scenario == "conflict" {
			store.Save = func(*PasswordCredential, string, time.Time) (bool, error) { return false, nil }
		}
		if scenario == "clock" {
			f.clock.Store(time.Date(1960, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli())
		}
		broker, _ := createPasswordResetBrokerWithClock(credentialTestHasher(), store, func(string) error { return nil }, defaultPasswordResetOptions(), f.now)
		if ticket, err := broker.Issue("Alice"); err == nil || ticket != nil {
			t.Fatal("failed issuance exposed token", scenario, err)
		}
	}
}

func TestPasswordResetConcurrentSingleUse(t *testing.T) {
	f := newResetFixture()
	broker := resetBroker(t, f)
	ticket, _ := broker.Issue("Alice")
	var successes atomic.Int64
	var workers sync.WaitGroup
	for index := 0; index < 16; index++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			err := broker.Reset("Alice", ticket.Token(), "new")
			if err == nil {
				successes.Add(1)
			} else if !errors.Is(err, passwordResetRejected()) {
				t.Error(err)
			}
		}()
	}
	workers.Wait()
	if successes.Load() != 1 || f.writes != 1 {
		t.Fatal(successes.Load(), f.writes)
	}
}
