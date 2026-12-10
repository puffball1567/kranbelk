package kranbelk

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

func resetTestRecipient(subject, address string) *PasswordResetRecipient {
	return NewPasswordResetRecipient(subject, address, "version-1")
}

func resetMailOptions() PasswordResetMailOptions {
	return PasswordResetMailOptions{Sender: "Security <security@example.test>", ResetURL: "https://EXAMPLE.TEST:8443/web/password-reset"}
}
func resetMailFixture(t *testing.T) (*resetFixture, *PasswordResetBroker, PasswordResetRecipients) {
	t.Helper()
	f := newResetFixture()
	f.clock.Store(time.Now().UnixMilli())
	recipients, err := createMemoryPasswordResetRecipients([]*PasswordResetRecipient{resetTestRecipient("Alice", "Alice <alice@example.test>"), resetTestRecipient("no-account", "missing@example.test")})
	if err != nil {
		t.Fatal(err)
	}
	return f, resetBroker(t, f), recipients
}
func resetMailToken(t *testing.T, message *MailMessage) string {
	t.Helper()
	token := regexp.MustCompile(`(?m)^[A-Za-z0-9_-]{43}$`).FindString(message.Text)
	if !validPasswordResetToken(token) {
		t.Fatal("mail has no canonical token")
	}
	return token
}

func TestResetMailUsesOnlyConfiguredDestinationAndPrivateBody(t *testing.T) {
	f, broker, recipients := resetMailFixture(t)
	transport := createFakeMailTransport()
	defer transport.Close()
	options := resetMailOptions()
	mailer, err := createPasswordResetMailer(broker, recipients, transport.Adapter(), options)
	if err != nil {
		t.Fatal(err)
	}
	options.ResetURL = "http://attacker.invalid/"
	for _, subject := range []string{"no-recipient", "alice", "no-account"} {
		if err := mailer.Send(context.Background(), subject); err != nil {
			t.Fatal(err)
		}
	}
	if len(transport.Messages()) != 0 || f.challenge != nil {
		t.Fatal("missing/unconfigured subject issued or sent proof")
	}
	if err := mailer.Send(context.Background(), "Alice"); err != nil {
		t.Fatal(err)
	}
	messages := transport.Messages()
	if len(messages) != 1 {
		t.Fatal("wrong send count")
	}
	message := messages[0]
	token := resetMailToken(t, message)
	if message.Sender != resetMailOptions().Sender || len(message.To) != 1 || message.To[0] != "Alice <alice@example.test>" || message.Subject != "Reset your password" || message.HtmlBody != "" || len(message.Attachments) != 0 {
		t.Fatal("reset mail changed its address/type boundary")
	}
	if !strings.Contains(message.Text, "https://example.test:8443/web/password-reset\n") || strings.Contains(message.Text, "?Token=") || strings.Contains(message.Subject, token) || strings.Contains(message.Sender, token) || strings.Contains(message.To[0], token) {
		t.Fatal("proof entered a URL/header")
	}
	if f.credential.PasswordHash() != "hash:old" || f.writes != 0 || f.challenge == nil || f.challenge.Digest() == token {
		t.Fatal("mail changed credentials or stored raw proof")
	}
	if err := broker.Reset("Alice", token, "new"); err != nil {
		t.Fatal(err)
	}
	if err := broker.Reset("Alice", token, "again"); !errors.Is(err, passwordResetRejected()) {
		t.Fatal("mailed token replay succeeded", err)
	}
}

