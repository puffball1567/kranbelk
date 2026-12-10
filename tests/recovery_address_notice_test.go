package kranbelk

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestRecoveryAddressNoticePrivacyAndDelivery(t *testing.T) {
	options := RecoveryAddressNoticeOptions{Sender: "Security <security@example.test>", SecurityURL: "https://EXAMPLE.TEST/account/help"}
	if err := validateRecoveryAddressNoticeOptions(options); err != nil {
		t.Fatal(err)
	}
	const account = "Alice\nBcc: unintended@example.test"
	quoted, _ := json.Marshal(account)
	fake := createFakeMailTransport()
	defer fake.Close()
	for index, removed := range []bool{false, true} {
		message, err := createRecoveryAddressNotice(account, "Previous <previous@example.test>", removed, options)
		if err != nil {
			t.Fatal(err)
		}
		action := "changed"
		if removed {
			action = "removed"
		}
		if message.Subject != "Recovery address "+action || message.Sender != options.Sender || len(message.To) != 1 || message.To[0] != "Previous <previous@example.test>" || message.HtmlBody != "" || len(message.Attachments) != 0 {
			t.Fatal("notice lost its fixed headers/plain-text boundary")
		}
		if !strings.Contains(message.Text, string(quoted)) || !strings.Contains(message.Text, "https://example.test/account/help\n") || strings.Contains(message.Text, account) || strings.Contains(message.Text, "confirmation token") || strings.Contains(message.Text, "?Token=") {
			t.Fatal("notice failed quoting, URL normalization or informational-only boundary")
		}
		if len(fake.Messages()) != index {
			t.Fatal("composing a notice delivered mail")
		}
		if err := sendMail(fake.Adapter(), context.Background(), message); err != nil {
			t.Fatal(err)
		}
		if len(fake.Messages()) != index+1 {
			t.Fatal("explicit delivery did not send the notice")
		}
	}
}

func TestRecoveryAddressNoticeRejectsInvalidInputs(t *testing.T) {
	valid := RecoveryAddressNoticeOptions{Sender: "security@example.test", SecurityURL: "https://example.test/help"}
	for _, subject := range []string{"", " Alice", "Alice ", strings.Repeat("x", 513), "bad\xff"} {
		if _, err := createRecoveryAddressNotice(subject, "old@example.test", false, valid); err == nil {
			t.Fatalf("accepted subject %q", subject)
		}
	}
	for _, recipient := range []string{"", "bad", "old@example.test\r\nBcc: extra@example.test", "bad\xff@example.test", strings.Repeat("x", 1025)} {
		if _, err := createRecoveryAddressNotice("Alice", recipient, false, valid); err == nil {
			t.Fatal("accepted invalid previous address")
		}
	}
	for _, options := range []RecoveryAddressNoticeOptions{
		{Sender: "bad", SecurityURL: valid.SecurityURL},
		{Sender: valid.Sender, SecurityURL: "http://example.test/help"},
		{Sender: valid.Sender, SecurityURL: "https://example.test/help?token=private"},
		{Sender: valid.Sender, SecurityURL: "https://example.test/help#private"},
	} {
		if err := validateRecoveryAddressNoticeOptions(options); err == nil {
			t.Fatal("accepted invalid notice settings")
		}
		if _, err := createRecoveryAddressNotice("Alice", "old@example.test", false, options); err == nil {
			t.Fatal("builder accepted invalid notice settings")
		}
	}
}
