package kranbelk

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSecurityAuditPrivateReferencesAndMetadata(t *testing.T) {
	key := strings.Repeat("private-audit-key", 4)
	now := time.Date(2026, 11, 2, 17, 0, 0, 123, time.FixedZone("offset", 9*3600))
	var events []*SecurityEvent
	store := SecurityEventStore{Append: func(event *SecurityEvent) error { events = append(events, event); return nil }}
	auditor, err := createSecurityAuditorWithClock(store, key, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	// Identical raw values must still be separated across reference domains.
	details := SecurityEventContext{Actor: "192.0.2.1", Subject: "192.0.2.1", Source: "192.0.2.1", Correlation: "192.0.2.1"}
	if err := auditor.Record(SecurityActionLOGIN, SecurityOutcomeVERIFIED, details); err != nil {
		t.Fatal(err)
	}
	details.Source = "::ffff:192.0.2.1"
	if err := auditor.Record(SecurityActionCONFIRMATION, SecurityOutcomeDENIED, details); err != nil {
		t.Fatal(err)
	}
	one, two := events[0], events[1]
	if one.Id() == two.Id() || !csrfTokenPattern.MatchString(one.Id()) || !one.At().Equal(now) || one.At().Location() != time.UTC || one.Action() != "login" || one.Outcome() != "verified" || two.Action() != "confirmation" || two.Outcome() != "denied" {
		t.Fatal("incorrect immutable event metadata")
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte("kranbelk.security-audit:v1:identity:192.0.2.1"))
	if one.Subject() != hex.EncodeToString(mac.Sum(nil)) || one.Actor() != one.Subject() || one.Subject() != two.Subject() || one.Source() != two.Source() || one.KeyID() != two.KeyID() {
		t.Fatal("unstable or incorrectly domain-bound references")
	}
	for _, ref := range []string{one.Actor(), one.Subject(), one.Source(), one.Correlation(), one.KeyID()} {
		if decoded, err := hex.DecodeString(ref); err != nil || len(decoded) != 32 || strings.Contains(ref, key) || strings.Contains(ref, details.Subject) {
			t.Fatal("reference is not an opaque digest")
		}
	}
	if one.Source() == one.Subject() || one.Correlation() == one.Subject() || one.KeyID() == one.Subject() {
		t.Fatal("reference domains collapsed")
	}
	other, _ := createSecurityAuditor(store, strings.Repeat("different-key", 5))
	if err := other.Record(SecurityActionLOGIN, SecurityOutcomeDENIED, details); err != nil {
		t.Fatal(err)
	}
	if events[2].Subject() == one.Subject() || events[2].KeyID() == one.KeyID() {
		t.Fatal("key rotation did not separate aliases")
	}
}

func TestSecurityAuditBoundsConfigurationAndFailures(t *testing.T) {
	var events []*SecurityEvent
	store := SecurityEventStore{Append: func(event *SecurityEvent) error { events = append(events, event); return nil }}
	key := strings.Repeat("k", 32)
	auditor, err := createSecurityAuditor(store, key)
	if err != nil {
		t.Fatal(err)
	}
	for _, details := range []SecurityEventContext{
		{},
		{Actor: strings.Repeat("x", 512), Subject: strings.Repeat("あ", 170) + "ab", Source: "2001:db8::1", Correlation: strings.Repeat("x", 128)},
		{Actor: " alice ", Subject: strings.Repeat("x", 513), Correlation: strings.Repeat("x", 129)},
		{Actor: "\xff", Subject: " alice ", Correlation: " bad "},
	} {
		if err := auditor.Record(SecurityActionLOGIN, SecurityOutcomeDENIED, details); err != nil {
			t.Fatal("bounded malformed identities should still be auditable", err)
		}
	}
	if events[0].Subject() != "" || events[0].Actor() != "" || events[0].Source() != "" || events[0].Correlation() != "" {
		t.Fatal("absent references were invented")
	}
	if events[2].Subject() != events[3].Subject() || events[2].Actor() != events[3].Actor() || events[2].Correlation() != events[3].Correlation() || events[1].Subject() == events[2].Subject() {
		t.Fatal("invalid references did not use a bounded domain marker")
	}
	for _, source := range []string{"bad-ip", "192.0.2.1:80", strings.Repeat("x", 65)} {
		if err := auditor.Record(SecurityActionLOGIN, SecurityOutcomeDENIED, SecurityEventContext{Source: source}); err == nil {
			t.Fatal("invalid source reached append")
		}
	}
	if err := auditor.Record(SecurityAction(99), SecurityOutcomeDENIED, SecurityEventContext{}); err == nil {
		t.Fatal("unknown action reached append")
	}
	if err := auditor.Record(SecurityActionLOGIN, SecurityOutcome(99), SecurityEventContext{}); err == nil {
		t.Fatal("unknown outcome reached append")
	}
	if len(events) != 4 {
		t.Fatal("invalid event reached store")
	}
	for _, clock := range []func() time.Time{func() time.Time { return time.Time{} }, func() time.Time { return time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) }} {
		invalid, _ := createSecurityAuditorWithClock(store, key, clock)
		if err := invalid.Record(SecurityActionLOGIN, SecurityOutcomeDENIED, SecurityEventContext{}); err == nil {
			t.Fatal("invalid clock reached append")
		}
	}
	for _, secret := range []string{"", strings.Repeat("x", 31), strings.Repeat("x", 1025)} {
		if _, err := createSecurityAuditor(store, secret); err == nil {
			t.Fatal("invalid key accepted")
		}
	}
	if _, err := createSecurityAuditor(SecurityEventStore{}, key); err == nil {
		t.Fatal("missing append accepted")
	}
	if _, err := createSecurityAuditorWithClock(store, key, nil); err == nil {
		t.Fatal("missing clock accepted")
	}
	maximum, err := createSecurityAuditor(store, strings.Repeat("x", 1024))
	if err != nil {
		t.Fatal("upper key boundary refused", err)
	}
	if err := maximum.Record(SecurityActionLOGOUT, SecurityOutcomeCHANGED, SecurityEventContext{}); err != nil {
		t.Fatal(err)
	}
	cause := errors.New("audit unavailable")
	failed, _ := createSecurityAuditor(SecurityEventStore{Append: func(*SecurityEvent) error { return cause }}, key)
	if err := failed.Record(SecurityActionLOGIN, SecurityOutcomeVERIFIED, SecurityEventContext{}); !errors.Is(err, cause) {
		t.Fatal("audit backend error lost its identity", err)
	}
}

