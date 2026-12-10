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

type addressFixture struct {
	*resetFixture
	pending *RecoveryAddressChallenge
	active  string
}

func newAddressFixture() *addressFixture {
	return &addressFixture{resetFixture: newResetFixture(), active: "old@example.test"}
}
func (f *addressFixture) adapter() RecoveryAddressStore {
	return RecoveryAddressStore{
		Load: f.resetFixture.adapter().Load,
		Save: func(expected *PasswordCredential, address, digest string, expires time.Time) (bool, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.credential == nil || f.credential.Version() != expected.Version() || f.credential.PasswordHash() != expected.PasswordHash() || !expires.After(f.now()) {
				return false, nil
			}
			f.pending = NewRecoveryAddressChallenge(expected.Subject(), address, expected.Version(), digest, expires)
			return true, nil
		},
		Find: func(subject string) (*RecoveryAddressChallenge, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.pending == nil || f.pending.Subject() != subject {
				return nil, nil
			}
			return f.pending, nil
		},
		Replace: func(expected *RecoveryAddressChallenge) (bool, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.pending == nil || f.credential == nil || f.pending.Subject() != expected.Subject() || f.pending.Address() != expected.Address() || f.pending.Digest() != expected.Digest() || f.pending.Version() != expected.Version() || !f.pending.Expires().Equal(expected.Expires()) || !expected.Expires().After(f.now()) || f.credential.Version() != expected.Version() {
				return false, nil
			}
			f.active = expected.Address()
			f.credential = NewPasswordCredential(expected.Subject(), f.credential.PasswordHash(), "confirmed-"+expected.Digest())
			f.pending, f.challenge = nil, nil
			f.writes++
			return true, nil
		},
	}
}
func addressBroker(t *testing.T, f *addressFixture) *RecoveryAddressBroker {
	t.Helper()
	broker, err := createRecoveryAddressBrokerWithClock(f.adapter(), defaultRecoveryAddressOptions(), f.now)
	if err != nil {
		t.Fatal(err)
	}
	return broker
}

func TestRecoveryAddressPendingReissueConfirmationAndPurpose(t *testing.T) {
	f := newAddressFixture()
	broker := addressBroker(t, f)
	f.challenge = NewPasswordResetChallenge("Alice", "version-1", strings.Repeat("a", 64), f.now().Add(time.Minute))
	reset := f.challenge
	first, err := broker.Issue("Alice", "first@example.test", "version-1")
	if err != nil {
		t.Fatal(err)
	}
	if !validPasswordResetToken(first.Token()) || !first.Expires().Equal(f.now().Add(15*time.Minute)) || f.pending.Digest() == first.Token() || f.pending.Subject() != "Alice" || f.pending.Version() != "version-1" || f.pending.Address() != "first@example.test" || f.active != "old@example.test" || f.challenge != reset {
		t.Fatal("issuance published unverified address or reset proof")
	}
	second, err := broker.Issue("Alice", "second@example.test", "version-1")
	if err != nil || first.Token() == second.Token() {
		t.Fatal(err)
	}
	if err := broker.Confirm("Alice", first.Token(), "version-1"); !errors.Is(err, recoveryAddressRejected()) {
		t.Fatal("superseded token confirmed", err)
	}
	proof := f.pending
	f.pending = NewRecoveryAddressChallenge("Alice", proof.Address(), proof.Version(), passwordResetDigest("Alice", proof.Version(), second.Token(), proof.Expires()), proof.Expires())
	if err := broker.Confirm("Alice", second.Token(), "version-1"); !errors.Is(err, recoveryAddressRejected()) {
		t.Fatal("password reset purpose accepted", err)
	}
	f.pending = proof
	if err := broker.Confirm("Alice", second.Token(), "version-1"); err != nil {
		t.Fatal(err)
	}
	if f.active != "second@example.test" || f.pending != nil || f.challenge != nil || f.credential.PasswordHash() != "hash:old" || f.credential.Version() == "version-1" || f.writes != 1 {
		t.Fatal("confirmation was not an atomic address/binding/proof transition")
	}
	if err := broker.Confirm("Alice", second.Token(), "version-1"); !errors.Is(err, recoveryAddressRejected()) {
		t.Fatal("confirmation replay succeeded", err)
	}
}

