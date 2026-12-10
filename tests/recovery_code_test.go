package kranbelk

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

func TestRecoveryCodeGenerationAndBindings(t *testing.T) {
	for _, count := range []int{1, 10, 20} {
		codes, err := createRecoveryCodes(count)
		if err != nil || len(codes) != count {
			t.Fatal("wrong generated batch size", err)
		}
		seen := map[string]bool{}
		for _, code := range codes {
			if len(code) != 35 || !recoveryCodePattern.MatchString(code) || seen[code] {
				t.Fatal("invalid or duplicate recovery code")
			}
			seen[code] = true
			original, err := recoveryCodeDigest("alice", "factor-v1", code)
			if err != nil || len(original) != 64 {
				t.Fatal("invalid digest", err)
			}
			normalized, err := recoveryCodeDigest("alice", "factor-v1", " \n"+strings.ToLower(code)+"\t ")
			if err != nil || normalized != original {
				t.Fatal("case/paste normalization changed digest", err)
			}
			otherSubject, _ := recoveryCodeDigest("bob", "factor-v1", code)
			otherVersion, _ := recoveryCodeDigest("alice", "factor-v2", code)
			if original == otherSubject || original == otherVersion {
				t.Fatal("digest was transferable between subjects or factors")
			}
		}
	}
	for _, count := range []int{-1, 0, 21} {
		if _, err := createRecoveryCodes(count); err == nil {
			t.Fatal("invalid batch size accepted")
		}
	}
}

func TestRecoveryCodeInvalidInputsAndStorageFailures(t *testing.T) {
	codes, _ := createRecoveryCodes(1)
	code := codes[0]
	calls := 0
	cause := errors.New("recovery store unavailable")
	store := RecoveryCodeStore{Consume: func(subject, version, digest string) (bool, error) { calls++; return true, nil }}
	verifier, err := createRecoveryCodeVerifier(store)
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range [][3]string{
		{"", "v1", code}, {" alice ", "v1", code}, {strings.Repeat("x", 513), "v1", code},
		{"alice", "", code}, {"alice", " v1 ", code}, {"alice", strings.Repeat("v", 513), code},
		{"alice", "v1", ""}, {"alice", "v1", strings.Repeat("x", 65)},
		{"alice", "v1", strings.Replace(code, "-", "", 1)},
		{"alice", "v1", "１" + code[1:]}, {"alice", "v1", "0" + code[1:]},
		{"alice", "v1", code[:9] + "\n" + code[10:]},
	} {
		if _, err := verifier.Verify(input[0], input[1], input[2]); err == nil {
			t.Fatal("invalid recovery input accepted")
		}
	}
	if calls != 0 {
		t.Fatal("invalid input reached storage")
	}
	// Upper boundaries and opaque Unicode subjects remain application identities.
	subject, version := strings.Repeat("あ", 170)+"ab", strings.Repeat("v", 512)
	receipt, err := verifier.Verify(subject, version, code)
	if err != nil || receipt.Subject() != subject || receipt.Version() != version || calls != 1 {
		t.Fatal("valid metadata boundaries refused", err)
	}
	for _, backendError := range []bool{false, true} {
		checker, _ := createRecoveryCodeVerifier(RecoveryCodeStore{Consume: func(subject, version, digest string) (bool, error) {
			expected, _ := recoveryCodeDigest(subject, version, code)
			if digest != expected || strings.Contains(digest, code) {
				t.Fatal("store received raw or incorrectly scoped code")
			}
			if backendError {
				return false, cause
			}
			return false, nil
		}})
		_, err := checker.Verify("alice", "v1", code)
		if backendError && !errors.Is(err, cause) {
			t.Fatal("lost storage error", err)
		}
		if !backendError && !errors.Is(err, authenticationRequired()) {
			t.Fatal("replay distinguished from invalid authentication", err)
		}
	}
	if _, err := createRecoveryCodeVerifier(RecoveryCodeStore{}); err == nil {
		t.Fatal("nil consumer accepted")
	}
}

func TestRecoveryCodeConcurrentConsumptionHasOneWinner(t *testing.T) {
	codes, _ := createRecoveryCodes(2)
	first, _ := recoveryCodeDigest("alice", "v1", codes[0])
	second, _ := recoveryCodeDigest("alice", "v1", codes[1])
	var mutex sync.Mutex
	current := "v1"
	remaining := map[string]bool{first: true, second: true}
	verifier, _ := createRecoveryCodeVerifier(RecoveryCodeStore{Consume: func(subject, version, digest string) (bool, error) {
		mutex.Lock()
		defer mutex.Unlock()
		if subject != "alice" || version != current || !remaining[digest] {
			return false, nil
		}
		delete(remaining, digest)
		return true, nil
	}})
	results := make(chan error, 16)
	for i := 0; i < 16; i++ {
		go func() { _, err := verifier.Verify("alice", "v1", codes[0]); results <- err }()
	}
	wins := 0
	for i := 0; i < 16; i++ {
		err := <-results
		if err == nil {
			wins++
		} else if !errors.Is(err, authenticationRequired()) {
			t.Fatal(err)
		}
	}
	if wins != 1 {
		t.Fatal("recovery code replay had multiple winners", wins)
	}
	if _, err := verifier.Verify("bob", "v1", codes[1]); !errors.Is(err, authenticationRequired()) {
		t.Fatal("code transferred to another subject", err)
	}
	mutex.Lock()
	current = "v2"
	mutex.Unlock()
	if _, err := verifier.Verify("alice", "v1", codes[1]); !errors.Is(err, authenticationRequired()) {
		t.Fatal("stale enrollment version was accepted", err)
	}
	if _, err := verifier.Verify("alice", "v2", codes[1]); !errors.Is(err, authenticationRequired()) {
		t.Fatal("old digest survived factor replacement", err)
	}
}
