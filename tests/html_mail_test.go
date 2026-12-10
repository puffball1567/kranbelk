package kranbelk

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	stdmail "net/mail"
	"strings"
	"sync"
	"testing"
	"time"
)

func htmlMail(t *testing.T) *MailMessage {
	t.Helper()
	message, err := createHTMLMailMessage("Sender <sender@example.test>", []string{"Alice <alice@example.test>", "bob@example.test"}, "報告 ready", "Text alternative\n.line\rLast\r\n", "<p>こんにちは &amp; <strong>report</strong></p>\n.\r\n<pre>--not-a-boundary</pre>")
	if err != nil {
		t.Fatal(err)
	}
	return message
}
func normalizedMailBody(body string) string {
	return strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\r", "\n"), "\n", "\r\n")
}
func assertHTMLMIME(t *testing.T, wire string, want *MailMessage) string {
	t.Helper()
	message, err := stdmail.ReadMessage(strings.NewReader(wire))
	if err != nil {
		t.Fatal(err)
	}
	kind, params, err := mime.ParseMediaType(message.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/alternative" || params["boundary"] == "" || message.Header.Get("MIME-Version") != "1.0" || message.Header.Get("Content-Transfer-Encoding") != "" {
		t.Fatal("invalid outer MIME headers", message.Header, err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject"))
	if err != nil || subject != want.Subject {
		t.Fatal("subject changed", subject, err)
	}
	reader := multipart.NewReader(message.Body, params["boundary"])
	for index, expected := range []struct{ kind, body string }{{"text/plain", want.Text}, {"text/html", want.HtmlBody}} {
		part, err := reader.NextRawPart()
		if err != nil {
			t.Fatal("missing alternative", index, err)
		}
		kind, params, err := mime.ParseMediaType(part.Header.Get("Content-Type"))
		if err != nil || kind != expected.kind || !strings.EqualFold(params["charset"], "UTF-8") || part.Header.Get("Content-Transfer-Encoding") != "quoted-printable" || part.Header.Get("Content-Disposition") != "" {
			t.Fatal("wrong MIME part", part.Header, err)
		}
		decoded, err := io.ReadAll(quotedprintable.NewReader(part))
		if err != nil || string(decoded) != normalizedMailBody(expected.body) {
			t.Fatalf("alternative %d changed: %q, %v", index, decoded, err)
		}
	}
	if _, err := reader.NextRawPart(); !errors.Is(err, io.EOF) {
		t.Fatal("extra/malformed alternative", err)
	}
	return params["boundary"]
}

func TestHTMLMailMIMEAndSecureSMTP(t *testing.T) {
	message := htmlMail(t)
	var first, second bytes.Buffer
	if err := writeMailData(&first, message); err != nil {
		t.Fatal(err)
	}
	if err := writeMailData(&second, message); err != nil {
		t.Fatal(err)
	}
	one := assertHTMLMIME(t, first.String(), message)
	two := assertHTMLMIME(t, second.String(), message)
	if one == two {
		t.Fatal("MIME boundary reused")
	}
	certificate, roots := smtpTestCertificate(t)
	port, results := startSMTPTestServer(t, certificate, "deliver")
	transport, err := createSMTPMailTransport("127.0.0.1", port, "user", "secret", 3*time.Second, roots)
	if err != nil {
		t.Fatal(err)
	}
	if err := sendMail(transport.Adapter(), context.Background(), message); err != nil {
		t.Fatal(err)
	}
	result := awaitSMTPTestResult(t, results)
	if result.err != nil {
		t.Fatal(result.err)
	}
	assertHTMLMIME(t, result.capture.data, message)
	if len(result.capture.recipients) != 2 || result.capture.auth == "" {
		t.Fatal("HTML delivery lost SMTP envelope/authentication")
	}
	// Rich content cannot bypass the existing TLS requirement.
	port, results = startSMTPTestServer(t, certificate, "no-starttls")
	transport, err = createSMTPMailTransport("127.0.0.1", port, "user", "secret", 3*time.Second, roots)
	if err != nil {
		t.Fatal(err)
	}
	if err := sendMail(transport.Adapter(), context.Background(), message); err == nil {
		t.Fatal("HTML was submitted without TLS")
	}
	result = awaitSMTPTestResult(t, results)
	if result.err != nil || result.capture.auth != "" || result.capture.mailFrom != "" || result.capture.data != "" {
		t.Fatal("HTML/credentials sent before TLS", result.err)
	}
}

func TestHTMLMailValidationAndTransportSnapshots(t *testing.T) {
	ctx := context.Background()
	fake := createFakeMailTransport()
	defer fake.Close()
	recipients := []string{"alice@example.test"}
	message, err := createHTMLMailMessage("sender@example.test", recipients, "Hello", "Readable", "<p>Readable</p>")
	if err != nil {
		t.Fatal(err)
	}
	recipients[0] = "changed@example.test"
	if message.To[0] != "alice@example.test" {
		t.Fatal("HTML factory aliased recipients")
	}
	if err := sendMail(fake.Adapter(), ctx, message); err != nil {
		t.Fatal(err)
	}
	message.HtmlBody = "changed"
	message.Text = "changed"
	message.To[0] = "changed@example.test"
	saved := fake.Messages()
	if len(saved) != 1 || saved[0].HtmlBody != "<p>Readable</p>" || saved[0].Text != "Readable" || saved[0].To[0] != "alice@example.test" {
		t.Fatal("HTML snapshot was not retained")
	}
	saved[0].HtmlBody = "mutated snapshot"
	saved[0].To[0] = "mutated@example.test"
	if current := fake.Messages()[0]; current.HtmlBody != "<p>Readable</p>" || current.To[0] != "alice@example.test" {
		t.Fatal("history exposed mutable state")
	}
	for _, input := range []struct{ sender, recipient, subject, text, html string }{
		{"sender@example.test", "alice@example.test", "Hi", "Text", ""},
		{"sender@example.test", "alice@example.test", "Hi", "Text", " \r\n"},
		{"sender@example.test", "alice@example.test", "Hi", " \t", "<p>Hi</p>"},
		{"sender@example.test", "alice@example.test", "Hi", string([]byte{255}), "<p>Hi</p>"},
		{"sender@example.test", "alice@example.test", "Hi", "Text", string([]byte{255})},
		{"sender@example.test", "alice@example.test", "Hi", "Text", strings.Repeat("x", 1048577)},
		{"sender@example.test", "alice@example.test", "Hi", strings.Repeat("x", 1048577), "<p>Hi</p>"},
		{"sender@example.test\r\nBcc: evil@example.test", "alice@example.test", "Hi", "Text", "<p>Hi</p>"},
		{"sender@example.test", "alice@example.test\r\nBcc: evil@example.test", "Hi", "Text", "<p>Hi</p>"},
		{"sender@example.test", "alice@example.test", "Hi\r\nBcc: evil@example.test", "Text", "<p>Hi</p>"},
	} {
		if message, err := createHTMLMailMessage(input.sender, []string{input.recipient}, input.subject, input.text, input.html); err == nil || message != nil {
			t.Fatal("invalid HTML mail accepted")
		}
	}
	// Every send revalidates public fields, including direct adapter entrypoints.
	invalid := htmlMail(t)
	invalid.HtmlBody = strings.Repeat("x", 1048577)
	var called bool
	transport := MailTransport{Send: func(context.Context, *MailMessage) error { called = true; return nil }}
	if err := sendMail(transport, ctx, invalid); err == nil || called {
		t.Fatal("mutated invalid message reached transport")
	}
	cause := errors.New("injected failure")
	if err := fake.FailNext(cause); err != nil {
		t.Fatal(err)
	}
	if err := fake.Send(ctx, invalid); err == nil {
		t.Fatal("fake accepted invalid HTML")
	}
	if err := fake.Send(ctx, htmlMail(t)); !errors.Is(err, cause) {
		t.Fatal("validation consumed the injected failure", err)
	}
	if len(fake.Messages()) != 1 {
		t.Fatal("failed HTML send entered history")
	}
	max, err := createHTMLMailMessage("sender@example.test", []string{"alice@example.test"}, "At limit", strings.Repeat("t", 1048576), strings.Repeat("h", 1048576))
	if err != nil {
		t.Fatal("maximum bodies refused", err)
	}
	if err := sendMail(fake.Adapter(), ctx, max); err != nil {
		t.Fatal(err)
	}
	// Legacy text-only messages retain their constructor and empty HTML field.
	plain := NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Plain", "")
	if plain.HtmlBody != "" {
		t.Fatal("legacy constructor enabled HTML")
	}
	if err := sendMail(fake.Adapter(), ctx, plain); err != nil {
		t.Fatal("legacy empty text changed", err)
	}
}

type failingMailWriter struct {
	remaining int
	cause     error
}

func (w *failingMailWriter) Write(value []byte) (int, error) {
	if len(value) <= w.remaining {
		w.remaining -= len(value)
		return len(value), nil
	}
	written := w.remaining
	w.remaining = 0
	return written, w.cause
}
func TestMailMIMEWriteFailures(t *testing.T) {
	// Cut the wire at every byte, including buffered QP writes and final boundaries.
	// No partial write may become a successful message.
	rich := htmlMail(t)
	rich.Text = strings.Repeat("long line & 日本語\n", 8)
	rich.HtmlBody = strings.Repeat("<p>日本語</p>\n", 8)
	plain := NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Plain", rich.Text)
	cause := errors.New("writer unavailable")
	for _, message := range []*MailMessage{plain, rich, NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Buffered tail", "unterminated tail")} {
		var complete bytes.Buffer
		if err := writeMailData(&complete, message); err != nil {
			t.Fatal(err)
		}
		for cut := 0; cut < complete.Len(); cut++ {
			writer := &failingMailWriter{cut, cause}
			if err := writeMailData(writer, message); !errors.Is(err, cause) {
				t.Fatal("partial output succeeded/lost error", cut, complete.Len(), err)
			}
		}
	}
}

func TestHTMLMailConcurrentFakeDelivery(t *testing.T) {
	fake := createFakeMailTransport()
	defer fake.Close()
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			message, err := createHTMLMailMessage("sender@example.test", []string{"alice@example.test"}, "Hello", "Readable", "<p>Readable</p>")
			if err != nil {
				t.Error(err)
				return
			}
			if err := sendMail(fake.Adapter(), context.Background(), message); err != nil {
				t.Error(err)
			}
			message.HtmlBody = "modified"
		}()
	}
	wg.Wait()
	saved := fake.Messages()
	if len(saved) != 32 {
		t.Fatal("lost concurrent sends", len(saved))
	}
	for _, message := range saved {
		if message.HtmlBody != "<p>Readable</p>" {
			t.Fatal("HTML changed after send")
		}
	}
}