func TestRecoveryAddressConfigurationAndInput(t *testing.T) {
	f := newAddressFixture()
	if _, err := createRecoveryAddressBroker(f.adapter(), defaultRecoveryAddressOptions()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 9; i++ {
		calls := 0
		store, options := f.adapter(), defaultRecoveryAddressOptions()
		store.Load = func(string) (*PasswordCredential, error) { calls++; return nil, nil }
		store.Save = func(*PasswordCredential, string, string, time.Time) (bool, error) { calls++; return true, nil }
		store.Find = func(string) (*RecoveryAddressChallenge, error) { calls++; return nil, nil }
		store.Replace = func(*RecoveryAddressChallenge) (bool, error) { calls++; return true, nil }
		clock := func() time.Time { calls++; return f.now() }
		switch i {
		case 0:
			store.Load = nil
		case 1:
			store.Save = nil
		case 2:
			store.Find = nil
		case 3:
			store.Replace = nil
		case 4:
			clock = nil
		case 5:
			options.Lifetime = time.Minute - 1
		case 6:
			options.Lifetime = time.Hour + 1
		case 7:
			options.Lifetime = time.Minute + 1
		case 8:
			options.Lifetime = 0
		}
		if _, err := createRecoveryAddressBrokerWithClock(store, options, clock); err == nil {
			t.Fatal("invalid broker options accepted")
		}
		if calls != 0 {
			t.Fatal("invalid address-verification configuration invoked a callback", i, calls)
		}
	}
	broker := addressBroker(t, f)
	for _, subject := range []string{"", " Alice", "bad\xff", strings.Repeat("s", 513)} {
		if _, err := broker.Issue(subject, "a@example.test", "version-1"); err == nil {
			t.Fatal("invalid subject issued")
		}
		if err := broker.Confirm(subject, strings.Repeat("A", 43), "version-1"); !errors.Is(err, recoveryAddressRejected()) {
			t.Fatal(err)
		}
	}
	for _, version := range []string{"", " v", strings.Repeat("v", 513)} {
		if _, err := broker.Issue("Alice", "a@example.test", version); err == nil {
			t.Fatal("invalid version issued")
		}
		if err := broker.Confirm("Alice", strings.Repeat("A", 43), version); err == nil {
			t.Fatal("invalid confirmation version")
		}
	}
	for _, address := range []string{"", "invalid", "bad\r\nBcc: evil@example.test", "bad\xff@example.test", strings.Repeat("a", 1025)} {
		if _, err := broker.Issue("Alice", address, "version-1"); err == nil {
			t.Fatal("invalid mailbox issued")
		}
	}
	if _, err := broker.Issue("missing", "a@example.test", "version-1"); !errors.Is(err, credentialsChanged()) {
		t.Fatal(err)
	}
	if _, err := broker.Issue("Alice", "a@example.test", "stale"); !errors.Is(err, credentialsChanged()) {
		t.Fatal(err)
	}
	if err := broker.Confirm("Alice", "noncanonical", "version-1"); !errors.Is(err, recoveryAddressRejected()) {
		t.Fatal(err)
	}
	if f.pending != nil {
		t.Fatal("invalid request persisted proof")
	}
}

func TestRecoveryAddressRejectsTamperedRecordsAndExpiredWrites(t *testing.T) {
	for _, mode := range []string{"missing", "subject", "version", "address", "address-swap", "digest", "deadline", "precision", "expired", "credential", "late-write"} {
		t.Run(mode, func(t *testing.T) {
			f := newAddressFixture()
			broker := addressBroker(t, f)
			ticket, _ := broker.Issue("Alice", "a@example.test", "version-1")
			proof := f.pending
			subject, address, version, digest, expires := proof.Subject(), proof.Address(), proof.Version(), proof.Digest(), proof.Expires()
			switch mode {
			case "missing":
				f.pending = nil
			case "subject":
				subject = "other"
			case "version":
				version = "other"
			case "address":
				address = "invalid"
			case "address-swap":
				address = "different@example.test"
			case "digest":
				digest = "not-a-digest"
			case "deadline":
				expires = expires.Add(time.Hour)
			case "precision":
				expires = expires.Add(time.Nanosecond)
			case "expired":
				f.clock.Store(expires.UnixMilli())
			case "credential":
				f.credential = NewPasswordCredential("Alice", "hash:new", "changed")
			}
			if mode != "missing" {
				f.pending = NewRecoveryAddressChallenge(subject, address, version, digest, expires)
			}
			if mode == "late-write" {
				store := f.adapter()
				load := store.Load
				store.Load = func(s string) (*PasswordCredential, error) {
					value, err := load(s)
					f.clock.Store(expires.UnixMilli())
					return value, err
				}
				broker, _ = createRecoveryAddressBrokerWithClock(store, defaultRecoveryAddressOptions(), f.now)
			}
			if err := broker.Confirm("Alice", ticket.Token(), "version-1"); !errors.Is(err, recoveryAddressRejected()) || f.writes != 0 || f.active != "old@example.test" {
				t.Fatal("invalid proof published address", err)
			}
		})
	}
	for _, year := range []int{1969, 9999} {
		f := newAddressFixture()
		f.clock.Store(time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli())
		broker := addressBroker(t, f)
		if _, err := broker.Issue("Alice", "a@example.test", "version-1"); err == nil {
			t.Fatal("out of range issue clock")
		}
		f.clock.Store(time.Now().UnixMilli())
		ticket, _ := broker.Issue("Alice", "a@example.test", "version-1")
		f.clock.Store(time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli())
		if err := broker.Confirm("Alice", ticket.Token(), "version-1"); err == nil {
			t.Fatal("out of range confirmation clock")
		}
	}
}

func TestRecoveryAddressCallbackFailuresAndConcurrentSingleUse(t *testing.T) {
	cause := errors.New("private store failure")
	for _, mode := range []string{"issue-load", "issue-save", "issue-cas", "find", "confirm-load", "replace", "replace-cas"} {
		t.Run(mode, func(t *testing.T) {
			f := newAddressFixture()
			broker := addressBroker(t, f)
			ticket, _ := broker.Issue("Alice", "a@example.test", "version-1")
			store := f.adapter()
			switch mode {
			case "issue-load", "confirm-load":
				store.Load = func(string) (*PasswordCredential, error) { return nil, cause }
			case "issue-save":
				store.Save = func(*PasswordCredential, string, string, time.Time) (bool, error) { return false, cause }
			case "issue-cas":
				store.Save = func(*PasswordCredential, string, string, time.Time) (bool, error) { return false, nil }
			case "find":
				store.Find = func(string) (*RecoveryAddressChallenge, error) { return nil, cause }
			case "replace":
				store.Replace = func(*RecoveryAddressChallenge) (bool, error) { return false, cause }
			case "replace-cas":
				store.Replace = func(*RecoveryAddressChallenge) (bool, error) { return false, nil }
			}
			broker, _ = createRecoveryAddressBrokerWithClock(store, defaultRecoveryAddressOptions(), f.now)
			var err error
			if strings.HasPrefix(mode, "issue-") {
				_, err = broker.Issue("Alice", "b@example.test", "version-1")
			} else {
				err = broker.Confirm("Alice", ticket.Token(), "version-1")
			}
			if err == nil || f.writes != 0 {
				t.Fatal("store failure ignored")
			}
			if !strings.HasSuffix(mode, "cas") && !errors.Is(err, cause) {
				t.Fatal("callback identity lost", err)
			}
		})
	}
	f := newAddressFixture()
	broker := addressBroker(t, f)
	ticket, _ := broker.Issue("Alice", "a@example.test", "version-1")
	var successes atomic.Int32
	var workers sync.WaitGroup
	for i := 0; i < 16; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			if err := broker.Confirm("Alice", ticket.Token(), "version-1"); err == nil {
				successes.Add(1)
			} else if !errors.Is(err, recoveryAddressRejected()) {
				t.Error(err)
			}
		}()
	}
	workers.Wait()
	if successes.Load() != 1 || f.writes != 1 {
		t.Fatal("concurrent confirmation published more than once")
	}
}

