package kranbelk

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestPasswordResetNoticePrivatePlainTextComposition(t *testing.T) {
	options := PasswordResetNoticeOptions{Sender: "Security <security@example.test>", SecurityURL: "https://EXAMPLE.TEST/account/help"}
	if err := validatePasswordResetNoticeOptions(options); err != nil {
		t.Fatal(err)
	}
	const subject = "Alice\nBcc: unintended@example.test"
	quoted, _ := json.Marshal(subject)
	fake := createFakeMailTransport()
	defer fake.Close()
	message, err := createPasswordResetNotice(subject, "Confirmed <confirmed@example.test>", options)
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.Messages()) != 0 || message.Subject != "Password reset completed" || message.Sender != options.Sender || len(message.To) != 1 || message.To[0] != "Confirmed <confirmed@example.test>" || message.HtmlBody != "" || len(message.Attachments) != 0 {
		t.Fatal("notice sent mail or lost its fixed headers/plain-text boundary")
	}
	if !strings.Contains(message.Text, string(quoted)) || strings.Contains(message.Text, subject) || !strings.Contains(message.Text, "https://example.test/account/help\n") || strings.Contains(message.Text, "?Token=") || strings.Contains(message.Text, "private token") {
		t.Fatal("notice lost quoting, fixed URL or informational-only boundary")
	}
	if err := sendMail(fake.Adapter(), context.Background(), message); err != nil {
		t.Fatal(err)
	}
	if len(fake.Messages()) != 1 {
		t.Fatal("explicit delivery did not send the notice")
	}
}

func TestPasswordResetNoticeRejectsUntrustedInputs(t *testing.T) {
	valid := PasswordResetNoticeOptions{Sender: "security@example.test", SecurityURL: "https://example.test/help"}
	for _, subject := range []string{"", " Alice", "Alice ", strings.Repeat("x", 513), "bad\xff"} {
		if _, err := createPasswordResetNotice(subject, "confirmed@example.test", valid); err == nil {
			t.Fatal("accepted invalid subject")
		}
	}
	for _, recipient := range []string{"", "bad", "confirmed@example.test\r\nBcc: other@example.test", "bad\xff@example.test", strings.Repeat("x", 1025)} {
		if _, err := createPasswordResetNotice("Alice", recipient, valid); err == nil {
			t.Fatal("accepted invalid confirmed mailbox")
		}
	}
	for _, options := range []PasswordResetNoticeOptions{
		{Sender: "bad", SecurityURL: valid.SecurityURL},
		{Sender: valid.Sender, SecurityURL: "http://example.test/help"},
		{Sender: valid.Sender, SecurityURL: "https://example.test/help?token=private"},
		{Sender: valid.Sender, SecurityURL: "https://example.test/help#private"},
	} {
		if err := validatePasswordResetNoticeOptions(options); err == nil {
			t.Fatal("accepted invalid notice settings")
		}
		if _, err := createPasswordResetNotice("Alice", "confirmed@example.test", options); err == nil {
			t.Fatal("builder accepted invalid notice settings")
		}
	}
}
