package kranbelk

import (
	"encoding/base32"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

const rfcTOTPSecret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

func TestTOTPRFC6238SHA1Vectors(t *testing.T) {
	for _, vector := range []struct {
		unix int64
		code string
	}{{59, "94287082"}, {1111111109, "07081804"}, {1111111111, "14050471"}, {1234567890, "89005924"}, {2000000000, "69279037"}, {20000000000, "65353130"}} {
		for _, digits := range []int{6, 8} {
			code, err := totpCode(rfcTOTPSecret, time.Unix(vector.unix, 0), TOTPOptions{Digits: digits, Skew: 0})
			want := vector.code[len(vector.code)-digits:]
			if err != nil || code != want {
				t.Fatalf("RFC vector %d/%d: %s %v", vector.unix, digits, code, err)
			}
		}
	}
	first, second := createTOTPSecret(), createTOTPSecret()
	if first == second {
		t.Fatal("repeated random secret")
	}
	for _, secret := range []string{first, second} {
		key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
		if err != nil || len(key) != 20 {
			t.Fatal("invalid generated secret", err)
		}
	}
}

func TestTOTPConfigurationAndProvisioning(t *testing.T) {
	for _, secret := range []string{"", strings.Repeat("A", 31), strings.Repeat("A", 104), strings.ToLower(rfcTOTPSecret), rfcTOTPSecret + "=", strings.Repeat("Z", 33), strings.Repeat("A", 102) + "B"} {
		if err := validateTOTPSecret(secret); err == nil {
			t.Fatal("invalid or noncanonical secret accepted")
		}
	}
	for _, size := range []int{20, 64} {
		secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(make([]byte, size))
		if err := validateTOTPSecret(secret); err != nil {
			t.Fatal(err)
		}
	}
	for _, at := range []time.Time{time.Unix(-1, 0), time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)} {
		if _, err := totpCode(rfcTOTPSecret, at, defaultTOTPOptions()); err == nil {
			t.Fatal("invalid time accepted")
		}
	}
	for _, options := range []TOTPOptions{{Digits: 7, Skew: 1}, {Digits: 6, Skew: -1}, {Digits: 6, Skew: 2}} {
		if _, err := totpCode(rfcTOTPSecret, time.Now(), options); err == nil {
			t.Fatal("invalid options accepted")
		}
	}
	uri, err := totpProvisioningURI(rfcTOTPSecret, "Kranbelk", "日本/alice", defaultTOTPOptions())
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(uri)
	if err != nil || parsed.Scheme != "otpauth" || parsed.Host != "totp" || parsed.Path != "/Kranbelk:日本/alice" || !strings.Contains(parsed.EscapedPath(), "%2F") || parsed.Query().Get("period") != "30" || parsed.Query().Get("algorithm") != "SHA1" || parsed.Query().Get("digits") != "6" || parsed.Query().Get("secret") != rfcTOTPSecret {
		t.Fatal("incorrect provisioning URI", err)
	}
	for _, label := range []string{"", " x ", "bad:label", "bad\nlabel", "bad\tlabel", "bad\x7flabel", strings.Repeat("x", 129)} {
		if _, err := totpProvisioningURI(rfcTOTPSecret, label, "alice", defaultTOTPOptions()); err == nil {
			t.Fatal("invalid label accepted")
		}
	}
}

