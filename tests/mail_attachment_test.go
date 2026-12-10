package kranbelk

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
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

func mailFile(t *testing.T, name, kind string, contents []byte) *MailAttachment {
	t.Helper()
	file, err := createMailAttachment(name, kind, contents)
	if err != nil {
		t.Fatal(err)
	}
	return file
}
func attachMail(t *testing.T, message *MailMessage, files ...*MailAttachment) {
	t.Helper()
	for _, file := range files {
		if err := message.Attach(file); err != nil {
			t.Fatal(err)
		}
	}
}
func assertMixedMail(t *testing.T, wire string, want *MailMessage) string {
	t.Helper()
	message, err := stdmail.ReadMessage(strings.NewReader(wire))
	if err != nil {
		t.Fatal(err)
	}
	kind, params, err := mime.ParseMediaType(message.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/mixed" || params["boundary"] == "" || message.Header.Get("Content-Transfer-Encoding") != "" {
		t.Fatal("invalid mixed MIME", message.Header, err)
	}
	boundary := params["boundary"]
	reader := multipart.NewReader(message.Body, boundary)
	body, err := reader.NextRawPart()
	if err != nil {
		t.Fatal(err)
	}
	if want.HtmlBody == "" {
		if body.Header.Get("Content-Transfer-Encoding") != "quoted-printable" || body.Header.Get("Content-Type") != "text/plain; charset=UTF-8" {
			t.Fatal("wrong plain body part", body.Header)
		}
		text, err := io.ReadAll(quotedprintable.NewReader(body))
		if err != nil || string(text) != normalizedMailBody(want.Text) {
			t.Fatal("text body changed", err, string(text))
		}
	} else {
		kind, params, err := mime.ParseMediaType(body.Header.Get("Content-Type"))
		if err != nil || kind != "multipart/alternative" || params["boundary"] == "" || params["boundary"] == boundary || body.Header.Get("Content-Transfer-Encoding") != "" {
			t.Fatal("wrong nested alternatives", body.Header, err)
		}
		alternative := multipart.NewReader(body, params["boundary"])
		for _, expected := range []struct{ kind, body string }{{"text/plain", want.Text}, {"text/html", want.HtmlBody}} {
			part, err := alternative.NextRawPart()
			if err != nil {
				t.Fatal(err)
			}
			kind, params, err := mime.ParseMediaType(part.Header.Get("Content-Type"))
			if err != nil || kind != expected.kind || !strings.EqualFold(params["charset"], "UTF-8") || part.Header.Get("Content-Transfer-Encoding") != "quoted-printable" {
				t.Fatal("wrong alternative header", part.Header, err)
			}
			text, err := io.ReadAll(quotedprintable.NewReader(part))
			if err != nil || string(text) != normalizedMailBody(expected.body) {
				t.Fatal("alternative changed", err, string(text))
			}
		}
		if _, err := alternative.NextRawPart(); !errors.Is(err, io.EOF) {
			t.Fatal("extra/unterminated alternative", err)
		}
	}
	for _, expected := range want.Attachments {
		part, err := reader.NextRawPart()
		if err != nil {
			t.Fatal("missing attachment", err)
		}
		disposition, params, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		if err != nil || disposition != "attachment" || params["filename"] != expected.Name() || part.Header.Get("Content-Type") != expected.ContentType() || part.Header.Get("Content-Transfer-Encoding") != "base64" {
			t.Fatal("bad attachment metadata", part.Header, err)
		}
		encoded, err := io.ReadAll(part)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(encoded), "\r\n") {
			if len(line) > 76 {
				t.Fatal("base64 line exceeds 76 bytes", len(line))
			}
		}
		decoded, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, bytes.NewReader(encoded)))
		if err != nil || !bytes.Equal(decoded, expected.Bytes()) {
			t.Fatal("attachment bytes changed", expected.Name(), err)
		}
	}
	if _, err := reader.NextRawPart(); !errors.Is(err, io.EOF) {
		t.Fatal("extra/unterminated mixed part", err)
	}
	return boundary
}