func TestResetRecipientSnapshotValidationAndIsolation(t *testing.T) {
	entries := []*PasswordResetRecipient{resetTestRecipient("Alice", "first@example.test")}
	recipients, err := createMemoryPasswordResetRecipients(entries)
	if err != nil {
		t.Fatal(err)
	}
	entries[0] = resetTestRecipient("Alice", "changed@example.test")
	first, _ := recipients.Load("Alice")
	second, _ := recipients.Load("Alice")
	if first == second || first.Subject() != "Alice" || second.Address() != "first@example.test" || second.Version() != "version-1" {
		t.Fatal("mutable recipient snapshot")
	}
	if missing, err := recipients.Load("alice"); err != nil || missing != nil {
		t.Fatal("recipient lookup lost case")
	}
	if _, err := recipients.Load(" Alice "); !errors.Is(err, passwordResetRejected()) {
		t.Fatal(err)
	}
	for _, entries := range [][]*PasswordResetRecipient{
		{NewPasswordResetRecipient("Alice", "a@example.test", "")}, {NewPasswordResetRecipient("Alice", "a@example.test", " version")},
		{NewPasswordResetRecipient("Alice", "a@example.test", strings.Repeat("v", 513))},
		{nil}, {resetTestRecipient("", "a@example.test")}, {resetTestRecipient("bad ", "a@example.test")},
		{resetTestRecipient("A", "invalid")}, {resetTestRecipient("A", "a@example.test\r\nBcc: b@example.test")},
		{resetTestRecipient("bad\xff", "a@example.test")}, {resetTestRecipient("A", "bad\xff@example.test")},
		{resetTestRecipient("A", strings.Repeat("x", 1025))},
		{resetTestRecipient("A", "a@example.test"), resetTestRecipient("A", "b@example.test")}, make([]*PasswordResetRecipient, 100001),
	} {
		if _, err := createMemoryPasswordResetRecipients(entries); err == nil {
			t.Fatal("invalid recipient registry accepted")
		}
	}
	var large []*PasswordResetRecipient
	for index := 0; index < 18000; index++ {
		large = append(large, resetTestRecipient(strings.Repeat("s", 500)+fmt.Sprint(index), "a@example.test"))
	}
	if _, err := createMemoryPasswordResetRecipients(large); err == nil {
		t.Fatal("recipient byte budget was not enforced")
	}
	if _, err := createMemoryPasswordResetRecipients(nil); err != nil {
		t.Fatal("empty explicit registry rejected", err)
	}
	if _, err := recipients.Load("bad\xff"); !errors.Is(err, passwordResetRejected()) {
		t.Fatal("invalid UTF-8 subject was replaced", err)
	}
}

func TestResetMailerConfigurationAndDirectConstruction(t *testing.T) {
	_, broker, recipients := resetMailFixture(t)
	transport := createFakeMailTransport()
	defer transport.Close()
	for _, value := range []string{"", "http://example.test/reset", "https://example.test", "https://example.test/reset?", "https://example.test/reset?token=x", "https://example.test/reset#", "https://example.test/reset#x", "https://user:password@example.test/reset", "https://bad_host/reset", "https://example.test:0/reset", "https://example.test/reset/%", "https://example.test/reset/%0a", "https://example.test/reset/%5c", "https://example.test/a/../reset", "https://example.test/%2e/reset", "https://example.test/reset\n", "https://example.test\\reset", "https://example.test/" + strings.Repeat("x", 2048)} {
		options := resetMailOptions()
		options.ResetURL = value
		if _, err := createPasswordResetMailer(broker, recipients, transport.Adapter(), options); err == nil {
			t.Fatal("bad form URL accepted", value)
		}
		if err := NewPasswordResetMailer(broker, recipients, transport.Adapter(), options).Send(context.Background(), "Alice"); err == nil {
			t.Fatal("direct construction bypassed URL policy")
		}
	}
	options := resetMailOptions()
	options.Sender = "bad\naddress"
	if _, err := createPasswordResetMailer(broker, recipients, transport.Adapter(), options); err == nil {
		t.Fatal("bad sender accepted")
	}
	if _, err := createPasswordResetMailer(nil, recipients, transport.Adapter(), resetMailOptions()); err == nil {
		t.Fatal("nil broker accepted")
	}
	if _, err := createPasswordResetMailer(broker, PasswordResetRecipients{}, transport.Adapter(), resetMailOptions()); err == nil {
		t.Fatal("nil resolver accepted")
	}
	if _, err := createPasswordResetMailer(broker, recipients, MailTransport{}, resetMailOptions()); err == nil {
		t.Fatal("nil transport accepted")
	}
	if err := NewPasswordResetMailer(nil, recipients, transport.Adapter(), resetMailOptions()).Send(context.Background(), "Alice"); err == nil {
		t.Fatal("unsafe constructor sent mail")
	}
}

