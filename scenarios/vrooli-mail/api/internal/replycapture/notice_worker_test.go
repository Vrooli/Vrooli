package replycapture

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/communication"
)

type noticeWorkerFixture struct{ grants []string }

func (f *noticeWorkerFixture) ProcessBackground(ctx context.Context, grant string, _ communication.BackgroundNoticeAuthority, budget int) error {
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsVerified() || budget != 4 {
		return errors.New("unverified worker")
	}
	f.grants = append(f.grants, grant)
	return nil
}

func TestNoticeWorkerSelectsOnlyEligiblePendingGrants(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, schema := range []string{accounts.Schema(), communication.Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	_, err = db.Exec(`INSERT INTO mail_accounts VALUES ('account','gmail','provider','binding','name','owner@example.test'); INSERT INTO mail_background_grants (grant_id,account_id,owner_subject,binding_id,approver_kind,approver_source,approver_issuer,approver_subject,allow_sync,allow_notice,expires_at_unix,revoked) VALUES ('notice','account','owner','binding','human','scenario_authenticator','issuer','owner',0,1,?,0),('sync','account','owner','binding','human','scenario_authenticator','issuer','owner',1,0,?,0),('revoked','account','owner','binding','human','scenario_authenticator','issuer','owner',0,1,?,1); INSERT INTO mail_reply_candidates (owner_subject,account_id,command_id,provider_message_id,observed_unix_ms,active) VALUES ('owner','account','command','message',1,1)`, now.Add(time.Hour).Unix(), now.Add(time.Hour).Unix(), now.Add(time.Hour).Unix())
	if err != nil {
		t.Fatal(err)
	}
	fixture := &noticeWorkerFixture{}
	principalCalls := 0
	w := NoticeWorker{DB: db, Processor: fixture, Authority: &backgroundNoticeFixture{}, Now: func() time.Time { return now }, Principal: func(context.Context) (identity.Principal, error) {
		principalCalls++
		return identity.Principal{Kind: identity.ActorService, Subject: accounts.BackgroundPrincipal, Source: identity.SourceScenarioAuthenticator, Verified: true}, nil
	}}
	if _, err = w.cycle(context.Background(), ""); err != nil || principalCalls != 1 || len(fixture.grants) != 1 || fixture.grants[0] != "notice" {
		t.Fatalf("scheduled %v, calls=%d, err=%v", fixture.grants, principalCalls, err)
	}
	if _, err = db.Exec(`INSERT INTO mail_reply_notice_retries VALUES ('owner','account','command','message',?)`, now.Add(time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if _, err = w.cycle(context.Background(), ""); err != nil || principalCalls != 1 || len(fixture.grants) != 1 {
		t.Fatalf("deferred retry scheduled %v, calls=%d, err=%v", fixture.grants, principalCalls, err)
	}
}
