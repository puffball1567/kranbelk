package kranbelk

import (
	"context"
	"io"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"
	"time"
)

func TestResetMailStartupValidationHasNoIssuanceSideEffects(t *testing.T) {
	if err := validatePasswordResetMailOptions(resetMailOptions()); err != nil {
		t.Fatal(err)
	}
	for _, options := range []PasswordResetMailOptions{
		{Sender: "secret\r\nvalue", ResetURL: "https://example.test/reset"},
		{Sender: "security@example.test", ResetURL: "http://example.test/reset?secret=value"},
	} {
		if err := validatePasswordResetMailOptions(options); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("invalid configuration accepted or reflected private input")
		}
	}
}

func TestResetMailerUsesVerifiedSMTPAndRedeemsDecodedBody(t *testing.T) {
	_, broker, recipients := resetMailFixture(t)
	certificate, roots := smtpTestCertificate(t)
	port, results := startSMTPTestServer(t, certificate, "deliver")
	smtp, err := createSMTPMailTransport("127.0.0.1", port, "reset-user", "reset-secret", 3*time.Second, roots)
	if err != nil {
		t.Fatal(err)
	}
	mailer, err := createPasswordResetMailer(broker, recipients, smtp.Adapter(), resetMailOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer mailer.Close()
	if err := mailer.Send(context.Background(), "Alice"); err != nil {
		t.Fatal(err)
	}
	result := awaitSMTPTestResult(t, results)
	if result.err != nil {
		t.Fatal(result.err)
	}
	if len(result.capture.recipients) != 1 || !strings.Contains(result.capture.recipients[0], "alice@example.test") || !strings.Contains(result.capture.mailFrom, "security@example.test") || result.capture.auth == "" {
		t.Fatal("SMTP did not preserve the trusted reset envelope")
	}
	message, err := mail.ReadMessage(strings.NewReader(result.capture.data))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(message.Body))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(body), "\r\n", "\n")
	token := resetMailToken(t, NewMailMessage("", nil, "", text))
	if strings.Contains(result.capture.data[:strings.Index(result.capture.data, "\r\n\r\n")], token) || !strings.Contains(text, "https://example.test:8443/web/password-reset\n") {
		t.Fatal("token entered headers or the fixed form link changed")
	}
	if err := broker.Reset("Alice", token, "new"); err != nil {
		t.Fatal("decoded SMTP proof could not redeem", err)
	}
}

func TestResetMailerSMTPFailureRetainsProofWithoutPlaintextFallback(t *testing.T) {
	for _, mode := range []string{"no-starttls", "untrusted", "reject-queue"} {
		t.Run(mode, func(t *testing.T) {
			f, broker, recipients := resetMailFixture(t)
			certificate, roots := smtpTestCertificate(t)
			serverMode := mode
			if mode == "untrusted" {
				serverMode, roots = "deliver", nil
			}
			port, results := startSMTPTestServer(t, certificate, serverMode)
			smtp, err := createSMTPMailTransport("127.0.0.1", port, "reset-user", "reset-secret", 3*time.Second, roots)
			if err != nil {
				t.Fatal(err)
			}
			mailer, _ := createPasswordResetMailer(broker, recipients, smtp.Adapter(), resetMailOptions())
			defer mailer.Close()
			if err := mailer.Send(context.Background(), "Alice"); err == nil || f.challenge == nil || f.writes != 0 {
				t.Fatal("SMTP failure erased proof or changed credentials", err)
			}
			result := awaitSMTPTestResult(t, results)
			if mode != "reject-queue" && (result.capture.auth != "" || result.capture.mailFrom != "" || result.capture.data != "") {
				t.Fatal("SMTP sent credentials or token without verified TLS")
			}
		})
	}
}
