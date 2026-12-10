package kranbelk

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// Independent hashlib.pbkdf2_hmac vectors, including UTF-8 and embedded NUL.
const legacyPasswordVector = "pbkdf2-sha256$1000$ABCDEFGHIJKLMNOPQRSTUVWXYZ$1669d008a185d3aa6fe65ee7a862651750f42f3932438602356325aff0cd008a"
const unicodePasswordVector = "pbkdf2-sha256$600000$ABCDEFGHIJKLMNOPQRSTUVWXYZ$eef75f5d3db531a671f1aebe88b83260a7651fbc4df5f8b7da82372452ae2921"

func TestPasswordHashingAndCompatibility(t *testing.T) {
	hasher, err := createPBKDF2PasswordHasher()
	if err != nil {
		t.Fatal(err)
	}
	password := "  unicode-金木犀\x00tail  "
	first, err := hasher.Hash(password)
	if err != nil {
		t.Fatal(err)
	}
	second, err := hasher.Hash(password)
	if err != nil {
		t.Fatal(err)
	}
	if first == second || !strings.HasPrefix(first, "pbkdf2-sha256$600000$") || strings.Contains(first, password) {
		t.Fatal("password hashes lost salt uniqueness or the selected work factor")
	}
	for _, test := range []struct {
		password, hash string
		match, rehash  bool
	}{
		{password, first, true, false},
		{strings.TrimSpace(password), first, false, false},
		{"wrong", first, false, false},
		{"legacy-password-for-test", legacyPasswordVector, true, true},
		{"unicode-金木犀\x00tail", unicodePasswordVector, true, false},
		{"unicode-金木犀", unicodePasswordVector, false, false},
	} {
		matched, err := hasher.Verify(test.password, test.hash)
		if err != nil || matched != test.match {
			t.Fatal("password verification/vector failed", err)
		}
		upgrade, err := hasher.NeedsRehash(test.hash)
		if err != nil || upgrade != test.rehash {
			t.Fatal("incorrect rehash decision", err)
		}
	}
	for _, input := range []string{"", strings.Repeat("x", 1025)} {
		if _, err := hasher.Hash(input); err == nil {
			t.Fatal("invalid password length accepted for creation")
		}
		if match, err := hasher.Verify(input, first); err != nil || match {
			t.Fatal("invalid password length authenticated", err)
		}
	}
	maximum := strings.Repeat("x", 1024)
	encoded, err := hasher.Hash(maximum)
	if err != nil {
		t.Fatal(err)
	}
	if matched, err := hasher.Verify(maximum, encoded); err != nil || !matched {
		t.Fatal("boundary password was truncated", err)
	}
}

func TestPasswordPolicyBoundsAndNoDowngrade(t *testing.T) {
	for _, options := range []PBKDF2PasswordOptions{
		{}, {Iterations: 599999, MaxVerifyIterations: 600000},
		{Iterations: 10000001, MaxVerifyIterations: 10000001},
		{Iterations: 600000, MaxVerifyIterations: 599999},
		{Iterations: 600000, MaxVerifyIterations: 10000001},
	} {
		if _, err := createPBKDF2PasswordHasherWithOptions(options); err == nil {
			t.Fatal("unsafe or inconsistent password policy accepted", options)
		}
	}
	options := defaultPBKDF2PasswordOptions()
	options.Iterations = 600001
	upgraded, err := createPBKDF2PasswordHasherWithOptions(options)
	if err != nil {
		t.Fatal(err)
	}
	options.Iterations = 700000 // The configured adapter owns its policy snapshot.
	if needed, err := upgraded.NeedsRehash(unicodePasswordVector); err != nil || !needed {
		t.Fatal("work factor upgrade was not detected", err)
	}
	encoded, err := upgraded.Hash("replacement-password")
	if err != nil || !strings.HasPrefix(encoded, "pbkdf2-sha256$600001$") {
		t.Fatal("adapter policy changed after construction", err)
	}
	base, err := createPBKDF2PasswordHasher()
	if err != nil {
		t.Fatal(err)
	}
	if needed, err := base.NeedsRehash(encoded); err != nil || needed {
		t.Fatal("stronger hash would be downgraded", err)
	}
	if matched, err := base.Verify("replacement-password", encoded); err != nil || !matched {
		t.Fatal("stronger supported hash did not verify", err)
	}
	boundary, err := createPBKDF2PasswordHasherWithOptions(PBKDF2PasswordOptions{Iterations: 10000000, MaxVerifyIterations: 10000000})
	if err != nil {
		t.Fatal(err)
	}
	if needed, err := boundary.NeedsRehash(strings.Replace(unicodePasswordVector, "$600000$", "$10000000$", 1)); err != nil || needed {
		t.Fatal("maximum policy boundary rejected", err)
	}
}

