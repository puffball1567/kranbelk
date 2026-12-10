package kranbelk

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

func checkFakeAssertionFailure(t *testing.T, err error) {
	t.Helper()
	if err == nil || strings.Contains(err.Error(), "private-") {
		t.Fatal("assertion succeeded or disclosed recorded data", err)
	}
}

func TestFakeJobAssertionsUseAcceptedHistory(t *testing.T) {
	fake, err := createFakeJobQueue(8)
	if err != nil {
		t.Fatal(err)
	}
	defer fake.Close()
	ctx := context.Background()
	all := func(*Job) bool { return true }
	if err := fake.AssertNothingEnqueued(); err != nil {
		t.Fatal(err)
	}
	checkFakeAssertionFailure(t, fake.AssertEnqueued(nil, 0))
	checkFakeAssertionFailure(t, fake.AssertEnqueued(all, -1))
	for _, name := range []string{"private-note", "private-audit"} {
		if err := fake.Enqueue(ctx, NewJob(name, "private-payload")); err != nil {
			t.Fatal(err)
		}
	}
	if err := fake.AssertEnqueued(func(job *Job) bool { return job.Name == "private-note" && job.Payload == "private-payload" }, 1); err != nil {
		t.Fatal(err)
	}
	if err := fake.AssertEnqueued(func(*Job) bool { return false }, 0); err != nil {
		t.Fatal(err)
	}
	checkFakeAssertionFailure(t, fake.AssertEnqueued(all, 1))
	checkFakeAssertionFailure(t, fake.AssertNothingEnqueued())
	if _, err := fake.Take(ctx); err != nil {
		t.Fatal(err)
	}
	if err := fake.AssertEnqueued(all, 2); err != nil {
		t.Fatal(err)
	}
	backend := errors.New("private-backend")
	if err := fake.FailNext(backend); err != nil {
		t.Fatal(err)
	}
	if err := fake.AssertEnqueued(all, 2); err != nil {
		t.Fatal(err)
	}
	if err := fake.Enqueue(ctx, NewJob("next", "")); !errors.Is(err, backend) {
		t.Fatal("assertion consumed injected failure", err)
	}
	added := false
	if err := fake.AssertEnqueued(func(job *Job) bool {
		job.Name = "changed"
		job.Payload = "changed"
		_ = fake.Enqueued() // Matchers run outside the history lock.
		if !added {
			added = true
			if err := fake.Enqueue(ctx, NewJob("later", "")); err != nil {
				t.Error(err)
			}
		}
		return true
	}, 2); err != nil {
		t.Fatal("assertion observed a changing history", err)
	}
	if got := fake.Enqueued(); len(got) != 3 || got[0].Name != "private-note" || got[0].Payload != "private-payload" {
		t.Fatal("matcher changed history", got)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("matcher panic was swallowed")
			}
		}()
		_ = fake.AssertEnqueued(func(*Job) bool { panic("matcher") }, 3)
	}()
	if err := fake.AssertEnqueued(all, 3); err != nil {
		t.Fatal(err)
	}
	fake.Close()
	if err := fake.AssertNothingEnqueued(); err != nil {
		t.Fatal("closed history was not cleared", err)
	}
}

func TestFakeMailAssertionsUseIndependentMessageSnapshots(t *testing.T) {
	fake := createFakeMailTransport()
	defer fake.Close()
	ctx := context.Background()
	all := func(*MailMessage) bool { return true }
	if err := fake.AssertNothingSent(); err != nil {
		t.Fatal(err)
	}
	checkFakeAssertionFailure(t, fake.AssertSent(nil, 0))
	checkFakeAssertionFailure(t, fake.AssertSent(all, -1))
	for _, title := range []string{"private-report", "private-welcome"} {
		if err := sendMail(fake.Adapter(), ctx, NewMailMessage("sender@example.test", []string{"private-recipient@example.test", "other@example.test"}, title, "private-body")); err != nil {
			t.Fatal(err)
		}
	}
	if err := fake.AssertSent(func(message *MailMessage) bool {
		return message.Subject == "private-report" && len(message.To) == 2 && message.To[0] == "private-recipient@example.test"
	}, 1); err != nil {
		t.Fatal(err)
	}
	if err := fake.AssertSent(func(*MailMessage) bool { return false }, 0); err != nil {
		t.Fatal(err)
	}
	checkFakeAssertionFailure(t, fake.AssertSent(all, 1))
	checkFakeAssertionFailure(t, fake.AssertNothingSent())
	backend := errors.New("private-backend")
	if err := fake.FailNext(backend); err != nil {
		t.Fatal(err)
	}
	if err := fake.AssertSent(all, 2); err != nil {
		t.Fatal(err)
	}
	if err := fake.Send(ctx, NewMailMessage("sender@example.test", []string{"a@example.test"}, "next", "body")); !errors.Is(err, backend) {
		t.Fatal("assertion consumed injected failure", err)
	}
	added := false
	if err := fake.AssertSent(func(message *MailMessage) bool {
		message.To[0] = "changed@example.test"
		message.Text = "changed"
		_ = fake.Messages()
		if !added {
			added = true
			if err := fake.Send(ctx, NewMailMessage("sender@example.test", []string{"a@example.test"}, "later", "body")); err != nil {
				t.Error(err)
			}
		}
		return true
	}, 2); err != nil {
		t.Fatal("assertion observed a changing history", err)
	}
	if got := fake.Messages(); len(got) != 3 || got[0].Text != "private-body" || got[0].To[0] != "private-recipient@example.test" {
		t.Fatal("matcher changed history", got)
	}
	fake.Close()
	if err := fake.AssertNothingSent(); err != nil {
		t.Fatal(err)
	}
}