func recoveryMailOptions() RecoveryAddressMailOptions {
	return RecoveryAddressMailOptions{Sender: "security@example.test", ConfirmationURL: "https://EXAMPLE.TEST/account/recovery-address"}
}
func TestRecoveryAddressMailContainsOnlyPendingProofAndHonorsContext(t *testing.T) {
	f := newAddressFixture()
	f.clock.Store(time.Now().UnixMilli())
	broker := addressBroker(t, f)
	fake := createFakeMailTransport()
	defer fake.Close()
	var selected context.Context
	transport := MailTransport{Send: func(ctx context.Context, message *MailMessage) error {
		selected = ctx
		deadline, ok := ctx.Deadline()
		if !ok || deadline.After(time.Now().Add(time.Minute)) {
			t.Fatal("lost parent deadline")
		}
		return fake.Send(ctx, message)
	}}
	mailer, err := createRecoveryAddressMailer(broker, transport, recoveryMailOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer mailer.Close()
	parent, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := mailer.Send(parent, "Alice", "candidate@example.test", "version-1"); err != nil {
		t.Fatal(err)
	}
	message := fake.Messages()[0]
	token := resetMailToken(t, message)
	if f.active != "old@example.test" || message.To[0] != "candidate@example.test" || message.Subject != "Confirm your recovery address" || message.HtmlBody != "" || len(message.Attachments) != 0 || !strings.Contains(message.Text, "https://example.test/account/recovery-address\n") || strings.Contains(message.Subject, token) || strings.Contains(message.Text, "?Token=") {
		t.Fatal("mail published or exposed proof outside its body")
	}
	if !errors.Is(selected.Err(), context.Canceled) {
		t.Fatal("delivery context not cleaned up")
	}
	if err := broker.Confirm("Alice", token, "version-1"); err != nil {
		t.Fatal(err)
	}
}

func TestRecoveryAddressMailConfigurationFailuresAndAmbiguousDelivery(t *testing.T) {
	f := newAddressFixture()
	f.clock.Store(time.Now().UnixMilli())
	broker := addressBroker(t, f)
	fake := createFakeMailTransport()
	defer fake.Close()
	if _, err := createRecoveryAddressMailer(nil, fake.Adapter(), recoveryMailOptions()); err == nil {
		t.Fatal("nil broker accepted")
	}
	if _, err := createRecoveryAddressMailer(broker, MailTransport{}, recoveryMailOptions()); err == nil {
		t.Fatal("nil transport accepted")
	}
	bad := recoveryMailOptions()
	bad.ConfirmationURL = "http://example.test/confirm?token=x"
	if _, err := createRecoveryAddressMailer(broker, fake.Adapter(), bad); err == nil {
		t.Fatal("bad URL accepted")
	}
	for _, mailer := range []*RecoveryAddressMailer{NewRecoveryAddressMailer(nil, fake.Adapter(), recoveryMailOptions()), NewRecoveryAddressMailer(broker, MailTransport{}, recoveryMailOptions()), NewRecoveryAddressMailer(broker, fake.Adapter(), bad)} {
		if err := mailer.Send(context.Background(), "Alice", "a@example.test", "version-1"); err == nil {
			t.Fatal("direct constructor bypassed configuration")
		}
	}
	mailer, _ := createRecoveryAddressMailer(broker, fake.Adapter(), recoveryMailOptions())
	if err := mailer.Send(nil, "Alice", "a@example.test", "version-1"); err == nil {
		t.Fatal("nil context accepted")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := mailer.Send(canceled, "Alice", "a@example.test", "version-1"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := mailer.Send(context.Background(), "Alice", "invalid", "version-1"); err == nil {
		t.Fatal("invalid candidate sent")
	}
	cause := errors.New("acknowledgement lost")
	fake.FailNext(cause)
	if err := mailer.Send(context.Background(), "Alice", "a@example.test", "version-1"); !errors.Is(err, cause) || f.pending == nil {
		t.Fatal("ambiguous send erased pending proof", err)
	}
	mailer.Close()
	mailer.Close()
	if err := mailer.Send(context.Background(), "Alice", "a@example.test", "version-1"); err == nil {
		t.Fatal("closed mailer reopened")
	}
}

func TestRecoveryAddressMailCancellationOrCloseDuringIssue(t *testing.T) {
	for _, mode := range []string{"cancel", "close", "expired"} {
		t.Run(mode, func(t *testing.T) {
			f := newAddressFixture()
			f.clock.Store(time.Now().UnixMilli())
			if mode == "expired" {
				f.clock.Add(-int64(time.Hour / time.Millisecond))
			}
			store := f.adapter()
			save := store.Save
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var mailer *RecoveryAddressMailer
			store.Save = func(expected *PasswordCredential, address, digest string, expires time.Time) (bool, error) {
				if mode == "cancel" {
					cancel()
				}
				if mode == "close" {
					mailer.Close()
				}
				return save(expected, address, digest, expires)
			}
			broker, _ := createRecoveryAddressBrokerWithClock(store, defaultRecoveryAddressOptions(), f.now)
			fake := createFakeMailTransport()
			defer fake.Close()
			mailer, _ = createRecoveryAddressMailer(broker, fake.Adapter(), recoveryMailOptions())
			if err := mailer.Send(ctx, "Alice", "a@example.test", "version-1"); err == nil || f.pending == nil || len(fake.Messages()) != 0 {
				t.Fatal("post-issue cancellation delivered or erased proof", err)
			}
		})
	}
}
