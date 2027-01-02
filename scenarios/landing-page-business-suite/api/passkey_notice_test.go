package main

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"
	"landing-page-business-suite-api/internal/emaildelivery"
	"landing-page-business-suite-api/internal/passkeys"
)

func TestPasskeyNoticeTransaction(t *testing.T) {
	t.Setenv("TEST_DATABASE_URL", "")
	t.Setenv("EMAIL_FROM_ADDRESS", "account@example.invalid")
	db := setupTestDB(t)
	ctx := t.Context()
	user, err := newUserAuthServiceForTest(db, NewEmailService()).GetOrCreateUser(ctx, "buyer@example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	repo := newPasskeyCredentials(db, &EmailService{mailer: &emaildelivery.Mailer{DB: db}}, "https://accounts.example.invalid")
	save := func(id string) (string, error) {
		return repo.Save(ctx, user.ID, "accounts.example.invalid", "Chrome", webauthn.Credential{ID: []byte(id), PublicKey: []byte("fixture")})
	}
	check := func(active, notices int) {
		t.Helper()
		records, err := repo.List(ctx, user.ID)
		if err != nil || len(records) != active {
			t.Fatalf("keys=%d want=%d err=%v", len(records), active, err)
		}
		var count int
		err = db.QueryRow(`SELECT count(DISTINCT dedupe_key) FROM email_outbox WHERE purpose='passkey_notice' AND recipient=$1 AND idempotency_key=dedupe_key AND dedupe_key NOT LIKE '%@%' AND text_body LIKE '%https://accounts.example.invalid/account/security%' AND html_body LIKE '%href="https://accounts.example.invalid/account/security"%'`, user.Email).Scan(&count)
		if err != nil || count != notices {
			t.Fatalf("distinct notices=%d want=%d err=%v", count, notices, err)
		}
	}
	first, err := save("first")
	if err != nil {
		t.Fatal(err)
	}
	second, err := save("second")
	if err != nil {
		t.Fatal(err)
	}
	check(2, 2)
	if _, err = db.Exec("ALTER TABLE email_outbox ADD CONSTRAINT notice_failure CHECK (purpose <> 'passkey_notice') NOT VALID"); err != nil {
		t.Fatal(err)
	}
	if _, err = save("third"); err == nil {
		t.Fatal("committed registration without notice")
	}
	if err = repo.Revoke(ctx, user.ID, first); err == nil {
		t.Fatal("reported successful removal during write failure")
	}
	check(2, 2)
	if _, err = db.Exec("ALTER TABLE email_outbox DROP CONSTRAINT notice_failure"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{first, second} {
		if err = repo.Revoke(ctx, user.ID, id); err != nil {
			t.Fatal(err)
		}
		if err = repo.Revoke(ctx, user.ID, id); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("repeat removal: %v", err)
		}
	}
	check(0, 4)
}

func TestPasskeyNoticeWithoutTrustedLink(t *testing.T) {
	for _, origin := range []string{"", "http://example.invalid", "https://user@example.invalid", "javascript:alert(0)"} {
		m := passkeyNotice(passkeys.Change{ID: "id", Removed: true}, "sender@example.invalid", origin)
		if strings.Contains(m.HTMLBody, "href") || !strings.Contains(m.TextBody, "removed") || !strings.Contains(m.TextBody, "settings") {
			t.Error("expected plain navigation guidance")
		}
	}
}

func TestPasskeyNoticeAdminTransaction(t *testing.T) {
	t.Setenv("TEST_DATABASE_URL", "")
	t.Setenv("EMAIL_FROM_ADDRESS", "account@example.invalid")
	db := setupTestDB(t)
	ctx := t.Context()
	var owner int64
	if err := db.QueryRow("INSERT INTO admin_users (email,password_hash) VALUES ('owner@example.invalid','fixture') RETURNING id").Scan(&owner); err != nil {
		t.Fatal(err)
	}
	repo := newAdminPasskeyCredentials(db, &EmailService{mailer: &emaildelivery.Mailer{DB: db}})
	save := func(id string) (string, error) {
		return repo.Save(ctx, owner, "accounts.example.invalid", "Chrome", webauthn.Credential{ID: []byte(id), PublicKey: []byte("fixture")})
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	first, err := save("first")
	if err != nil {
		t.Fatal(err)
	}
	exec("ALTER TABLE email_outbox ADD CONSTRAINT notice_failure CHECK (purpose <> 'security_alert') NOT VALID")
	if id, err := save("second"); err == nil || id != "" {
		t.Fatal("registration succeeded without its alert")
	}
	if err := repo.Revoke(ctx, owner, first); err == nil || errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected queue failure, got %v", err)
	}
	if active, err := repo.List(ctx, owner); err != nil || len(active) != 1 || active[0].ID != first {
		t.Fatalf("rollback left %d active keys, err=%v", len(active), err)
	}
	exec("ALTER TABLE email_outbox DROP CONSTRAINT notice_failure")
	if err := repo.Revoke(ctx, owner+1, first); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("wrong owner: %v", err)
	}
	exec("UPDATE admin_users SET email='current@example.invalid' WHERE id=$1", owner)
	if err := repo.Revoke(ctx, owner, first); err != nil {
		t.Fatal(err)
	}
	if err := repo.Revoke(ctx, owner, first); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("repeat removal: %v", err)
	}
	if _, err := save("second"); err != nil {
		t.Fatal(err)
	}
	var total, added, removed int
	err = db.QueryRow(`SELECT count(*),
 count(*) FILTER (WHERE recipient='owner@example.invalid' AND text_body LIKE '%was added%'),
 count(*) FILTER (WHERE recipient='current@example.invalid' AND text_body LIKE '%was removed%')
 FROM email_outbox WHERE purpose='security_alert'`).Scan(&total, &added, &removed)
	if err != nil || total != 3 || added != 1 || removed != 1 {
		t.Fatalf("total=%d original addition=%d current removal=%d err=%v", total, added, removed, err)
	}
}
