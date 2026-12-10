package kranbelk

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestAccountRoleChangeOrderingAndFailures(t *testing.T) {
	for _, scenario := range []string{"ok", "load-error", "nil", "other-subject", "empty-role", "large-role", "space-role", "empty-version", "space-version", "large-version", "authorize-error", "denied", "policy-error", "replace-error", "conflict"} {
		t.Run(scenario, func(t *testing.T) {
			cause := errors.New("policy or storage unavailable")
			var calls []string
			store := AccountRoleStore{
				Load: func(subject string) (*AccountRole, error) {
					calls = append(calls, "load")
					if subject != "alice" {
						t.Fatal(subject)
					}
					if scenario == "load-error" {
						return nil, cause
					}
					if scenario == "nil" {
						return nil, nil
					}
					name, role, version := subject, "reader", "v1"
					switch scenario {
					case "other-subject":
						name = "bob"
					case "empty-role":
						role = ""
					case "large-role":
						role = strings.Repeat("x", 129)
					case "space-role":
						role = " reader "
					case "empty-version":
						version = ""
					case "space-version":
						version = " v1 "
					case "large-version":
						version = strings.Repeat("x", 513)
					}
					return NewAccountRole(name, role, version), nil
				},
				Replace: func(expected *AccountRole, replacement string) (bool, error) {
					calls = append(calls, "replace")
					if expected.Subject() != "alice" || expected.Role() != "reader" || expected.Version() != "v1" || replacement != "admin" {
						t.Fatal("lost expected role snapshot")
					}
					if scenario == "replace-error" {
						return false, cause
					}
					return scenario != "conflict", nil
				},
			}
			changer, err := createAccountRoleChanger(store, func(expected *AccountRole, replacement string) (bool, error) {
				calls = append(calls, "authorize")
				if expected.Role() != "reader" || replacement != "admin" {
					t.Fatal("wrong authorization input")
				}
				if scenario == "authorize-error" {
					return false, cause
				}
				return scenario != "denied", nil
			}, func(role string) error {
				calls = append(calls, "policy")
				if role != "admin" {
					t.Fatal(role)
				}
				if scenario == "policy-error" {
					return cause
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			err = changer.Change("alice", "admin")
			if (err == nil) != (scenario == "ok") {
				t.Fatal("incorrect change outcome", err)
			}
			if strings.HasSuffix(scenario, "error") && !errors.Is(err, cause) {
				t.Fatal("lost error identity", err)
			}
			if scenario == "denied" && !errors.Is(err, accountRoleForbidden()) {
				t.Fatal(err)
			}
			if scenario == "conflict" && !errors.Is(err, accountRoleChanged()) {
				t.Fatal(err)
			}
			want := []string{"load"}
			switch scenario {
			case "authorize-error", "denied":
				want = append(want, "authorize")
			case "policy-error":
				want = append(want, "authorize", "policy")
			case "ok", "replace-error", "conflict":
				want = append(want, "authorize", "policy", "replace")
			}
			if !reflect.DeepEqual(calls, want) {
				t.Fatalf("callbacks %v, want %v", calls, want)
			}
		})
	}
}

func TestAccountRoleInputAndFactoryBoundaries(t *testing.T) {
	loads := 0
	store := AccountRoleStore{
		Load: func(subject string) (*AccountRole, error) {
			loads++
			return NewAccountRole(subject, strings.Repeat("r", 128), strings.Repeat("v", 512)), nil
		},
		Replace: func(*AccountRole, string) (bool, error) { return true, nil },
	}
	authorize := func(*AccountRole, string) (bool, error) { return true, nil }
	validate := func(string) error { return nil }
	for index := 0; index < 4; index++ {
		calls := 0
		value, auth, policy := store, authorize, validate
		value.Load = func(string) (*AccountRole, error) { calls++; return nil, nil }
		value.Replace = func(*AccountRole, string) (bool, error) { calls++; return true, nil }
		auth = func(*AccountRole, string) (bool, error) { calls++; return true, nil }
		policy = func(string) error { calls++; return nil }
		switch index {
		case 0:
			value.Load = nil
		case 1:
			value.Replace = nil
		case 2:
			auth = nil
		case 3:
			policy = nil
		}
		if _, err := createAccountRoleChanger(value, auth, policy); err == nil {
			t.Fatal("missing callback accepted", index)
		}
		if calls != 0 {
			t.Fatal("invalid role configuration invoked a callback", index, calls)
		}
	}
	changer, err := createAccountRoleChanger(store, authorize, validate)
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range [][2]string{{"", "admin"}, {strings.Repeat("a", 513), "admin"}, {" alice ", "admin"}, {"alice", ""}, {"alice", " admin "}, {"alice", strings.Repeat("r", 129)}} {
		if err := changer.Change(input[0], input[1]); !errors.Is(err, accountRoleRejected()) {
			t.Fatal("invalid base input accepted", err)
		}
	}
	if loads != 0 {
		t.Fatal("invalid input reached storage")
	}
	if err := changer.Change(strings.Repeat("a", 512), strings.Repeat("r", 128)); err != nil {
		t.Fatal("valid upper bounds rejected", err)
	}
}

func TestConcurrentAccountRoleChangesHaveOneWinner(t *testing.T) {
	var mutex sync.Mutex
	current := NewAccountRole("alice", "reader", "v1")
	ready, release := make(chan struct{}, 2), make(chan struct{})
	store := AccountRoleStore{
		Load: func(string) (*AccountRole, error) {
			mutex.Lock()
			snapshot := current
			mutex.Unlock()
			ready <- struct{}{}
			<-release
			return snapshot, nil
		},
		Replace: func(expected *AccountRole, role string) (bool, error) {
			mutex.Lock()
			defer mutex.Unlock()
			if expected.Version() != current.Version() {
				return false, nil
			}
			current = NewAccountRole(expected.Subject(), role, "v2")
			return true, nil
		},
	}
	changer, err := createAccountRoleChanger(store, func(*AccountRole, string) (bool, error) { return true, nil }, func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	go func() { results <- changer.Change("alice", "admin") }()
	go func() { results <- changer.Change("alice", "operator") }()
	<-ready
	<-ready
	close(release)
	first, second := <-results, <-results
	if !((first == nil && errors.Is(second, accountRoleChanged())) || (second == nil && errors.Is(first, accountRoleChanged()))) {
		t.Fatal("concurrent changes overwrote each other", first, second)
	}
}
