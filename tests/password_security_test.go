package kranbelk

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestPasswordWorkSharedAdmission(t *testing.T) {
	entered, release := make(chan struct{}, 3), make(chan struct{})
	var hold atomic.Bool
	hold.Store(true)
	var calls atomic.Int32
	work := func() {
		calls.Add(1)
		if hold.Load() {
			entered <- struct{}{}
			<-release
		}
	}
	backend := PasswordHasher{
		Hash:        func(password string) (string, error) { work(); return "hash:" + password, nil },
		Verify:      func(password, encoded string) (bool, error) { work(); return encoded == "hash:"+password, nil },
		NeedsRehash: func(encoded string) (bool, error) { work(); return encoded == "old", nil },
	}
	hasher, err := createLimitedPasswordHasher(backend, 3)
	if err != nil {
		t.Fatal(err)
	}
	copyOfHasher := hasher
	operations := []func() error{
		func() error { _, err := hasher.Hash(" raw password "); return err },
		func() error { _, err := copyOfHasher.Verify(" raw password ", "hash: raw password "); return err },
		func() error { _, err := hasher.NeedsRehash("old"); return err },
	}
	done := make(chan error, 3)
	for _, operation := range operations {
		go func(run func() error) { done <- run() }(operation)
	}
	defer func() { hold.Store(false); close(release) }()
	for range operations {
		<-entered
	}
	var group sync.WaitGroup
	for index := 0; index < 30; index++ {
		group.Add(1)
		go func(run func() error) {
			defer group.Done()
			if !errors.Is(run(), passwordWorkUnavailable()) {
				t.Error("overload waited, succeeded or lost its identity")
			}
		}(operations[index%len(operations)])
	}
	group.Wait()
	if calls.Load() != 3 {
		t.Fatal("denied operations reached the backend", calls.Load())
	}
	// Release all admitted work, then verify permits are reusable by every method.
	hold.Store(false)
	for range operations {
		release <- struct{}{}
	}
	for range operations {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if encoded, err := copyOfHasher.Hash(" raw password "); err != nil || encoded != "hash: raw password " {
		t.Fatal("hash inputs/results changed", err)
	}
	if matched, err := hasher.Verify(" raw password ", "hash: raw password "); err != nil || !matched {
		t.Fatal("verify inputs/results changed", err)
	}
	if needed, err := hasher.NeedsRehash("old"); err != nil || !needed {
		t.Fatal("rehash inputs/results changed", err)
	}
}

func TestPasswordWorkFailuresReleaseCapacity(t *testing.T) {
	cause := errors.New("hasher unavailable")
	for _, operation := range []string{"hash", "verify", "rehash"} {
		for _, panicFirst := range []bool{false, true} {
			t.Run(operation+map[bool]string{false: "-error", true: "-panic"}[panicFirst], func(t *testing.T) {
				first := true
				fail := func() error {
					if !first {
						return nil
					}
					first = false
					if panicFirst {
						panic(cause)
					}
					return cause
				}
				backend := PasswordHasher{
					Hash:        func(string) (string, error) { return "", fail() },
					Verify:      func(string, string) (bool, error) { return false, fail() },
					NeedsRehash: func(string) (bool, error) { return false, fail() },
				}
				h, err := createLimitedPasswordHasher(backend, 1)
				if err != nil {
					t.Fatal(err)
				}
				run := func() error {
					switch operation {
					case "hash":
						_, err := h.Hash("password")
						return err
					case "verify":
						_, err := h.Verify("password", "hash")
						return err
					default:
						_, err := h.NeedsRehash("hash")
						return err
					}
				}
				if panicFirst {
					func() {
						defer func() {
							if recover() != cause {
								t.Error("panic swallowed or changed")
							}
						}()
						_ = run()
					}()
				} else if !errors.Is(run(), cause) {
					t.Fatal("backend failure lost")
				}
				if err := run(); err != nil {
					t.Fatal("capacity leaked after failure", err)
				}
			})
		}
	}
	for _, capacity := range []int{-1, 0, 1025} {
		if _, err := createLimitedPasswordHasher(credentialTestHasher(), capacity); err == nil {
			t.Fatal("invalid capacity accepted", capacity)
		}
	}
	for index := 0; index < 3; index++ {
		h := credentialTestHasher()
		switch index {
		case 0:
			h.Hash = nil
		case 1:
			h.Verify = nil
		case 2:
			h.NeedsRehash = nil
		}
		if _, err := createLimitedPasswordHasher(h, 1); err == nil {
			t.Fatal("missing callback accepted")
		}
	}
	if _, err := createLimitedPasswordHasher(credentialTestHasher(), 1024); err != nil {
		t.Fatal("valid upper capacity refused", err)
	}
}

func TestPasswordPolicyBoundsAndWholePasswordScreening(t *testing.T) {
	entries := []string{"blocked-password", " space password ", "あいうえおかきくけこさしすせそ"}
	blocklist, err := createMemoryPasswordBlocklist(entries)
	if err != nil {
		t.Fatal(err)
	}
	entries[0] = "changed-after-construction"
	options := defaultPasswordPolicyOptions()
	options.MaxLength, options.MaxBytes = 64, 128
	var calls int
	policy, err := createPasswordPolicy(options, PasswordBlocklist{Contains: func(password string) (bool, error) {
		calls++
		return blocklist.Contains(password)
	}})
	if err != nil {
		t.Fatal(err)
	}
	options.MinLength = 1
	for _, password := range []string{"", "short", strings.Repeat("あ", 14), strings.Repeat("x", 65), strings.Repeat("あ", 43), "\xff" + strings.Repeat("a", 20)} {
		if !errors.Is(policy.Validate(password), passwordRejected()) {
			t.Fatal("invalid password accepted")
		}
	}
	if calls != 0 {
		t.Fatal("unbounded/invalid password reached blocklist")
	}
	for _, password := range []string{"blocked-password", " space password ", "あいうえおかきくけこさしすせそ"} {
		err := policy.Validate(password)
		if !errors.Is(err, passwordRejected()) || strings.Contains(err.Error(), password) {
			t.Fatal("blocked password accepted or exposed", err)
		}
	}
	for _, password := range []string{"prefix-blocked-password-suffix", "Blocked-password", "blocked-password ", strings.Repeat("あ", 15), strings.Repeat("a", 64), strings.Repeat("あ", 42) + "ab"} {
		if err := policy.Validate(password); err != nil {
			t.Fatal("valid whole password altered or rejected", err)
		}
	}
	var group sync.WaitGroup
	for index := 0; index < 16; index++ {
		group.Add(1)
		go func() {
			defer group.Done()
			if blocked, err := blocklist.Contains("blocked-password"); err != nil || !blocked {
				t.Error("immutable blocklist changed", err)
			}
		}()
	}
	group.Wait()
}

func TestPasswordPolicyConfigurationAndBlocklistLimits(t *testing.T) {
	list, _ := createMemoryPasswordBlocklist(nil)
	for _, options := range []PasswordPolicyOptions{{0, 64, 128}, {65, 64, 128}, {15, 129, 128}, {15, 64, 1025}, {15, 64, 0}} {
		if _, err := createPasswordPolicy(options, list); err == nil {
			t.Fatal("invalid policy configuration accepted", options)
		}
	}
	if _, err := createPasswordPolicy(defaultPasswordPolicyOptions(), PasswordBlocklist{}); err == nil {
		t.Fatal("missing screen callback silently disabled screening")
	}
	for _, entries := range [][]string{{""}, {"\xff"}, {strings.Repeat("x", 1025)}, make([]string, 100001)} {
		if _, err := createMemoryPasswordBlocklist(entries); err == nil {
			t.Fatal("invalid blocklist accepted")
		}
	}
	entries := make([]string, 8193)
	for i := range entries {
		entries[i] = strings.Repeat("x", 1024)
	}
	if _, err := createMemoryPasswordBlocklist(entries); err == nil {
		t.Fatal("oversize blocklist accepted")
	}
	if _, err := createMemoryPasswordBlocklist(entries[:8192]); err != nil {
		t.Fatal("8 MiB boundary refused", err)
	}
	entries = make([]string, 100000)
	for i := range entries {
		entries[i] = "a"
	}
	if _, err := createMemoryPasswordBlocklist(entries); err != nil {
		t.Fatal("entry count boundary refused", err)
	}
}

func TestPasswordScreenFailurePreventsAccountWrites(t *testing.T) {
	cause := errors.New("private screen unavailable")
	for _, blocked := range []bool{false, true} {
		policy, _ := createPasswordPolicy(defaultPasswordPolicyOptions(), PasswordBlocklist{Contains: func(string) (bool, error) {
			if blocked {
				return true, nil
			}
			return false, cause
		}})
		hasher := credentialTestHasher()
		hashes, writes := 0, 0
		hasher.Hash = func(string) (string, error) { hashes++; return "replacement", nil }
		registrar, err := createAccountRegistrar(hasher, AccountRegistrationStore{Insert: func(string, string) (bool, error) {
			writes++
			return true, nil
		}}, func(subject, password string) error { return policy.Validate(password) })
		if err != nil {
			t.Fatal(err)
		}
		changer, err := createPasswordChanger(hasher, PasswordChangeStore{
			Load: func(subject string) (*PasswordCredential, error) {
				return NewPasswordCredential(subject, "hash:current", "v1"), nil
			},
			Replace: func(*PasswordCredential, string) (bool, error) { writes++; return true, nil },
		}, policy.Validate)
		if err != nil {
			t.Fatal(err)
		}
		for _, err := range []error{registrar.Register("alice", "proposed-password"), changer.Change("alice", "current", "proposed-password")} {
			expected := cause
			if blocked {
				expected = passwordRejected()
			}
			if !errors.Is(err, expected) {
				t.Fatal("screen outcome lost", err)
			}
		}
		if hashes != 0 || writes != 0 {
			t.Fatal("screen failure reached password hashing or storage")
		}
	}
}
