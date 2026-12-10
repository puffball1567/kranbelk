package kranbelk

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

func TestMailTransportSnapshotFailureAndClose(t *testing.T) {
	fake := createFakeMailTransport()
	transport := fake.Adapter()
	recipients := []string{"alice@example.test"}
	message := NewMailMessage("sender@example.test", recipients, "Welcome", "Hello")
	if err := sendMail(transport, context.Background(), message); err != nil {
		t.Fatal(err)
	}
	recipients[0] = "changed@example.test"
	message.Subject = "Changed"
	sent := fake.Messages()
	if len(sent) != 1 || sent[0].To[0] != "alice@example.test" || sent[0].Subject != "Welcome" {
		t.Fatalf("transport did not snapshot message: %#v", sent)
	}
	sent[0].To[0] = "mutated@example.test"
	if fake.Messages()[0].To[0] != "alice@example.test" {
		t.Fatal("message snapshot aliases stored recipients")
	}
	backend := errors.New("mail backend unavailable")
	if err := fake.FailNext(backend); err != nil {
		t.Fatal(err)
	}
	if err := sendMail(transport, context.Background(), NewMailMessage("sender@example.test", []string{"broken\r\naddress"}, "Hi", "Body")); err == nil {
		t.Fatal("invalid mail accepted")
	}
	if err := sendMail(transport, context.Background(), NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Hi", "Body")); !errors.Is(err, backend) {
		t.Fatalf("one-shot failure lost: %v", err)
	}
	if len(fake.Messages()) != 1 {
		t.Fatal("failed send was recorded")
	}
	if err := sendMail(transport, context.Background(), NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Hi", "Body")); err != nil {
		t.Fatal(err)
	}
	if len(fake.Messages()) != 2 {
		t.Fatal("recovered send was not recorded")
	}
	fake.Close()
	if err := fake.Send(context.Background(), NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Hi", "Body")); err == nil {
		t.Fatal("closed fake accepted send")
	}
	if err := fake.FailNext(backend); err == nil || len(fake.Messages()) != 0 {
		t.Fatal("closed fake retained data or accepted failure")
	}
}