func TestMailAttachmentsMIMEAndTLS(t *testing.T) {
	binary := make([]byte, 256)
	for i := range binary {
		binary[i] = byte(i)
	}
	files := []*MailAttachment{mailFile(t, "報告書; v1.pdf", "APPLICATION/PDF", binary), mailFile(t, "empty.csv", "text/csv", nil)}
	messages := []*MailMessage{NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Files", "Readable\n.line"), htmlMail(t)}
	for _, message := range messages {
		attachMail(t, message, files...)
		var one, two bytes.Buffer
		if err := writeMailData(&one, message); err != nil {
			t.Fatal(err)
		}
		if err := writeMailData(&two, message); err != nil {
			t.Fatal(err)
		}
		if assertMixedMail(t, one.String(), message) == assertMixedMail(t, two.String(), message) {
			t.Fatal("mixed boundary reused")
		}
		certificate, roots := smtpTestCertificate(t)
		port, results := startSMTPTestServer(t, certificate, "deliver")
		smtp, err := createSMTPMailTransport("127.0.0.1", port, "user", "secret", 3*time.Second, roots)
		if err != nil {
			t.Fatal(err)
		}
		if err := sendMail(smtp.Adapter(), context.Background(), message); err != nil {
			t.Fatal(err)
		}
		result := awaitSMTPTestResult(t, results)
		if result.err != nil {
			t.Fatal(result.err)
		}
		assertMixedMail(t, result.capture.data, message)
	}
	for _, size := range []int{0, 1, 2, 3, 56, 57, 58, 114, 115} {
		message := NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Chunks", "")
		attachMail(t, message, mailFile(t, "chunk.bin", "application/octet-stream", bytes.Repeat([]byte{255}, size)))
		var output bytes.Buffer
		if err := writeMailData(&output, message); err != nil {
			t.Fatal(err)
		}
		assertMixedMail(t, output.String(), message)
	}
}

func TestMailAttachmentInputBoundsAndAtomicAppend(t *testing.T) {
	for _, name := range []string{"", ".", "..", "../secret", "a/b", "a\\b", "a:b", " name", "name ", "line\r\nBcc: bad", string([]byte{255}), "null\x00.bin", "tab\t.bin", "delete\x7f.bin", "control\u0085.bin", strings.Repeat("x", 256)} {
		if file, err := createMailAttachment(name, "application/pdf", nil); err == nil || file != nil {
			t.Fatal("invalid basename accepted")
		}
	}
	for _, kind := range []string{"", "pdf", "text/*", "*/plain", "application/pdf; name=x", "text/plain\r\nBcc: bad", "multipart/mixed", "MESSAGE/RFC822", "text/ plain", strings.Repeat("x", 128) + "/plain"} {
		if file, err := createMailAttachment("file.pdf", kind, nil); err == nil || file != nil {
			t.Fatal("invalid MIME type accepted", kind)
		}
	}
	if _, err := createMailAttachment("large.bin", "application/octet-stream", make([]byte, 5242881)); err == nil {
		t.Fatal("oversized file accepted")
	}
	if _, err := createMailAttachment(strings.Repeat("あ", 85), "application/octet-stream", nil); err != nil {
		t.Fatal("valid UTF-8 basename boundary refused", err)
	}
	data := make([]byte, 5242880)
	message := NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Limit", "Body")
	attachMail(t, message, mailFile(t, "one.bin", "application/octet-stream", data), mailFile(t, "two.bin", "application/octet-stream", data))
	if err := message.Attach(mailFile(t, "third.bin", "application/octet-stream", []byte{1})); err == nil || len(message.Attachments) != 2 {
		t.Fatal("aggregate limit mutated message")
	}
	if err := message.Attach(nil); err == nil || len(message.Attachments) != 2 {
		t.Fatal("nil append mutated message")
	}
	fake := createFakeMailTransport()
	defer fake.Close()
	if err := sendMail(fake.Adapter(), context.Background(), message); err != nil {
		t.Fatal("exact 10 MiB refused", err)
	}
	count := NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Count", "Body")
	for i := 0; i < 10; i++ {
		attachMail(t, count, mailFile(t, fmt.Sprintf("file%d", i), "application/octet-stream", nil))
	}
	if err := count.Attach(mailFile(t, "file10", "application/octet-stream", nil)); err == nil || len(count.Attachments) != 10 {
		t.Fatal("count limit mutated message")
	}
	duplicates := NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Names", "Body")
	attachMail(t, duplicates, mailFile(t, "Report.PDF", "application/pdf", nil))
	if err := duplicates.Attach(mailFile(t, "report.pdf", "application/pdf", nil)); err == nil || len(duplicates.Attachments) != 1 {
		t.Fatal("case-insensitive duplicate accepted")
	}
}

func TestMailAttachmentSnapshotsAndInvalidDirectFields(t *testing.T) {
	original := []byte{0, 1, 2, 255}
	file := mailFile(t, "data.bin", "APPLICATION/OCTET-STREAM", original)
	original[0] = 99
	copy := file.Bytes()
	copy[1] = 99
	if file.Size() != 4 || file.ContentType() != "application/octet-stream" || !bytes.Equal(file.Bytes(), []byte{0, 1, 2, 255}) {
		t.Fatal("attachment exposed mutable data")
	}
	message := NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Snapshot", "Body")
	attachMail(t, message, file)
	fake := createFakeMailTransport()
	defer fake.Close()
	if err := sendMail(fake.Adapter(), context.Background(), message); err != nil {
		t.Fatal(err)
	}
	message.Attachments[0] = nil
	saved := fake.Messages()
	if len(saved) != 1 || saved[0].Attachments[0] == nil {
		t.Fatal("message slice aliases history")
	}
	saved[0].Attachments[0].Bytes()[0] = 99
	saved[0].Attachments[0] = nil
	if !bytes.Equal(fake.Messages()[0].Attachments[0].Bytes(), []byte{0, 1, 2, 255}) {
		t.Fatal("history exposed attachment state")
	}
	invalids := [][]*MailAttachment{{nil}, {NewMailAttachment("../bad", "text/plain", nil)}, {NewMailAttachment("file", "multipart/mixed", nil)}, {NewMailAttachment("file", "application/octet-stream", make([]byte, 5242881))}}
	cause := errors.New("injected send failure")
	if err := fake.FailNext(cause); err != nil {
		t.Fatal(err)
	}
	called := false
	transport := MailTransport{Send: func(context.Context, *MailMessage) error { called = true; return nil }}
	for _, attachments := range invalids {
		message.Attachments = attachments
		if err := sendMail(transport, context.Background(), message); err == nil || called {
			t.Fatal("invalid direct field reached callback")
		}
		if err := fake.Send(context.Background(), message); err == nil {
			t.Fatal("fake accepted invalid attachment")
		}
		smtp, _ := createSMTPMailTransport("127.0.0.1", 1, "", "", time.Second, nil)
		if err := smtp.Send(context.Background(), message); err == nil || strings.Contains(err.Error(), "connect") {
			t.Fatal("invalid attachment reached SMTP dialing", err)
		}
	}
	message.Attachments = []*MailAttachment{file}
	if err := sendMail(fake.Adapter(), context.Background(), message); !errors.Is(err, cause) {
		t.Fatal("invalid send consumed failure", err)
	}
	if len(fake.Messages()) != 1 {
		t.Fatal("failed attachment mail entered history")
	}
}

func TestMailAttachmentMIMEPartialWriteErrors(t *testing.T) {
	cause := errors.New("writer failure")
	for _, message := range []*MailMessage{NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Files", "No final newline"), htmlMail(t)} {
		attachMail(t, message, mailFile(t, "file.bin", "application/octet-stream", bytes.Repeat([]byte{0, 255, 13, 10}, 17)), mailFile(t, "empty.bin", "application/octet-stream", nil))
		var full bytes.Buffer
		if err := writeMailData(&full, message); err != nil {
			t.Fatal(err)
		}
		for cut := 0; cut < full.Len(); cut++ {
			writer := &failingMailWriter{remaining: cut, cause: cause}
			if err := writeMailData(writer, message); !errors.Is(err, cause) {
				t.Fatal("partial multipart write reported success/lost error", cut, full.Len(), err)
			}
		}
	}
}

func TestMailAttachmentParallelFakeSends(t *testing.T) {
	fake := createFakeMailTransport()
	defer fake.Close()
	file := mailFile(t, "shared.bin", "application/octet-stream", []byte{0, 255})
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			message := NewMailMessage("sender@example.test", []string{"alice@example.test"}, "File", "Body")
			if err := message.Attach(file); err != nil {
				t.Error(err)
				return
			}
			if err := sendMail(fake.Adapter(), context.Background(), message); err != nil {
				t.Error(err)
			}
			message.Attachments[0] = nil
		}()
	}
	wg.Wait()
	if len(fake.Messages()) != 32 {
		t.Fatal("lost concurrent attachment mail")
	}
	for _, message := range fake.Messages() {
		if len(message.Attachments) != 1 || !bytes.Equal(message.Attachments[0].Bytes(), []byte{0, 255}) {
			t.Fatal("shared immutable attachment changed")
		}
	}
}
