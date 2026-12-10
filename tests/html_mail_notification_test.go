package kranbelk

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func htmlNotificationChannel(t *testing.T, transport MailTransport, html string) NotificationChannel {
	t.Helper()
	template := mustHTMLMailTemplate(t, "Notice: {{title}}", "{{body}}", html)
	channel, err := htmlMailNotificationChannel(transport, "sender@example.test", template)
	if err != nil {
		t.Fatal(err)
	}
	return channel
}

func TestHTMLMailNotificationChannelMapsKnownValuesAndCapturesAdapter(t *testing.T) {
	key := struct{}{}
	ctx := context.WithValue(context.Background(), key, "worker")
	var message *MailMessage
	var reached bool
	transport := MailTransport{Send: func(got context.Context, value *MailMessage) error {
		if got.Value(key) != "worker" {
			t.Error("lost execution context")
		}
		message = value
		reached = true
		return nil
	}}
	channel := htmlNotificationChannel(t, transport, `<h1>{{title}}</h1><p>{{body}}</p><small>{{recipient}}</small>`)
	transport.Send = func(context.Context, *MailMessage) error { t.Error("channel did not capture adapter"); return nil }
	notification := NewNotification("alice@example.test", "Saved <note>", "Hello <script>alert(1)</script> & bye")
	if err := sendNotification(channel, ctx, notification); err != nil {
		t.Fatal(err)
	}
	if !reached || message.Sender != "sender@example.test" || len(message.To) != 1 || message.To[0] != notification.Recipient || message.Subject != "Notice: "+notification.Title || message.Text != notification.Body || message.HtmlBody != `<h1>Saved &lt;note&gt;</h1><p>Hello &lt;script&gt;alert(1)&lt;/script&gt; &amp; bye</p><small>alice@example.test</small>` {
		t.Fatal("incorrect notification mapping", message)
	}
	notification.Title = "changed"
	notification.Body = "changed"
	notification.Recipient = "changed@example.test"
	if strings.Contains(message.HtmlBody, "changed") || message.To[0] != "alice@example.test" {
		t.Fatal("mail retained mutable notification")
	}
	if len(message.Attachments) != 0 {
		t.Fatal("notification channel added unspecified files")
	}
}

func TestHTMLMailNotificationValidationContextAndFailures(t *testing.T) {
	template := mustHTMLMailTemplate(t, "{{title}}", "{{body}}", "<p>{{body}}</p>")
	valid := MailTransport{Send: func(context.Context, *MailMessage) error { return nil }}
	if _, err := htmlMailNotificationChannel(MailTransport{}, "sender@example.test", template); err == nil {
		t.Fatal("missing transport")
	}
	if _, err := htmlMailNotificationChannel(valid, "invalid", template); err == nil {
		t.Fatal("invalid sender")
	}
	if _, err := htmlMailNotificationChannel(valid, "sender@example.test", nil); err == nil {
		t.Fatal("missing template")
	}
	fake := createFakeMailTransport()
	defer fake.Close()
	channel, err := htmlMailNotificationChannel(fake.Adapter(), "sender@example.test", template)
	if err != nil {
		t.Fatal(err)
	}
	cause := errors.New("mail unavailable")
	if err := fake.FailNext(cause); err != nil {
		t.Fatal(err)
	}
	for _, notification := range []*Notification{nil, NewNotification("invalid-mail-address", "Title", "Text"), NewNotification("alice@example.test", "Bad\nHeader", "Text"), NewNotification("alice@example.test", "Title", "")} {
		if err := channel.Send(context.Background(), notification); err == nil {
			t.Fatal("invalid notification reached mail")
		}
	}
	notification := NewNotification("alice@example.test", "Title", "Text")
	if err := channel.Send(nil, notification); err == nil {
		t.Fatal("nil context accepted")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	missing := htmlNotificationChannel(t, fake.Adapter(), "<p>{{notProvided}}</p>")
	if err := missing.Send(canceled, notification); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation did not precede rendering", err)
	}
	if err := missing.Send(context.Background(), notification); err == nil {
		t.Fatal("unknown field silently rendered")
	}
	if len(fake.Messages()) != 0 {
		t.Fatal("invalid/rendering failure produced mail")
	}
	if err := channel.Send(context.Background(), notification); err != cause {
		t.Fatal("transport failure identity lost", err)
	}
	if len(fake.Messages()) != 0 {
		t.Fatal("failed delivery recorded")
	}
	if err := channel.Send(context.Background(), notification); err != nil || len(fake.Messages()) != 1 {
		t.Fatal("recovered channel did not send", err)
	}
}