func TestMailValidationAndContext(t *testing.T) {
	fake := createFakeMailTransport()
	defer fake.Close()
	valid := NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Subject", "Body")
	invalid := []*MailMessage{
		nil,
		NewMailMessage("invalid", valid.To, "Subject", "Body"),
		NewMailMessage("sender@example.test", nil, "Subject", "Body"),
		NewMailMessage("sender@example.test", []string{"invalid"}, "Subject", "Body"),
		NewMailMessage("sender@example.test", valid.To, " ", "Body"),
		NewMailMessage("sender@example.test", valid.To, "Header\nInjection", "Body"),
		NewMailMessage("sender@example.test", valid.To, strings.Repeat("x", 513), "Body"),
		NewMailMessage("sender@example.test", valid.To, "Subject", strings.Repeat("x", 1048577)),
	}
	for i, message := range invalid {
		if err := sendMail(fake.Adapter(), context.Background(), message); err == nil {
			t.Fatalf("invalid mail %d accepted", i)
		}
	}
	addresses := make([]string, 101)
	for i := range addresses {
		addresses[i] = "alice@example.test"
	}
	if err := sendMail(fake.Adapter(), context.Background(), NewMailMessage("sender@example.test", addresses, "Subject", "Body")); err == nil {
		t.Fatal("too many recipients accepted")
	}
	if err := sendMail(MailTransport{}, context.Background(), valid); err == nil {
		t.Fatal("missing send callback accepted")
	}
	if err := sendMail(fake.Adapter(), nil, valid); err == nil {
		t.Fatal("nil context accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sendMail(fake.Adapter(), ctx, valid); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	if err := fake.FailNext(nil); err == nil {
		t.Fatal("nil injected failure accepted")
	}
	if err := fake.Send(context.Background(), nil); err == nil {
		t.Fatal("fake accepted nil message directly")
	}
	if err := fake.Send(nil, valid); err == nil {
		t.Fatal("fake accepted nil context directly")
	}
	if err := fake.Send(ctx, valid); !errors.Is(err, context.Canceled) {
		t.Fatalf("fake lost direct cancellation: %v", err)
	}
	if len(fake.Messages()) != 0 {
		t.Fatal("invalid mail was recorded")
	}
}

func TestNotificationChannelsAndMailBridge(t *testing.T) {
	mailFake := createFakeMailTransport()
	defer mailFake.Close()
	channel, err := mailNotificationChannel(mailFake.Adapter(), "sender@example.test")
	if err != nil {
		t.Fatal(err)
	}
	notification := NewNotification("alice@example.test", "Status", "Ready")
	if err := sendNotification(channel, context.Background(), notification); err != nil {
		t.Fatal(err)
	}
	messages := mailFake.Messages()
	if len(messages) != 1 || messages[0].Sender != "sender@example.test" || messages[0].To[0] != notification.Recipient || messages[0].Subject != notification.Title || messages[0].Text != notification.Body {
		t.Fatalf("notification was not mapped to mail: %#v", messages)
	}
	if _, err := mailNotificationChannel(MailTransport{}, "sender@example.test"); err == nil {
		t.Fatal("missing transport callback accepted")
	}
	if _, err := mailNotificationChannel(mailFake.Adapter(), "bad address"); err == nil {
		t.Fatal("invalid sender accepted")
	}
	if err := sendNotification(channel, context.Background(), NewNotification("bad address", "Status", "Ready")); err == nil {
		t.Fatal("invalid email recipient accepted")
	}
	if err := sendNotification(channel, context.Background(), NewNotification("alice@example.test", "Bad\nSubject", "Ready")); err == nil {
		t.Fatal("header injection accepted")
	}
	if err := channel.Send(context.Background(), nil); err == nil {
		t.Fatal("mail channel accepted nil notification directly")
	}

	fake := createFakeNotificationChannel()
	notification = NewNotification("user-1", "Status", "Ready")
	if err := sendNotification(fake.Adapter(), context.Background(), notification); err != nil {
		t.Fatal(err)
	}
	notification.Body = "Changed"
	if got := fake.Notifications(); len(got) != 1 || got[0].Body != "Ready" {
		t.Fatalf("notification snapshot changed: %#v", got)
	}
	backend := errors.New("notification backend unavailable")
	if err := fake.FailNext(backend); err != nil {
		t.Fatal(err)
	}
	if err := sendNotification(fake.Adapter(), context.Background(), nil); err == nil {
		t.Fatal("nil notification accepted")
	}
	if err := sendNotification(fake.Adapter(), context.Background(), NewNotification("user-1", "Status", "Ready")); !errors.Is(err, backend) {
		t.Fatalf("one-shot failure lost: %v", err)
	}
	if err := sendNotification(fake.Adapter(), context.Background(), NewNotification("user-1", "Status", "Ready")); err != nil {
		t.Fatal(err)
	}
	fake.Close()
	if err := fake.Send(context.Background(), NewNotification("user-1", "Status", "Ready")); err == nil {
		t.Fatal("closed notification fake accepted send")
	}
	if err := fake.FailNext(backend); err == nil || len(fake.Notifications()) != 0 {
		t.Fatal("closed fake retained data or accepted failure")
	}
}

func TestNotificationValidationAndConcurrency(t *testing.T) {
	fake := createFakeNotificationChannel()
	defer fake.Close()
	invalid := []*Notification{
		nil,
		NewNotification("", "Title", "Body"),
		NewNotification(strings.Repeat("x", 513), "Title", "Body"),
		NewNotification("user", "", "Body"),
		NewNotification("user", strings.Repeat("x", 513), "Body"),
		NewNotification("user", "Title", strings.Repeat("x", 1048577)),
	}
	for i, notification := range invalid {
		if err := sendNotification(fake.Adapter(), context.Background(), notification); err == nil {
			t.Fatalf("invalid notification %d accepted", i)
		}
	}
	valid := NewNotification("user", "Title", "Body")
	if err := sendNotification(NotificationChannel{}, context.Background(), valid); err == nil {
		t.Fatal("missing channel callback accepted")
	}
	if err := sendNotification(fake.Adapter(), nil, valid); err == nil {
		t.Fatal("nil context accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sendNotification(fake.Adapter(), ctx, valid); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	if err := fake.FailNext(nil); err == nil {
		t.Fatal("nil injected failure accepted")
	}
	if err := fake.Send(context.Background(), nil); err == nil {
		t.Fatal("fake accepted nil notification directly")
	}
	if err := fake.Send(nil, valid); err == nil {
		t.Fatal("fake accepted nil context directly")
	}
	if err := fake.Send(ctx, valid); !errors.Is(err, context.Canceled) {
		t.Fatalf("fake lost direct cancellation: %v", err)
	}
	const count = 20
	var wait sync.WaitGroup
	for i := 0; i < count; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if err := sendNotification(fake.Adapter(), context.Background(), valid); err != nil {
				t.Error(err)
			}
		}()
	}
	wait.Wait()
	if len(fake.Notifications()) != count {
		t.Fatalf("concurrent sends lost: %d", len(fake.Notifications()))
	}
}

func TestRejectedNotificationPreservesRegistrationAndInjectedFailure(t *testing.T) {
	fake := createFakeNotificationChannel()
	defer fake.Close()
	dispatcher := createNotificationDispatcher()
	defer dispatcher.Close()
	cause := errors.New("next accepted delivery fails")
	if err := fake.FailNext(cause); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []*Notification{nil, NewNotification("", "Title", "Body")} {
		if err := fake.Send(context.Background(), invalid); err == nil {
			t.Fatal("invalid input accepted by fake")
		}
		if err := dispatcher.SendVia([]string{"mail"}, context.Background(), invalid); err == nil {
			t.Fatal("invalid input accepted by dispatcher")
		}
	}
	if err := dispatcher.Register("mail", fake.Adapter()); err != nil {
		t.Fatal("invalid input froze registration", err)
	}
	message := NewNotification("alice@example.test", "Title", "Body")
	if err := dispatcher.Send("mail", context.Background(), message); !errors.Is(err, cause) {
		t.Fatal("rejected input consumed injected failure", err)
	}
	if len(fake.Notifications()) != 0 {
		t.Fatal("rejected or failed notification entered history")
	}
	if err := dispatcher.Send("mail", context.Background(), message); err != nil {
		t.Fatal(err)
	}
	if len(fake.Notifications()) != 1 {
		t.Fatal("valid delivery was lost after rejection")
	}
}