func TestTOTPWindowAndAtomicReplayProtection(t *testing.T) {
	now := time.Unix(1234567890, 0)
	var mutex sync.Mutex
	last := int64(-1)
	factor := NewTOTPFactor("alice", "factor-v1", rfcTOTPSecret)
	store := TOTPStore{Load: func(string) (*TOTPFactor, error) { return factor, nil }, Consume: func(expected *TOTPFactor, counter int64) (bool, error) {
		mutex.Lock()
		defer mutex.Unlock()
		if expected.Version() != "factor-v1" || counter <= last {
			return false, nil
		}
		last = counter
		return true, nil
	}}
	options := defaultTOTPOptions()
	verifier, err := createTOTPVerifierWithClock(store, options, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	options.Skew = 0 // The factory captured its options.
	previous, _ := totpCode(rfcTOTPSecret, now.Add(-30*time.Second), defaultTOTPOptions())
	if receipt, err := verifier.Verify("alice", previous); err != nil || receipt.Subject() != "alice" || receipt.Version() != "factor-v1" {
		t.Fatal("previous step refused or lost verification metadata", err)
	}
	current, _ := totpCode(rfcTOTPSecret, now, defaultTOTPOptions())
	results := make(chan error, 16)
	for i := 0; i < 16; i++ {
		go func() { _, err := verifier.Verify("alice", current); results <- err }()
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
		t.Fatal("replay race did not have one winner", wins)
	}
	future, _ := totpCode(rfcTOTPSecret, now.Add(30*time.Second), defaultTOTPOptions())
	if _, err := verifier.Verify("alice", future); err != nil {
		t.Fatal("future tolerance refused", err)
	}
	if _, err := verifier.Verify("alice", current); !errors.Is(err, authenticationRequired()) {
		t.Fatal("older step accepted after future step", err)
	}
	outside, _ := totpCode(rfcTOTPSecret, now.Add(60*time.Second), defaultTOTPOptions())
	if _, err := verifier.Verify("alice", outside); !errors.Is(err, authenticationRequired()) {
		t.Fatal("out-of-window code accepted", err)
	}
	// The epoch's first step does not underflow its moving factor.
	epoch, _ := createTOTPVerifierWithClock(TOTPStore{Load: store.Load, Consume: func(*TOTPFactor, int64) (bool, error) { return true, nil }}, defaultTOTPOptions(), func() time.Time { return time.Unix(0, 0) })
	code, _ := totpCode(rfcTOTPSecret, time.Unix(0, 0), defaultTOTPOptions())
	if _, err := epoch.Verify("alice", code); err != nil {
		t.Fatal(err)
	}
}

func TestTOTPFailuresAndFactory(t *testing.T) {
	cause := errors.New("factor storage unavailable")
	now := time.Now()
	code, _ := totpCode(rfcTOTPSecret, now, defaultTOTPOptions())
	for _, scenario := range []string{"ok", "nil", "other", "version", "secret", "load-error", "consume-error", "replayed", "bad-code", "clock"} {
		t.Run(scenario, func(t *testing.T) {
			writes := 0
			store := TOTPStore{Load: func(string) (*TOTPFactor, error) {
				switch scenario {
				case "nil":
					return nil, nil
				case "other":
					return NewTOTPFactor("bob", "v1", rfcTOTPSecret), nil
				case "version":
					return NewTOTPFactor("alice", " ", rfcTOTPSecret), nil
				case "secret":
					return NewTOTPFactor("alice", "v1", "malformed"), nil
				case "load-error":
					return nil, cause
				}
				return NewTOTPFactor("alice", "v1", rfcTOTPSecret), nil
			}, Consume: func(*TOTPFactor, int64) (bool, error) {
				writes++
				if scenario == "consume-error" {
					return false, cause
				}
				return scenario != "replayed", nil
			}}
			clock := func() time.Time { return now }
			if scenario == "clock" {
				clock = func() time.Time { return time.Unix(-1, 0) }
			}
			verifier, _ := createTOTPVerifierWithClock(store, defaultTOTPOptions(), clock)
			value := code
			if scenario == "bad-code" {
				value = "not-a-code"
			}
			_, err := verifier.Verify("alice", value)
			if (err == nil) != (scenario == "ok") {
				t.Fatal("incorrect verification outcome", err)
			}
			if strings.HasSuffix(scenario, "error") && !errors.Is(err, cause) {
				t.Fatal("lost backend failure", err)
			}
			if scenario != "ok" && scenario != "consume-error" && scenario != "replayed" && writes != 0 {
				t.Fatal("failed verification reached consume")
			}
		})
	}
	loads := 0
	store := TOTPStore{Load: func(string) (*TOTPFactor, error) { loads++; return NewTOTPFactor("alice", "v1", rfcTOTPSecret), nil }, Consume: func(*TOTPFactor, int64) (bool, error) { return true, nil }}
	verifier, _ := createTOTPVerifier(store, defaultTOTPOptions())
	for _, input := range [][2]string{{"", "123456"}, {" alice ", "123456"}, {strings.Repeat("x", 513), "123456"}, {"alice", " 12345"}, {"alice", "１２３４５６"}, {"alice", "12345"}} {
		if _, err := verifier.Verify(input[0], input[1]); !errors.Is(err, authenticationRequired()) {
			t.Fatal("invalid input accepted", err)
		}
	}
	if loads != 0 {
		t.Fatal("invalid input reached storage")
	}
	if _, err := verifier.Verify("alice", code); err != nil {
		t.Fatal("default server clock failed", err)
	}
	for index := 0; index < 3; index++ {
		calls := 0
		adapter := store
		adapter.Load = func(string) (*TOTPFactor, error) { calls++; return nil, nil }
		adapter.Consume = func(*TOTPFactor, int64) (bool, error) { calls++; return true, nil }
		clock := func() time.Time { calls++; return now }
		switch index {
		case 0:
			adapter.Load = nil
		case 1:
			adapter.Consume = nil
		case 2:
			clock = nil
		}
		if _, err := createTOTPVerifierWithClock(adapter, defaultTOTPOptions(), clock); err == nil {
			t.Fatal("incomplete factory accepted")
		}
		if calls != 0 {
			t.Fatal("invalid TOTP configuration invoked a callback", index, calls)
		}
	}
}