func TestPasswordRejectsMalformedOrExcessiveStoredHashes(t *testing.T) {
	hasher, err := createPBKDF2PasswordHasher()
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(unicodePasswordVector, "$")
	malformed := []string{"", "invalid", unicodePasswordVector + "$", strings.Repeat("x", 257)}
	for _, iteration := range []string{"0", "-1", "+600000", "0600000", "1e6", "999999999999999999999", "2400001", "10000001"} {
		malformed = append(malformed, "pbkdf2-sha256$"+iteration+"$"+parts[2]+"$"+parts[3])
	}
	for _, salt := range []string{"", strings.Repeat("a", 25), strings.Repeat("a", 129), "ABCDEFGHIJKLMNOPQRSTUVWXY!", "ABCDEFGHIJKLMNOPQRSTUVWXY\x00"} {
		malformed = append(malformed, "pbkdf2-sha256$600000$"+salt+"$"+parts[3])
	}
	for _, digest := range []string{"", strings.Repeat("a", 63), strings.Repeat("a", 65), strings.Repeat("g", 64)} {
		malformed = append(malformed, "pbkdf2-sha256$600000$"+parts[2]+"$"+digest)
	}
	malformed = append(malformed, strings.Replace(unicodePasswordVector, "pbkdf2-sha256", "sha256", 1))
	for index, encoded := range malformed {
		t.Run(fmt.Sprint(index), func(t *testing.T) {
			_, verifyErr := hasher.Verify("must-not-appear-in-errors", encoded)
			_, rehashErr := hasher.NeedsRehash(encoded)
			for _, err := range []error{verifyErr, rehashErr} {
				if !errors.Is(err, invalidPasswordHash()) || strings.Contains(err.Error(), "must-not-appear-in-errors") || err.Error() != invalidPasswordHash().Error() {
					t.Fatal("malformed hash lost its safe error classification", err)
				}
			}
		})
	}
}

func TestPasswordHasherCanBeShared(t *testing.T) {
	hasher, err := createPBKDF2PasswordHasher()
	if err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for index := 0; index < 8; index++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			matched, err := hasher.Verify("legacy-password-for-test", legacyPasswordVector)
			if err != nil || !matched {
				t.Error("shared adapter changed verification", err)
			}
		}()
	}
	workers.Wait()
}

func TestPasswordPrimitiveFailureIsPropagated(t *testing.T) {
	cause := errors.New("derivation unavailable")
	backend := NewPBKDF2PasswordAdapter(600000, 2400000, func(password, salt string, iterations int) ([]byte, error) {
		return nil, cause
	})
	encoded, err := backend.Hash("derivation-failure")
	if !errors.Is(err, cause) || encoded != "" {
		t.Fatal("failed derivation returned a usable password hash", err)
	}
	matched, err := backend.Verify("derivation-failure", unicodePasswordVector)
	if !errors.Is(err, cause) || matched {
		t.Fatal("verification swallowed a derivation failure", err)
	}
}
