package kranbelk

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestAccountRegistrationOrderingAndFailures(t *testing.T) {
	for _, scenario := range []string{"ok", "duplicate", "policy", "hash-error", "store-error", "empty-hash", "large-hash", "plaintext-hash", "empty-subject", "space-subject", "large-subject", "empty-password", "large-password"} {
		t.Run(scenario, func(t *testing.T) {
			cause := errors.New("registration dependency unavailable")
			hasher := credentialTestHasher()
			var sequence []string
			hasher.Hash = func(value string) (string, error) {
				sequence = append(sequence, "hash")
				switch scenario {
				case "hash-error":
					return "", cause
				case "empty-hash":
					return "", nil
				case "large-hash":
					return strings.Repeat("x", 4097), nil
				case "plaintext-hash":
					return value, nil
				}
				return "hash:" + value, nil
			}
			store := AccountRegistrationStore{Insert: func(subject, encoded string) (bool, error) {
				sequence = append(sequence, "insert")
				if subject != "alice" || encoded != "hash:password" {
					t.Fatal("storage received raw/incorrect registration data")
				}
				if scenario == "store-error" {
					return false, cause
				}
				return scenario != "duplicate", nil
			}}
			registrar, err := createAccountRegistrar(hasher, store, func(subject, password string) error {
				sequence = append(sequence, "policy")
				if subject != "alice" || password != "password" {
					t.Fatal("policy received changed input")
				}
				if scenario == "policy" {
					return cause
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			subject, password := "alice", "password"
			switch scenario {
			case "empty-subject":
				subject = ""
			case "space-subject":
				subject = " alice "
			case "large-subject":
				subject = strings.Repeat("a", 513)
			case "empty-password":
				password = ""
			case "large-password":
				password = strings.Repeat("x", 1025)
			}
			err = registrar.Register(subject, password)
			if (err == nil) != (scenario == "ok") {
				t.Fatal("incorrect registration outcome", err)
			}
			if scenario == "duplicate" && !errors.Is(err, accountAlreadyExists()) {
				t.Fatal("duplicate lost its identity", err)
			}
			if scenario == "policy" || strings.HasSuffix(scenario, "error") {
				if !errors.Is(err, cause) || errors.Is(err, accountAlreadyExists()) {
					t.Fatal("operational/policy error became a duplicate", err)
				}
			}
			if strings.HasSuffix(scenario, "subject") || strings.HasSuffix(scenario, "password") {
				if !errors.Is(err, registrationRejected()) || len(sequence) != 0 {
					t.Fatal("invalid bounds reached policy, hashing, or storage", err)
				}
			}
			if scenario == "ok" || scenario == "duplicate" {
				if strings.Join(sequence, ",") != "policy,hash,insert" {
					t.Fatal("registration ordering changed", sequence)
				}
			} else if scenario != "store-error" && strings.Contains(strings.Join(sequence, ","), "insert") {
				t.Fatal("failed validation/hash reached storage", sequence)
			}
		})
	}
}

func TestAccountRegistrationConfigurationAndBounds(t *testing.T) {
	policy := func(string, string) error { return nil }
	for index := 0; index < 5; index++ {
		calls := 0
		h := credentialTestHasher()
		h.Hash = func(string) (string, error) { calls++; return "hash", nil }
		h.Verify = func(string, string) (bool, error) { calls++; return true, nil }
		h.NeedsRehash = func(string) (bool, error) { calls++; return false, nil }
		store := AccountRegistrationStore{Insert: func(string, string) (bool, error) { calls++; return true, nil }}
		validate := func(string, string) error { calls++; return nil }
		switch index {
		case 0:
			h.Hash = nil
		case 1:
			h.Verify = nil
		case 2:
			h.NeedsRehash = nil
		case 3:
			store.Insert = nil
		case 4:
			validate = nil
		}
		if _, err := createAccountRegistrar(h, store, validate); err == nil {
			t.Fatal("nil registration callback accepted", index)
		}
		if calls != 0 {
			t.Fatal("invalid configuration executed a callback", index, calls)
		}
	}
	h := credentialTestHasher()
	h.Hash = func(string) (string, error) { return strings.Repeat("h", 4096), nil }
	called := 0
	store := AccountRegistrationStore{Insert: func(subject, encoded string) (bool, error) {
		called++
		if len(subject) != 512 || len(encoded) != 4096 {
			t.Fatal("registration boundary was changed")
		}
		return true, nil
	}}
	r, err := createAccountRegistrar(h, store, policy)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Register(strings.Repeat("s", 512), strings.Repeat("p", 1024)); err != nil || called != 1 {
		t.Fatal("boundary registration failed", err)
	}
}

func TestConcurrentRegistrationsCannotReplaceAnExistingAccount(t *testing.T) {
	var mutex sync.Mutex
	accounts := map[string]string{}
	store := AccountRegistrationStore{Insert: func(subject, encoded string) (bool, error) {
		mutex.Lock()
		defer mutex.Unlock()
		if _, found := accounts[subject]; found {
			return false, nil
		}
		accounts[subject] = encoded
		return true, nil
	}}
	registrar, err := createAccountRegistrar(credentialTestHasher(), store, func(string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		password string
		err      error
	}
	results := make(chan outcome, 8)
	for index := 0; index < 8; index++ {
		go func(index int) {
			password := fmt.Sprintf("candidate-%d", index)
			results <- outcome{password, registrar.Register("alice", password)}
		}(index)
	}
	winners := 0
	var winningHash string
	for index := 0; index < 8; index++ {
		result := <-results
		if result.err == nil {
			winners++
			winningHash = "hash:" + result.password
		} else if !errors.Is(result.err, accountAlreadyExists()) {
			t.Fatal(result.err)
		}
	}
	if winners != 1 || accounts["alice"] != winningHash {
		t.Fatal("concurrent registration overwrote credentials")
	}
	if err := registrar.Register("alice", "takeover"); !errors.Is(err, accountAlreadyExists()) || accounts["alice"] != winningHash {
		t.Fatal("duplicate registration reset an existing password", err)
	}
}