func TestHTMLMailNotificationExistingQueueEnvelopeAndWorker(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	fake := createFakeMailTransport()
	defer fake.Close()
	dispatcher := createNotificationDispatcher()
	defer dispatcher.Close()
	channel := htmlNotificationChannel(t, fake.Adapter(), "<section>{{body}}</section>")
	if err := dispatcher.Register("mail", channel); err != nil {
		t.Fatal(err)
	}
	queue, err := createFakeJobQueue(4)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	worker, err := createJobWorker(queue.Adapter())
	if err != nil {
		t.Fatal(err)
	}
	if err := registerNotificationJobHandler(worker, dispatcher); err != nil {
		t.Fatal(err)
	}
	notification := NewNotification("alice@example.test", "Ready", "<draft> is ready")
	job, err := notificationDeliveryJob([]string{"mail"}, notification)
	if err != nil {
		t.Fatal(err)
	}
	var envelope map[string]any
	if err := json.Unmarshal([]byte(job.Payload), &envelope); err != nil {
		t.Fatal(err)
	}
	if len(envelope) != 5 || envelope["Version"] != float64(1) || strings.Contains(job.Payload, "<section>") {
		t.Fatal("producer serialized template/changed v1 envelope", job.Payload)
	}
	if err := enqueueJob(queue.Adapter(), ctx, job); err != nil {
		t.Fatal(err)
	}
	notification.Body = "changed"
	cancel()
	if len(fake.Messages()) != 0 {
		t.Fatal("producer sent mail")
	}
	if err := worker.RunOne(context.Background()); err != nil {
		t.Fatal(err)
	}
	messages := fake.Messages()
	if len(messages) != 1 || messages[0].Text != "<draft> is ready" || messages[0].HtmlBody != "<section>&lt;draft&gt; is ready</section>" {
		t.Fatal("worker did not render persisted values", messages)
	}
}

func TestHTMLMailNotificationOutboxAtomicRetryAndLateTemplate(t *testing.T) {
	options := defaultOutboxOptions()
	options.RetryDelay = 0
	f := newOutboxFixture(t, options)
	ctx := context.Background()
	fake := createFakeMailTransport()
	defer fake.Close()
	dispatcher := createNotificationDispatcher()
	defer dispatcher.Close()
	if err := dispatcher.Register("mail", htmlNotificationChannel(t, fake.Adapter(), "<section>{{body}}</section>")); err != nil {
		t.Fatal(err)
	}
	job, err := notificationDeliveryJob([]string{"mail"}, NewNotification("alice@example.test", "Report", "<draft> is ready"))
	if err != nil {
		t.Fatal(err)
	}
	cause := errors.New("rollback domain write")
	if err := f.db.WithTransaction(ctx, nil, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO business VALUES ('rollback')"); err != nil {
			return err
		}
		if _, err := f.box.Stage(ctx, tx, job); err != nil {
			return err
		}
		return cause
	}); !errors.Is(err, cause) || outboxCount(t, f, "1=1") != 0 || len(fake.Messages()) != 0 {
		t.Fatal("rollback escaped into mail", err)
	}
	id := stageOutbox(t, f, job)
	outage := errors.New("destination unavailable")
	if err := fake.FailNext(outage); err != nil {
		t.Fatal(err)
	}
	deliver := func(ctx context.Context, got string, saved *Job) error {
		if got != id {
			t.Error("stable job ID changed")
		}
		return deliverNotificationJob(ctx, dispatcher, saved.Payload)
	}
	if delivered, err := f.box.DeliverOne(ctx, deliver); delivered || !errors.Is(err, outage) || outboxCount(t, f, "state='pending' AND attempts=1") != 1 || len(fake.Messages()) != 0 {
		t.Fatal("failed mail was acknowledged/dropped", err)
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openSQLDatabase(ctx, "sqlite", f.source)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	box, err := createSQLiteJobOutboxWithClock(reopened, options, func() time.Time { return time.Unix(0, f.now.Load()) })
	if err != nil {
		t.Fatal(err)
	}
	// Consumers own layout/configuration. The v1 job does not freeze a template.
	updated := createNotificationDispatcher()
	defer updated.Close()
	if err := updated.Register("mail", htmlNotificationChannel(t, fake.Adapter(), "<article>Updated: {{body}}</article>")); err != nil {
		t.Fatal(err)
	}
	if delivered, err := box.DeliverOne(ctx, func(ctx context.Context, got string, saved *Job) error {
		if got != id {
			t.Error("retry changed identity")
		}
		return deliverNotificationJob(ctx, updated, saved.Payload)
	}); err != nil || !delivered {
		t.Fatal("restarted worker could not deliver", err)
	}
	if messages := fake.Messages(); len(messages) != 1 || messages[0].HtmlBody != "<article>Updated: &lt;draft&gt; is ready</article>" {
		t.Fatal("worker layout was not applied", messages)
	}
	pool, _ := reopened.Native()
	var remaining int
	if err := pool.QueryRow("SELECT COUNT(*) FROM kranbelk_job_outbox").Scan(&remaining); err != nil || remaining != 0 {
		t.Fatal("successful mail did not acknowledge", err, remaining)
	}
}

func TestHTMLMailNotificationConcurrentDispatch(t *testing.T) {
	fake := createFakeMailTransport()
	defer fake.Close()
	dispatcher := createNotificationDispatcher()
	defer dispatcher.Close()
	if err := dispatcher.Register("mail", htmlNotificationChannel(t, fake.Adapter(), "<p>{{body}}</p>")); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var sent atomic.Int32
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			value := strconv.Itoa(index)
			if err := dispatcher.Send("mail", context.Background(), NewNotification("alice@example.test", "Ready "+value, "<data-"+value+">")); err != nil {
				t.Error(err)
			} else {
				sent.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if sent.Load() != 32 || len(fake.Messages()) != 32 {
		t.Fatal("lost concurrent notifications", sent.Load())
	}
	seen := make(map[string]bool)
	for _, message := range fake.Messages() {
		value := strings.TrimPrefix(message.Subject, "Notice: Ready ")
		if seen[value] || message.Text != "<data-"+value+">" || message.HtmlBody != "<p>&lt;data-"+value+"&gt;</p>" {
			t.Fatal("mixed rendering data")
		}
		seen[value] = true
	}
}
