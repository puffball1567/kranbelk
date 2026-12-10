package kranbelk

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestNotificationTemplateRenderingAndValidation(t *testing.T) {
	template, err := createNotificationTemplate("Report for {{name}}", "Hello {{name}}: {{status}}")
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{"name": "Alice", "status": "ready"}
	message, err := template.Render("alice@example.test", values)
	if err != nil {
		t.Fatal(err)
	}
	if message.Recipient != "alice@example.test" || message.Title != "Report for Alice" || message.Body != "Hello Alice: ready" {
		t.Fatalf("unexpected rendered notification: %#v", message)
	}
	values["name"] = "Changed"
	if message.Title != "Report for Alice" {
		t.Fatal("rendered message changed with input map")
	}
	if _, err := template.Render("alice@example.test", map[string]string{"name": "Alice"}); err == nil {
		t.Fatal("missing template value was silently rendered")
	}
	if _, err := template.Render("", values); err == nil {
		t.Fatal("empty recipient accepted")
	}
	if _, err := template.Render("alice@example.test", nil); err == nil {
		t.Fatal("missing values accepted")
	}

	badSources := [][2]string{
		{"", "body"}, {strings.Repeat("x", 8193), "body"},
		{"title", strings.Repeat("x", 65537)}, {"{{name", "body"}, {"title", "{{name"},
		{"{{.name}}", "body"}, {"title}}", "body"},
	}
	for i, source := range badSources {
		if _, err := createNotificationTemplate(source[0], source[1]); err == nil {
			t.Fatalf("invalid template source %d accepted", i)
		}
	}
	titleTemplate, err := createNotificationTemplate("{{name}}", "body")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := titleTemplate.Render("user", map[string]string{"name": "bad\nheader"}); err == nil {
		t.Fatal("rendered title line break accepted")
	}
	if _, err := titleTemplate.Render("user", map[string]string{"name": strings.Repeat("x", 513)}); err == nil {
		t.Fatal("oversized rendered title accepted")
	}
	bodyTemplate, err := createNotificationTemplate("title", "{{body}}")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bodyTemplate.Render("user", map[string]string{"body": strings.Repeat("x", 1048577)}); err == nil {
		t.Fatal("oversized rendered body accepted")
	}
	if _, err := titleTemplate.Render("user", map[string]string{"name": "  "}); err == nil {
		t.Fatal("blank rendered title accepted")
	}
}

func TestNotificationTemplateConcurrentRendering(t *testing.T) {
	template, err := createNotificationTemplate("Hi {{name}}", "Ready for {{name}}")
	if err != nil {
		t.Fatal(err)
	}
	const count = 32
	var wait sync.WaitGroup
	for i := 0; i < count; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			message, err := template.Render("user", map[string]string{"name": "Alice"})
			if err != nil || message.Title != "Hi Alice" || message.Body != "Ready for Alice" {
				t.Errorf("concurrent render: %#v, %v", message, err)
			}
		}()
	}
	wait.Wait()
}

func TestNotificationDispatcherMailSelectionAndFailure(t *testing.T) {
	mail := createFakeMailTransport()
	defer mail.Close()
	audit := createFakeNotificationChannel()
	defer audit.Close()
	mailChannel, err := mailNotificationChannel(mail.Adapter(), "sender@example.test")
	if err != nil {
		t.Fatal(err)
	}
	dispatcher := createNotificationDispatcher()
	defer dispatcher.Close()
	if err := dispatcher.Register("mail", mailChannel); err != nil {
		t.Fatal(err)
	}
	if err := dispatcher.Register("audit", audit.Adapter()); err != nil {
		t.Fatal(err)
	}
	template, err := createNotificationTemplate("Report {{id}}", "Report {{id}} is ready")
	if err != nil {
		t.Fatal(err)
	}
	message, err := template.Render("alice@example.test", map[string]string{"id": "42"})
	if err != nil {
		t.Fatal(err)
	}
	backend := errors.New("audit failed")
	if err := audit.FailNext(backend); err != nil {
		t.Fatal(err)
	}
	if err := dispatcher.SendVia([]string{"audit", "mail"}, context.Background(), message); !errors.Is(err, backend) {
		t.Fatalf("first channel failure lost: %v", err)
	}
	if len(mail.Messages()) != 0 {
		t.Fatal("later channel ran after a failure")
	}
	if err := dispatcher.SendVia([]string{"audit", "mail"}, context.Background(), message); err != nil {
		t.Fatal(err)
	}
	if len(audit.Notifications()) != 1 || len(mail.Messages()) != 1 || mail.Messages()[0].Subject != "Report 42" {
		t.Fatal("selected channels did not receive rendered notification")
	}
	if err := dispatcher.Send("mail", context.Background(), message); err != nil {
		t.Fatal(err)
	}
	if len(mail.Messages()) != 2 {
		t.Fatal("single-channel selection failed")
	}
	if err := dispatcher.Register("later", audit.Adapter()); err == nil {
		t.Fatal("registration after delivery accepted")
	}
}

