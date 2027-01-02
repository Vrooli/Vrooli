package replyawait

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/communication"
)

type followFixture struct {
	target  string
	allowed bool
}

func (f *followFixture) Get(context.Context, string, string) (communication.FollowUp, error) {
	if !f.allowed {
		return communication.FollowUp{}, ErrUnavailable
	}
	return communication.FollowUp{AgentRunID: f.target}, nil
}

func TestReplyWaitRequiresAssignedRunCurrentReadAndStableTerms(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{accounts.Schema(), communication.Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	_, err = db.Exec(`INSERT INTO mail_accounts VALUES ('account','gmail','provider','binding','name','owner@example.test'); INSERT INTO mail_account_bindings VALUES ('account','owner','connection','binding'); INSERT INTO mail_communication_proposals (proposal_id,owner_subject,account_id,idempotency_key,request_bytes,status) VALUES ('proposal','owner','account','key',x'01','ready'); INSERT INTO mail_send_commands (command_id,proposal_id,owner_subject,account_id,binding_id,ask_id,snapshot_digest,snapshot_bytes,message_id,state,provider_message_id,provider_thread_id) VALUES ('command','proposal','owner','account','binding','ask','digest',x'01','message-id','sent','message','thread')`)
	if err != nil {
		t.Fatal(err)
	}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Source: identity.SourceAgentProvenance, Verified: true, Scopes: []string{"vrooli-mail:read"}, ExpiresAt: now.Add(2 * time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), agent)
	follow := &followFixture{target: "run", allowed: true}
	svc := Service{DB: db, FollowUps: follow, Accounts: accounts.NewSQLRepository(db), Now: func() time.Time { return now }, AgentRead: true}
	expiry := now.Add(time.Hour)
	if _, err = svc.Create(context.Background(), "account", "command", "request", expiry); err == nil {
		t.Fatal("anonymous wait accepted")
	}
	other := agent
	other.Subject = "other"
	if _, err = svc.Create(identity.WithPrincipal(context.Background(), other), "account", "command", "request", expiry); err == nil {
		t.Fatal("unassigned run accepted")
	}
	if _, err = svc.Create(ctx, "account", "command", "request", now.Add(3*time.Hour)); err == nil {
		t.Fatal("wait outlived run authority")
	}
	first, err := svc.Create(ctx, "account", "command", "request", expiry)
	if err != nil || len(first.Handle) != 64 {
		t.Fatalf("create %+v %v", first, err)
	}
	replay, err := svc.Create(ctx, "account", "command", "request", expiry)
	if err != nil || replay.Handle != first.Handle {
		t.Fatalf("replay %+v %v", replay, err)
	}
	if _, err = svc.Create(ctx, "account", "command", "request", expiry.Add(time.Minute)); err == nil {
		t.Fatal("replay changed terms")
	}
	status, err := svc.Status(ctx, first.Handle)
	if err != nil || status.PossibleReplyCount != 0 {
		t.Fatalf("initial %+v %v", status, err)
	}
	if _, err = db.Exec(`INSERT INTO mail_reply_candidates (owner_subject,account_id,command_id,provider_message_id,observed_unix_ms,active) VALUES ('owner','account','command','reply',1,1)`); err != nil {
		t.Fatal(err)
	}
	status, err = svc.Status(ctx, first.Handle)
	if err != nil || status.PossibleReplyCount != 1 {
		t.Fatalf("reply %+v %v", status, err)
	}
	if _, err = svc.Status(identity.WithPrincipal(context.Background(), other), first.Handle); err == nil {
		t.Fatal("other run read wait")
	}
	follow.allowed = false
	if _, err = svc.Status(ctx, first.Handle); err == nil {
		t.Fatal("revoked read accepted")
	}
	follow.allowed = true
	svc.AgentRead = false
	if _, err = svc.Create(ctx, "account", "command", "new-request", expiry); err == nil {
		t.Fatal("ungranted wait accepted")
	}
	svc.AgentRead = true
	if _, err = svc.Create(ctx, "account", "command", "new-request", expiry); err != nil {
		t.Fatalf("configured owner agent: %v", err)
	}
	wrongOwner := agent
	wrongOwner.Owner = "other"
	if _, err = svc.Create(identity.WithPrincipal(context.Background(), wrongOwner), "account", "command", "other-owner", expiry); err == nil {
		t.Fatal("different owner accepted")
	}
	svc.AgentRead = false
	agent.Grant = &identity.OperationGrant{ID: "b3298496-3512-47cb-8ebf-f3f08413a056", Approver: "owner", Operations: []string{"mail.message.read"}, Targets: []string{"vrooli-mail:account/account"}, ExpiresAt: now.Add(90 * time.Minute)}
	shared, err := svc.Create(identity.WithPrincipal(context.Background(), agent), "account", "command", "shared", expiry)
	if err != nil {
		t.Fatalf("shared grant: %v", err)
	}
	var grantID string
	if err = db.QueryRow(`SELECT authorization_id FROM mail_reply_wait_authorizations WHERE handle=?`, shared.Handle).Scan(&grantID); err != nil || grantID != agent.Grant.ID {
		t.Fatalf("authorization reference: %q %v", grantID, err)
	}
	if _, err = svc.Create(identity.WithPrincipal(context.Background(), agent), "account", "command", "too-long", now.Add(2*time.Hour)); err == nil {
		t.Fatal("wait outlived shared grant")
	}
	if _, err = db.Exec(`UPDATE mail_accounts SET binding_id='new-binding' WHERE id='account'`); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Status(ctx, first.Handle); err == nil {
		t.Fatal("changed binding accepted")
	}
}