func TestResetMailerCallbackCancellationAndClose(t *testing.T) {
	for _, scenario := range []string{"nil-context", "canceled", "invalid-subject", "lookup-error", "foreign-subject", "bad-address", "canceled-lookup", "closed-lookup", "issue-error", "canceled-issue", "closed-issue", "expired-ticket"} {
		t.Run(scenario, func(t *testing.T) {
			f, broker, recipients := resetMailFixture(t)
			transport := createFakeMailTransport()
			defer transport.Close()
			cause := errors.New("private lookup or store error")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var mailer *PasswordResetMailer
			baseLoad := recipients.Load
			recipients.Load = func(subject string) (*PasswordResetRecipient, error) {
				switch scenario {
				case "lookup-error":
					return nil, cause
				case "foreign-subject":
					return resetTestRecipient("Bob", "b@example.test"), nil
				case "bad-address":
					return resetTestRecipient("Alice", "not-an-address"), nil
				case "canceled-lookup":
					cancel()
				case "closed-lookup":
					mailer.Close()
				}
				return baseLoad(subject)
			}
			store := f.adapter()
			save := store.Save
			store.Save = func(expected *PasswordCredential, digest string, expires time.Time) (bool, error) {
				switch scenario {
				case "issue-error":
					return false, cause
				case "canceled-issue":
					cancel()
				case "closed-issue":
					mailer.Close()
				}
				return save(expected, digest, expires)
			}
			broker, _ = createPasswordResetBrokerWithClock(credentialTestHasher(), store, func(string) error { return nil }, defaultPasswordResetOptions(), f.now)
			mailer, _ = createPasswordResetMailer(broker, recipients, transport.Adapter(), resetMailOptions())
			subject := "Alice"
			if scenario == "invalid-subject" {
				subject = " Alice "
			}
			if scenario == "nil-context" {
				ctx = nil
			}
			if scenario == "canceled" {
				cancel()
			}
			if scenario == "expired-ticket" {
				f.clock.Add(-int64(time.Hour / time.Millisecond))
			}
			err := mailer.Send(ctx, subject)
			if err == nil || len(transport.Messages()) != 0 {
				t.Fatal("failed/closed request sent reset mail", scenario)
			}
			if (scenario == "lookup-error" || scenario == "issue-error") && !errors.Is(err, cause) {
				t.Fatal("callback identity lost", err)
			}
			if strings.HasPrefix(scenario, "canceled") && !errors.Is(err, context.Canceled) {
				t.Fatal("cancellation lost", err)
			}
			if scenario == "expired-ticket" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("expired ticket reached transport", err)
			}
			if scenario != "canceled-issue" && scenario != "closed-issue" && scenario != "expired-ticket" && f.challenge != nil {
				t.Fatal("pre-issuance failure created proof")
			}
		})
	}
}

func TestResetMailerAmbiguousDeliveryFailureAndDeadline(t *testing.T) {
	f, broker, recipients := resetMailFixture(t)
	cause := errors.New("delivery acknowledgement lost")
	var messages []*MailMessage
	var delivery context.Context
	transport := MailTransport{Send: func(ctx context.Context, message *MailMessage) error {
		delivery = ctx
		messages = append(messages, message)
		if len(messages) == 1 {
			return cause
		}
		return nil
	}}
	mailer, _ := createPasswordResetMailer(broker, recipients, transport, resetMailOptions())
	parent, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := mailer.Send(parent, "Alice"); !errors.Is(err, cause) || f.challenge == nil || f.credential.PasswordHash() != "hash:old" {
		t.Fatal("delivery failure invented a rollback", err)
	}
	if deadline, ok := delivery.Deadline(); !ok {
		t.Fatal("delivery has no deadline")
	} else if expected, _ := parent.Deadline(); !deadline.Equal(expected) {
		t.Fatal("parent deadline extended")
	}
	if !errors.Is(delivery.Err(), context.Canceled) {
		t.Fatal("child delivery context was not cleaned up")
	}
	old := resetMailToken(t, messages[0])
	if err := mailer.Send(context.Background(), "Alice"); err != nil {
		t.Fatal(err)
	}
	if deadline, ok := delivery.Deadline(); !ok || !deadline.Equal(f.challenge.Expires()) {
		t.Fatal("transport can outlive ticket")
	}
	if err := broker.Reset("Alice", old, "new"); !errors.Is(err, passwordResetRejected()) {
		t.Fatal("retry did not replace old proof", err)
	}
	if err := broker.Reset("Alice", resetMailToken(t, messages[1]), "new"); err != nil {
		t.Fatal(err)
	}
}

func TestResetMailerConcurrentClose(t *testing.T) {
	_, broker, recipients := resetMailFixture(t)
	transport := createFakeMailTransport()
	defer transport.Close()
	mailer, _ := createPasswordResetMailer(broker, recipients, transport.Adapter(), resetMailOptions())
	var workers sync.WaitGroup
	for index := 0; index < 16; index++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			err := mailer.Send(context.Background(), "Alice")
			if err != nil && err.Error() != "password reset mailer is closed" {
				t.Error(err)
			}
		}()
	}
	workers.Add(1)
	go func() { defer workers.Done(); mailer.Close(); mailer.Close() }()
	workers.Wait()
	if err := mailer.Send(context.Background(), "Alice"); err == nil {
		t.Fatal("closed mailer restarted")
	}
}