func TestFakeNotificationAssertionsUseSuccessfulDeliveries(t *testing.T) {
	fake := createFakeNotificationChannel()
	defer fake.Close()
	ctx := context.Background()
	all := func(*Notification) bool { return true }
	if err := fake.AssertNothingSent(); err != nil {
		t.Fatal(err)
	}
	checkFakeAssertionFailure(t, fake.AssertSent(nil, 0))
	checkFakeAssertionFailure(t, fake.AssertSent(all, -1))
	for _, title := range []string{"private-report", "private-welcome"} {
		if err := fake.Send(ctx, NewNotification("private-recipient", title, "private-body")); err != nil {
			t.Fatal(err)
		}
	}
	if err := fake.AssertSent(func(notification *Notification) bool {
		return notification.Title == "private-report" && notification.Recipient == "private-recipient"
	}, 1); err != nil {
		t.Fatal(err)
	}
	if err := fake.AssertSent(func(*Notification) bool { return false }, 0); err != nil {
		t.Fatal(err)
	}
	checkFakeAssertionFailure(t, fake.AssertSent(all, 1))
	checkFakeAssertionFailure(t, fake.AssertNothingSent())
	backend := errors.New("private-backend")
	if err := fake.FailNext(backend); err != nil {
		t.Fatal(err)
	}
	if err := fake.AssertSent(all, 2); err != nil {
		t.Fatal(err)
	}
	if err := fake.Send(ctx, NewNotification("someone", "next", "body")); !errors.Is(err, backend) {
		t.Fatal("assertion consumed injected failure", err)
	}
	added := false
	if err := fake.AssertSent(func(notification *Notification) bool {
		notification.Title = "changed"
		notification.Recipient = "changed"
		_ = fake.Notifications()
		if !added {
			added = true
			if err := fake.Send(ctx, NewNotification("someone", "later", "body")); err != nil {
				t.Error(err)
			}
		}
		return true
	}, 2); err != nil {
		t.Fatal("assertion observed a changing history", err)
	}
	if got := fake.Notifications(); len(got) != 3 || got[0].Title != "private-report" || got[0].Recipient != "private-recipient" {
		t.Fatal("matcher changed history", got)
	}
	fake.Close()
	if err := fake.AssertNothingSent(); err != nil {
		t.Fatal(err)
	}
}

func TestFakeAssertionsConcurrentWithHistoryWrites(t *testing.T) {
	jobs, err := createFakeJobQueue(64)
	if err != nil {
		t.Fatal(err)
	}
	defer jobs.Close()
	mail := createFakeMailTransport()
	defer mail.Close()
	notifications := createFakeNotificationChannel()
	defer notifications.Close()
	var workers sync.WaitGroup
	for i := 0; i < 32; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			ctx := context.Background()
			if err := jobs.Enqueue(ctx, NewJob("report", "data")); err != nil {
				t.Error(err)
			}
			if err := mail.Send(ctx, NewMailMessage("sender@example.test", []string{"a@example.test"}, "report", "data")); err != nil {
				t.Error(err)
			}
			if err := notifications.Send(ctx, NewNotification("a", "report", "data")); err != nil {
				t.Error(err)
			}
			if err := jobs.AssertEnqueued(func(job *Job) bool { job.Payload = "changed"; return false }, 0); err != nil {
				t.Error(err)
			}
			if err := mail.AssertSent(func(message *MailMessage) bool { message.To[0] = "changed@example.test"; return false }, 0); err != nil {
				t.Error(err)
			}
			if err := notifications.AssertSent(func(notification *Notification) bool { notification.Body = "changed"; return false }, 0); err != nil {
				t.Error(err)
			}
		}()
	}
	workers.Wait()
	if err := jobs.AssertEnqueued(func(job *Job) bool { return job.Payload == "data" }, 32); err != nil {
		t.Fatal(err)
	}
	if err := mail.AssertSent(func(message *MailMessage) bool { return message.To[0] == "a@example.test" }, 32); err != nil {
		t.Fatal(err)
	}
	if err := notifications.AssertSent(func(notification *Notification) bool { return notification.Body == "data" }, 32); err != nil {
		t.Fatal(err)
	}
}
