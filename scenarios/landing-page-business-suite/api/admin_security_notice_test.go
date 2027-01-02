package main

import (
	"testing"

	"landing-page-business-suite-api/internal/adminsecurity"
	"landing-page-business-suite-api/internal/emaildelivery"
)

func TestAdminSecurityNoticeOccurrences(t *testing.T) {
	t.Setenv("TEST_DATABASE_URL", "")
	t.Setenv("EMAIL_FROM_ADDRESS", "account@example.invalid")
	db := setupTestDB(t)
	mail := &EmailService{mailer: &emaildelivery.Mailer{DB: db}}
	ctx := t.Context()
	send := func(to string, notice adminsecurity.Notice) {
		t.Helper()
		if err := mail.SendSecurityNotification(ctx, to, notice); err != nil {
			t.Fatal(err)
		}
	}
	const owner = "owner@example.invalid"
	first := adminsecurity.NewNotice(adminsecurity.RecoveryCodesRegenerated)
	results := make(chan error, 4)
	for range cap(results) {
		go func() { results <- mail.SendSecurityNotification(ctx, owner, first) }()
	}
	for range cap(results) {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	send("OWNER@example.invalid", first)
	send(owner, adminsecurity.NewNotice(adminsecurity.RecoveryCodesRegenerated))
	reset := adminsecurity.NewNotice(adminsecurity.CredentialReset)
	for _, to := range []string{owner, "other@example.invalid"} {
		send(to, reset)
		send(to, reset)
	}
	for range 2 {
		send(owner, adminsecurity.NoticeFor(adminsecurity.NewDevice, "private-session"))
		send(owner, adminsecurity.NoticeFor(adminsecurity.PasskeyAdded, "private-key"))
		send(owner, adminsecurity.NoticeFor(adminsecurity.PasskeyRemoved, "private-key"))
	}
	var total, distinct, recovery, recipients, unsafe int
	err := db.QueryRow(`SELECT count(*), count(DISTINCT idempotency_key),
 count(*) FILTER (WHERE text_body LIKE '%recovery codes were regenerated%'),
 count(DISTINCT recipient) FILTER (WHERE dedupe_key LIKE 'security:admin_credential_reset:%'),
 count(*) FILTER (WHERE expires_at IS NULL OR expires_at NOT BETWEEN
 requested_at + interval '23 hours 59 minutes' AND requested_at + interval '24 hours 1 minute' OR
 dedupe_key <> idempotency_key OR dedupe_key LIKE '%@%' OR
 concat(dedupe_key,subject,text_body,html_body) LIKE '%private-%' OR html_body LIKE '%href=%' OR
 text_body NOT LIKE '%trusted channel%' OR template_ref <> 'security.alert')
 FROM email_outbox WHERE purpose='security_alert'`).Scan(&total, &distinct, &recovery, &recipients, &unsafe)
	if err != nil {
		t.Fatal(err)
	}
	if total != 7 || distinct != total || recovery != 2 || recipients != 2 || unsafe != 0 {
		t.Fatalf("total=%d distinct=%d recovery changes=%d reset recipients=%d unsafe=%d", total, distinct, recovery, recipients, unsafe)
	}
}