func TestResetIssueForVersionRejectsStaleBindingWithoutReplacingProof(t *testing.T) {
	f := newResetFixture()
	broker := resetBroker(t, f)
	first, err := broker.IssueForVersion("Alice", "version-1")
	if err != nil || first == nil {
		t.Fatal("current binding failed", err)
	}
	proof := f.challenge
	for _, version := range []string{"", " version-1", strings.Repeat("v", 513)} {
		if _, err := broker.IssueForVersion("Alice", version); err == nil {
			t.Fatal("invalid expected version accepted")
		}
	}
	if ticket, err := broker.IssueForVersion("Alice", "old-version"); !errors.Is(err, credentialsChanged()) || ticket != nil || f.challenge != proof {
		t.Fatal("stale binding replaced existing proof", err)
	}
	if ticket, err := broker.IssueForVersion("missing", "version-1"); err != nil || ticket != nil {
		t.Fatal("missing account changed private nil result", err)
	}
	if _, err := broker.IssueForVersion(" Alice", "version-1"); !errors.Is(err, passwordResetRejected()) {
		t.Fatal("invalid subject accepted", err)
	}
}

func TestResetMailerPinsRecipientAcrossCredentialReadAndWriterCAS(t *testing.T) {
	for _, phase := range []string{"recipient-read", "credential-read", "delivery"} {
		t.Run(phase, func(t *testing.T) {
			f, _, recipients := resetMailFixture(t)
			rotate := func() {
				f.mu.Lock()
				defer f.mu.Unlock()
				// Contact rotation can change only the binding, keeping the hash.
				f.credential = NewPasswordCredential("Alice", "hash:old", "contact-2")
			}
			if phase == "recipient-read" {
				load := recipients.Load
				recipients.Load = func(subject string) (*PasswordResetRecipient, error) {
					value, err := load(subject)
					rotate()
					return value, err
				}
			}
			store := f.adapter()
			if phase == "credential-read" {
				load := store.Load
				store.Load = func(subject string) (*PasswordCredential, error) {
					value, err := load(subject)
					rotate()
					return value, err
				}
			}
			broker, err := createPasswordResetBrokerWithClock(credentialTestHasher(), store, func(string) error { return nil }, defaultPasswordResetOptions(), f.now)
			if err != nil {
				t.Fatal(err)
			}
			fake := createFakeMailTransport()
			defer fake.Close()
			transport := fake.Adapter()
			if phase == "delivery" {
				transport.Send = func(ctx context.Context, message *MailMessage) error { rotate(); return fake.Send(ctx, message) }
			}
			mailer, _ := createPasswordResetMailer(broker, recipients, transport, resetMailOptions())
			err = mailer.Send(context.Background(), "Alice")
			if phase == "delivery" {
				if err != nil || len(fake.Messages()) != 1 {
					t.Fatal("selected delivery failed", err)
				}
				if err := broker.Reset("Alice", resetMailToken(t, fake.Messages()[0]), "new"); !errors.Is(err, passwordResetRejected()) || f.writes != 0 {
					t.Fatal("already selected old-address token reset new binding", err)
				}
			} else if !errors.Is(err, credentialsChanged()) || len(fake.Messages()) != 0 || f.challenge != nil {
				t.Fatal("stale recipient issued/delivered proof", err)
			}
			fresh := PasswordResetRecipients{Load: func(subject string) (*PasswordResetRecipient, error) {
				return NewPasswordResetRecipient(subject, "new@example.test", "contact-2"), nil
			}}
			current, _ := createPasswordResetMailer(resetBroker(t, f), fresh, fake.Adapter(), resetMailOptions())
			if err := current.Send(context.Background(), "Alice"); err != nil {
				t.Fatal("fresh binding could not issue", err)
			}
			message := fake.Messages()[len(fake.Messages())-1]
			if message.To[0] != "new@example.test" {
				t.Fatal("fresh binding retained old address")
			}
		})
	}
}

func TestResetMailerRejectsUnboundDirectRecipient(t *testing.T) {
	f, broker, _ := resetMailFixture(t)
	fake := createFakeMailTransport()
	defer fake.Close()
	recipients := PasswordResetRecipients{Load: func(subject string) (*PasswordResetRecipient, error) {
		return NewPasswordResetRecipient(subject, "a@example.test", ""), nil
	}}
	mailer, _ := createPasswordResetMailer(broker, recipients, fake.Adapter(), resetMailOptions())
	if err := mailer.Send(context.Background(), "Alice"); err == nil || f.challenge != nil || len(fake.Messages()) != 0 {
		t.Fatal("direct recipient bypassed binding validation", err)
	}
}