func TestSecurityAuditConcurrentActionsAndOutcomes(t *testing.T) {
	var mutex sync.Mutex
	seen := map[string]bool{}
	auditor, err := createSecurityAuditor(SecurityEventStore{Append: func(event *SecurityEvent) error {
		mutex.Lock()
		defer mutex.Unlock()
		if seen[event.Id()] {
			t.Error("duplicate event identifier")
		}
		seen[event.Id()] = true
		return nil
	}}, strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for _, action := range []SecurityAction{SecurityActionLOGIN, SecurityActionCONFIRMATION, SecurityActionREGISTRATION, SecurityActionPASSWORD_CHANGE, SecurityActionROLE_CHANGE, SecurityActionMFA_RECOVERY_ISSUE, SecurityActionLOGOUT, SecurityActionRESET_ADDRESS_CHANGE, SecurityActionRESET_ADDRESS_REMOVE, SecurityActionPASSWORD_RESET, SecurityActionMFA_ENABLE, SecurityActionMFA_REPLACE, SecurityActionMFA_DISABLE} {
		for _, outcome := range []SecurityOutcome{SecurityOutcomeVERIFIED, SecurityOutcomeDENIED, SecurityOutcomeUNAVAILABLE, SecurityOutcomeCHANGED, SecurityOutcomeCONFLICT} {
			group.Add(1)
			go func() {
				defer group.Done()
				if err := auditor.Record(action, outcome, SecurityEventContext{}); err != nil {
					t.Error(err)
				}
			}()
		}
	}
	group.Wait()
	if len(seen) != 65 {
		t.Fatal("events lost", len(seen))
	}
}

func TestAccountMutationAuditActionNames(t *testing.T) {
	var captured *SecurityEvent
	auditor, err := createSecurityAuditor(SecurityEventStore{Append: func(event *SecurityEvent) error {
		captured = event
		return nil
	}}, strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	for action, name := range map[SecurityAction]string{
		SecurityActionRESET_ADDRESS_CHANGE: "reset_address_change",
		SecurityActionRESET_ADDRESS_REMOVE: "reset_address_remove",
		SecurityActionPASSWORD_RESET:       "password_reset",
		SecurityActionMFA_ENABLE:           "mfa_enable",
		SecurityActionMFA_REPLACE:          "mfa_replace",
		SecurityActionMFA_DISABLE:          "mfa_disable",
	} {
		if err := auditor.Record(action, SecurityOutcomeCHANGED, SecurityEventContext{Actor: "owner", Subject: "owner"}); err != nil {
			t.Fatal(err)
		}
		if captured.Action() != name || captured.Outcome() != "changed" || captured.Actor() != captured.Subject() || captured.Actor() == "owner" {
			t.Fatal("account-mutation event changed its wire name or identity boundary")
		}
	}
}

func TestRejectedAuditConfigurationAndInputDoNotSampleClockOrAppend(t *testing.T) {
	clockCalls, appends := 0, 0
	clock := func() time.Time { clockCalls++; return time.Unix(100, 0) }
	store := SecurityEventStore{Append: func(*SecurityEvent) error { appends++; return nil }}
	key := strings.Repeat("k", 32)
	if _, err := createSecurityAuditorWithClock(SecurityEventStore{}, key, clock); err == nil {
		t.Fatal("missing append accepted")
	}
	if _, err := createSecurityAuditorWithClock(store, key, nil); err == nil {
		t.Fatal("missing clock accepted")
	}
	if _, err := createSecurityAuditorWithClock(store, "short", clock); err == nil {
		t.Fatal("invalid key accepted")
	}
	auditor, err := createSecurityAuditorWithClock(store, key, clock)
	if err != nil {
		t.Fatal(err)
	}
	if err := auditor.Record(SecurityAction(99), SecurityOutcomeDENIED, SecurityEventContext{}); err == nil {
		t.Fatal("invalid action accepted")
	}
	if err := auditor.Record(SecurityActionLOGIN, SecurityOutcome(99), SecurityEventContext{}); err == nil {
		t.Fatal("invalid outcome accepted")
	}
	if err := auditor.Record(SecurityActionLOGIN, SecurityOutcomeDENIED, SecurityEventContext{Source: "192.0.2.1:80"}); err == nil {
		t.Fatal("invalid source accepted")
	}
	if clockCalls != 0 || appends != 0 {
		t.Fatal("rejected configuration/input performed audit work", clockCalls, appends)
	}
	if err := auditor.Record(SecurityActionLOGIN, SecurityOutcomeVERIFIED, SecurityEventContext{Subject: "Alice", Source: "192.0.2.1"}); err != nil {
		t.Fatal(err)
	}
	if clockCalls != 1 || appends != 1 {
		t.Fatal("corrected audit did not append once", clockCalls, appends)
	}
}
