package kranbelk

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
)

func TestNotificationDeliveryJobAfterCommitAndWorkerContext(t *testing.T) {
	name, state := registerSQLProbe()
	db, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	queue, err := createFakeJobQueue(4)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	mail := createFakeMailTransport()
	defer mail.Close()
	mailChannel, err := mailNotificationChannel(mail.Adapter(), "sender@example.test")
	if err != nil {
		t.Fatal(err)
	}
	dispatcher := createNotificationDispatcher()
	defer dispatcher.Close()
	if err := dispatcher.Register("mail", mailChannel); err != nil {
		t.Fatal(err)
	}
	worker, err := createJobWorker(queue.Adapter())
	if err != nil {
		t.Fatal(err)
	}
	if err := registerNotificationJobHandler(worker, dispatcher); err != nil {
		t.Fatal(err)
	}

	channels := []string{"mail"}
	notification := NewNotification("alice@example.test", "Note saved", "Note 42 was saved")
	job, err := notificationDeliveryJob(channels, notification)
	if err != nil {
		t.Fatal(err)
	}
	channels[0] = "changed"
	notification.Body = "changed"
	requestContext, cancelRequest := context.WithCancel(context.Background())
	err = db.WithTransactionEvents(requestContext, nil, func(tx *sql.Tx, after *SQLAfterCommitEvents) error {
		if _, err := tx.ExecContext(requestContext, "INSERT INTO notes (id) VALUES (42)"); err != nil {
			return err
		}
		if err := after.EnqueueJob(queue.Adapter(), job); err != nil {
			return err
		}
		if len(queue.Enqueued()) != 0 || len(mail.Messages()) != 0 {
			t.Fatal("notification job escaped before commit")
		}
		return nil
	})
	if err != nil || state.commit != 1 || len(queue.Enqueued()) != 1 {
		t.Fatalf("committed note was not queued: %v, %+v", err, state)
	}
	cancelRequest()
	if err := worker.RunOne(context.Background()); err != nil {
		t.Fatal(err)
	}
	messages := mail.Messages()
	if len(messages) != 1 || messages[0].To[0] != "alice@example.test" || messages[0].Subject != "Note saved" || messages[0].Text != "Note 42 was saved" {
		t.Fatalf("worker did not send the committed snapshot: %#v", messages)
	}

	rollback := errors.New("save failed")
	err = db.WithTransactionEvents(context.Background(), nil, func(tx *sql.Tx, after *SQLAfterCommitEvents) error {
		if _, err := tx.ExecContext(context.Background(), "INSERT INTO notes (id) VALUES (43)"); err != nil {
			return err
		}
		if err := after.EnqueueJob(queue.Adapter(), job); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) || state.rollback != 1 || len(queue.Enqueued()) != 1 || len(mail.Messages()) != 1 {
		t.Fatalf("rolled-back save produced a notification: %v, %+v", err, state)
	}
}

func TestNotificationDeliveryJobValidationAndMalformedPayload(t *testing.T) {
	message := NewNotification("alice@example.test", "Title", "Body")
	for _, names := range [][]string{nil, {"mail", "mail"}, {"bad name"}, make([]string, 17)} {
		if _, err := notificationDeliveryJob(names, message); err == nil {
			t.Fatalf("invalid channel selection accepted: %v", names)
		}
	}
	if _, err := notificationDeliveryJob([]string{"mail"}, nil); err == nil {
		t.Fatal("nil notification accepted")
	}
	if _, err := notificationDeliveryJob([]string{"mail"}, NewNotification("user", "Title", strings.Repeat("x", 65536))); err == nil {
		t.Fatal("oversized serialized job accepted")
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
	dispatcher := createNotificationDispatcher()
	defer dispatcher.Close()
	if err := registerNotificationJobHandler(nil, dispatcher); err == nil {
		t.Fatal("nil worker accepted")
	}
	if err := registerNotificationJobHandler(worker, nil); err == nil {
		t.Fatal("nil dispatcher accepted")
	}
	if err := registerNotificationJobHandler(worker, dispatcher); err != nil {
		t.Fatal(err)
	}
	if err := registerNotificationJobHandler(worker, dispatcher); err == nil {
		t.Fatal("duplicate notification handler accepted")
	}
	for _, payload := range []string{"broken json", `{"Version":2}`, strings.Repeat("x", 65537)} {
		if err := enqueueJob(queue.Adapter(), context.Background(), NewJob("kranbelk.notification.send", payload)); len(payload) <= 65536 && err != nil {
			t.Fatal(err)
		} else if len(payload) > 65536 && err == nil {
			t.Fatal("oversized job entered queue")
		}
		if len(payload) <= 65536 {
			if err := worker.RunOne(context.Background()); err == nil {
				t.Fatalf("malformed notification job accepted: %q", payload)
			}
		}
	}
}