func TestNotificationDispatcherValidationOrderingAndClose(t *testing.T) {
	dispatcher := createNotificationDispatcher()
	if err := dispatcher.Register("bad name", NotificationChannel{}); err == nil {
		t.Fatal("bad name accepted")
	}
	if err := dispatcher.Register("first", NotificationChannel{}); err == nil {
		t.Fatal("missing callback accepted")
	}
	var order []string
	if err := dispatcher.Register("first", NotificationChannel{Send: func(context.Context, *Notification) error {
		order = append(order, "first")
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if err := dispatcher.Register("first", NotificationChannel{Send: func(context.Context, *Notification) error { return nil }}); err == nil {
		t.Fatal("duplicate channel accepted")
	}
	if err := dispatcher.Register("second", NotificationChannel{Send: func(context.Context, *Notification) error {
		order = append(order, "second")
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	message := NewNotification("user", "Title", "Body")
	invalid := [][]string{nil, {"first", "first"}, {"bad name"}, make([]string, 17), {"first", "missing"}}
	for i, names := range invalid {
		if err := dispatcher.SendVia(names, context.Background(), message); err == nil {
			t.Fatalf("invalid channel selection %d accepted", i)
		}
	}
	if len(order) != 0 {
		t.Fatal("invalid selection partially delivered")
	}
	if err := dispatcher.SendVia([]string{"first"}, nil, message); err == nil {
		t.Fatal("nil context accepted")
	}
	if err := dispatcher.SendVia([]string{"first"}, context.Background(), nil); err == nil {
		t.Fatal("nil message accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := dispatcher.SendVia([]string{"first"}, ctx, message); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context lost: %v", err)
	}
	if err := dispatcher.SendVia([]string{"second", "first"}, context.Background(), message); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(order, []string{"second", "first"}) {
		t.Fatalf("channel order changed: %v", order)
	}
	dispatcher.Close()
	dispatcher.Close()
	if err := dispatcher.Send("first", context.Background(), message); err == nil {
		t.Fatal("closed dispatcher sent")
	}
	if err := dispatcher.Register("later", NotificationChannel{Send: func(context.Context, *Notification) error { return nil }}); err == nil {
		t.Fatal("closed dispatcher registered channel")
	}
}

func TestNotificationDispatcherCancellationAndCloseDuringSend(t *testing.T) {
	dispatcher := createNotificationDispatcher()
	ctx, cancel := context.WithCancel(context.Background())
	if err := dispatcher.Register("first", NotificationChannel{Send: func(context.Context, *Notification) error {
		cancel()
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	called := false
	if err := dispatcher.Register("second", NotificationChannel{Send: func(context.Context, *Notification) error {
		called = true
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	message := NewNotification("user", "Title", "Body")
	if err := dispatcher.SendVia([]string{"first", "second"}, ctx, message); !errors.Is(err, context.Canceled) || called {
		t.Fatalf("cancellation did not stop later channel: %v, called=%v", err, called)
	}
	dispatcher.Close()
	other := createNotificationDispatcher()
	if err := other.Register("close", NotificationChannel{Send: func(context.Context, *Notification) error {
		other.Close()
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if err := other.Register("later", NotificationChannel{Send: func(context.Context, *Notification) error {
		called = true
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if err := other.SendVia([]string{"close", "later"}, context.Background(), message); err != nil || !called {
		t.Fatalf("active send did not finish after close: %v, called=%v", err, called)
	}
}
