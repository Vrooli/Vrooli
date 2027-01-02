package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/golang-jwt/jwt/v5"
	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	securityhttp "landing-page-business-suite-api/handlers/accountsecurity"

	"landing-page-business-suite-api/internal/accountsecurity"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/emaildelivery"
)

func TestProviderSubjectOwnership(t *testing.T) {
	t.Setenv("TEST_DATABASE_URL", "")
	t.Setenv("EMAIL_FROM_ADDRESS", "account@example.invalid")
	db := setupTestDB(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	mail := &EmailService{mailer: &emaildelivery.Mailer{DB: db}}
	service := accountsecurity.NewService(accountsecurity.Options{Store: db, LinkNotice: providerLinkNotice(mail, "https://accounts.example.invalid"), Now: func() time.Time { return now }})
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	type owner struct{ user, session, account string }
	customer := func(email string) owner {
		var o owner
		if err := db.QueryRow("INSERT INTO users(email,email_verified) VALUES($1,true) RETURNING id", email).Scan(&o.user); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(`INSERT INTO user_sessions(user_id,refresh_token_hash,authenticated_at,expires_at,absolute_expires_at)
    VALUES($1,$2,$3,$4,$4) RETURNING id`, o.user, o.user, now, now.Add(time.Hour)).Scan(&o.session); err != nil {
			t.Fatal(err)
		}
		a, err := businessaccount.NewSQLRepository(db).ResolveForUser(ctx, o.user, email, "")
		if err != nil {
			t.Fatal(err)
		}
		o.account = a.ID
		return o
	}
	a, b := customer("relay@example.invalid"), customer("other@example.invalid")
	type identity struct{ Issuer, Subject string }
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	provider := func(key identity) accountsecurity.ProviderTrust {
		return accountsecurity.ProviderTrust{Issuer: key.Issuer, ClientID: "website", Keys: map[string]*rsa.PublicKey{"local": &private.PublicKey}}
	}
	proof := func(key identity, nonce string) (accountsecurity.VerifiedSubject, error) {
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": key.Issuer, "sub": key.Subject, "aud": "website", "nonce": nonce, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(), "email": "relay@example.invalid"})
		token.Header["kid"] = "local"
		raw, err := token.SignedString(private)
		if err != nil {
			return accountsecurity.VerifiedSubject{}, err
		}
		return service.VerifyProviderSubject(provider(key), raw, nonce)
	}
	id := identity{Issuer: "https://provider.invalid", Subject: "CaseSensitive"}
	disabled := accountsecurity.NewService(accountsecurity.Options{Store: db})
	if _, err := disabled.BeginProviderLink(ctx, a.user, a.session, a.account, provider(id)); !errors.Is(err, accountsecurity.ErrSubjectUnavailable) {
		t.Fatal("link started without security notices")
	}
	link := func(o owner, key identity) error {
		nonce, err := service.BeginProviderLink(ctx, o.user, o.session, o.account, provider(key))
		if err != nil {
			return err
		}
		verified, err := proof(key, nonce)
		if err != nil {
			return err
		}
		return service.LinkVerifiedSubject(ctx, o.user, o.session, o.account, verified)
	}
	lookup := func(o owner, key identity, want string) {
		t.Helper()
		verified, err := proof(key, rand.Text())
		if err != nil {
			t.Fatal(err)
		}
		got, err := service.ResolveVerifiedSubject(ctx, o.account, verified)
		if got != want || (want == "" && !errors.Is(err, accountsecurity.ErrSubjectUnavailable)) || (want != "" && err != nil) {
			t.Fatalf("unexpected resolution: err=%v matched=%t", err, got == want)
		}
	}
	deny := func(o owner) {
		t.Helper()
		if err := link(o, id); !errors.Is(err, accountsecurity.ErrSubjectUnavailable) {
			t.Fatalf("unexpected link result: %v", err)
		}
	}
	deny(owner{a.user, b.session, a.account})
	deny(owner{a.user, a.session, b.account})
	for _, change := range []string{"authenticated_at=authenticated_at+interval '1 hour'", "authenticated_at=authenticated_at-interval '1 hour'", "auth_method='hosted_read'", "revoked=true", "expires_at=authenticated_at", "absolute_expires_at=authenticated_at"} {
		exec("UPDATE user_sessions SET "+change+" WHERE id=$1", a.session)
		deny(a)
		exec("UPDATE user_sessions SET authenticated_at=$2,expires_at=$3,absolute_expires_at=$3,revoked=false,auth_method='email_code' WHERE id=$1", a.session, now, now.Add(time.Hour))
	}
	begin := func() accountsecurity.VerifiedSubject {
		nonce, err := service.BeginProviderLink(ctx, a.user, a.session, a.account, provider(id))
		if err != nil {
			t.Fatal(err)
		}
		verified, err := proof(id, nonce)
		if err != nil {
			t.Fatal(err)
		}
		return verified
	}
	consume := func(o owner, v accountsecurity.VerifiedSubject) error {
		return service.LinkVerifiedSubject(ctx, o.user, o.session, o.account, v)
	}
	purge := func(want int64) {
		t.Helper()
		if n, err := service.PurgeProviderLinks(ctx); err != nil || n != want {
			t.Fatalf("purged %d intents, want %d, err=%v", n, want, err)
		}
	}
	begin()
	exec("UPDATE user_sessions SET revoked=true WHERE id=$1", a.session)
	purge(1)
	exec("UPDATE user_sessions SET revoked=false WHERE id=$1", a.session)
	expired := begin()
	now = now.Add(6 * time.Minute)
	if !errors.Is(consume(a, expired), accountsecurity.ErrSubjectUnavailable) {
		t.Fatal("expired intent accepted")
	}
	purge(1)
	purge(0)
	superseded := begin()
	valid := begin()
	purge(0)
	if !errors.Is(consume(a, superseded), accountsecurity.ErrSubjectUnavailable) {
		t.Fatal("superseded intent accepted")
	}
	if !errors.Is(consume(b, valid), accountsecurity.ErrSubjectUnavailable) {
		t.Fatal("intent moved between owners")
	}
	lookup(a, id, "")
	exec("ALTER TABLE email_outbox ADD CONSTRAINT notice_failure CHECK (purpose <> 'security_alert') NOT VALID")
	if err := consume(a, valid); err == nil || errors.Is(err, accountsecurity.ErrSubjectUnavailable) {
		t.Fatalf("expected notice failure, got %v", err)
	}
	lookup(a, id, "")
	exec("ALTER TABLE email_outbox DROP CONSTRAINT notice_failure")
	if err := consume(a, valid); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(consume(a, valid), accountsecurity.ErrSubjectUnavailable) {
		t.Fatal("replayed link accepted")
	}
	for range 2 {
		if err := link(a, id); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE users SET email='updated@example.invalid' WHERE id=$1", a.user)
	exec("UPDATE users SET email='relay@example.invalid' WHERE id=$1", b.user)
	deny(b)
	lookup(a, id, a.user)
	lookup(b, id, "")
	exec("UPDATE users SET email='other@example.invalid' WHERE id=$1", b.user)
	for _, key := range []identity{{Issuer: id.Issuer, Subject: "casesensitive"}, {Issuer: "https://other.invalid", Subject: id.Subject}} {
		lookup(b, key, "")
		if err := link(b, key); err != nil {
			t.Fatal(err)
		}
		lookup(b, key, b.user)
	}
	var toVerifiedOwner int
	if err := db.QueryRow(`SELECT count(*) FROM email_outbox WHERE template_ref='provider.linked' AND recipient='other@example.invalid'`).Scan(&toVerifiedOwner); err != nil || toVerifiedOwner != 2 {
		t.Fatalf("expected both notices at the verified address, got %d err=%v", toVerifiedOwner, err)
	}
	// Two independently reauthenticated accounts race for a new subject.
	contested := identity{Issuer: id.Issuer, Subject: "contested"}
	start := make(chan struct{})
	outcomes := make(chan error, 2)
	for _, candidate := range []owner{a, b} {
		go func() {
			<-start
			outcomes <- link(candidate, contested)
		}()
	}
	close(start)
	var linked, conflicts int
	for range 2 {
		err := <-outcomes
		switch {
		case err == nil:
			linked++
		case errors.Is(err, accountsecurity.ErrSubjectUnavailable):
			conflicts++
		default:
			t.Errorf("link race: %v", err)
		}
	}
	if linked != 1 || conflicts != 1 {
		t.Fatalf("race yielded %d links and %d conflicts", linked, conflicts)
	}
	var total int
	if err := db.QueryRow(`SELECT count(*)
 FROM email_outbox WHERE purpose='security_alert' AND template_ref='provider.linked'
 AND idempotency_key=dedupe_key AND text_body LIKE '%https://accounts.example.invalid/account/security%'`).Scan(&total); err != nil || total != 4 {
		t.Fatalf("expected one notice per new link, got %d err=%v", total, err)
	}
	handler := securityhttp.NewHandler(securityhttp.Dependencies{
		Service: service, UserID: func(context.Context) string { return a.user }, SessionID: func(context.Context) string { return a.session }, UserEmail: func(context.Context) string { return "updated@example.invalid" },
	})
	listed, err := handler.ListSessions(ctx, connect.NewRequest(&lpbsv1.ListSessionsRequest{}))
	if err != nil || len(listed.Msg.Providers) == 0 || listed.Msg.Providers[0].Issuer != id.Issuer {
		t.Fatalf("list links: %v", err)
	}
	handle := listed.Msg.Providers[0].Id
	remove := func(o owner) error { return service.DisconnectProvider(ctx, o.user, o.session, handle) }
	if !errors.Is(remove(b), accountsecurity.ErrSubjectUnavailable) {
		t.Fatal("another owner removed a link")
	}
	if err := service.RecordReauthentication(ctx, a.user, a.session, now); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(remove(a), accountsecurity.ErrSubjectUnavailable) {
		t.Fatal("removed without independent email proof")
	}
	exec("UPDATE user_sessions SET verification_method='email_code' WHERE id=$1", a.session)
	otherSession := a
	if err := db.QueryRow(`INSERT INTO user_sessions(user_id,refresh_token_hash,authenticated_at,expires_at,absolute_expires_at)
 VALUES($1,$2,$3,$4,$4) RETURNING id`, a.user, rand.Text(), now, now.Add(time.Hour)).Scan(&otherSession.session); err != nil {
		t.Fatal(err)
	}
	nonce, err := service.BeginProviderLink(ctx, a.user, otherSession.session, a.account, provider(id))
	if err != nil {
		t.Fatal(err)
	}
	stale, err := proof(id, nonce)
	if err != nil {
		t.Fatal(err)
	}
	exec("ALTER TABLE email_outbox ADD CONSTRAINT notice_failure CHECK (purpose <> 'security_alert') NOT VALID")
	if err := remove(a); err == nil || errors.Is(err, accountsecurity.ErrSubjectUnavailable) {
		t.Fatalf("expected removal notice failure, got %v", err)
	}
	exec("ALTER TABLE email_outbox DROP CONSTRAINT notice_failure")
	lookup(a, id, a.user)
	result, err := handler.RemoveProviderLink(ctx, connect.NewRequest(&lpbsv1.RemoveProviderLinkRequest{Id: handle}))
	if err != nil || !result.Msg.Removed {
		t.Fatalf("remove: %v", err)
	}
	lookup(a, id, "")
	if !errors.Is(consume(otherSession, stale), accountsecurity.ErrSubjectUnavailable) {
		t.Fatal("old proof restored removed link")
	}
	if err := link(a, id); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(remove(a), accountsecurity.ErrSubjectUnavailable) {
		t.Fatal("stale handle removed a replacement")
	}
	lookup(a, id, a.user)
	var removed int
	if err := db.QueryRow(`SELECT count(*) FROM email_outbox WHERE template_ref='provider.removed' AND recipient='updated@example.invalid'`).Scan(&removed); err != nil || removed != 1 {
		t.Fatalf("removal notices=%d err=%v", removed, err)
	}
	pending := begin()
	exec("DELETE FROM business_account_members WHERE business_account_id=$1 AND user_id=$2", a.account, a.user)
	lookup(a, id, "")
	if !errors.Is(consume(a, pending), accountsecurity.ErrSubjectUnavailable) {
		t.Fatal("membership loss did not invalidate pending link")
	}
	deny(b)
}
