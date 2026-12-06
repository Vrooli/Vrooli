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
	"vrooli-mail/internal/settings"
)

type managerBinding struct {
	mismatch bool
}

func (b *managerBinding) Resolve(_ context.Context, owner, connection, binding string) (accounts.Binding, error) {
	if b.mismatch {
		binding = "different"
	}
	return accounts.Binding{OwnerSubject: owner, ConnectionID: connection, BindingID: binding, Provider: "gmail", ProviderAccountID: "provider", Address: "owner@example.test"}, nil
}

type managerFollow struct{ target string }
type statusFixture struct {
	active          bool
	calls, revokeAt int
}

type changingSettings struct{ reads int }

func (s *changingSettings) Read(context.Context) (settings.Policy, error) {
	s.reads++
	return settings.Policy{AllowOwnerAgentsRead: s.reads == 1}, nil
}
func (*changingSettings) Update(context.Context, settings.Policy, int64) (settings.Policy, error) {
	return settings.Policy{}, nil
}

func (f *statusFixture) Active(context.Context, string) bool {
	f.calls++
	if f.revokeAt > 0 && f.calls >= f.revokeAt {
		f.active = false
	}
	return f.active
}

func (f *managerFollow) Get(context.Context, string, string) (communication.FollowUp, error) {
	return communication.FollowUp{AgentRunID: f.target}, nil
}
func (f *managerFollow) GetForReplyWait(ctx context.Context, account, command, handle, run string, authority communication.ReplyWaitAuthority) (communication.FollowUp, error) {
	s, err := authority.AuthorizeWait(ctx, handle, run)
	if err != nil || s.AccountID != account || command != "command" || f.target != run {
		return communication.FollowUp{}, ErrUnavailable
	}
	return communication.FollowUp{AgentRunID: f.target}, nil
}

func TestManagerWaitRequiresExactServiceRunAndCurrentGrant(t *testing.T) {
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
	_, err = db.Exec(`INSERT INTO mail_accounts VALUES ('account','gmail','provider','binding','name','owner@example.test'); INSERT INTO mail_account_bindings VALUES ('account','owner','connection','binding'); INSERT INTO mail_reply_candidates (owner_subject,account_id,command_id,provider_message_id,observed_unix_ms,active) VALUES ('owner','account','command','reply',1,1)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_reply_waits VALUES (?,?,?,?,?,?,?,?)`, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "request", "owner", "account", "binding", "command", "run", now.Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	binding := &managerBinding{}
	follow := &managerFollow{target: "run"}
	svc := Service{DB: db, FollowUps: follow, Bindings: binding, Now: func() time.Time { return now }, AgentRead: true}
	p := identity.Principal{Kind: identity.ActorService, Subject: ManagerPrincipal, Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{ManagerScope}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	handle := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	w, err := svc.StatusForRun(ctx, handle, "run")
	if err != nil || w.PossibleReplyCount != 1 {
		t.Fatalf("status %+v %v", w, err)
	}
	svc.Settings = &changingSettings{}
	if _, err = svc.StatusForRun(ctx, handle, "run"); err == nil {
		t.Fatal("setting revoked during binding lookup accepted")
	}
	svc.Settings = nil
	if _, err = svc.StatusForRun(ctx, handle, "other"); err == nil {
		t.Fatal("wrong run accepted")
	}
	other := p
	other.Subject = "other-service"
	if _, err = svc.StatusForRun(identity.WithPrincipal(context.Background(), other), handle, "run"); err == nil {
		t.Fatal("wrong service accepted")
	}
	other = p
	other.Scopes = []string{"vrooli-mail:read"}
	if _, err = svc.StatusForRun(identity.WithPrincipal(context.Background(), other), handle, "run"); err == nil {
		t.Fatal("wrong scope accepted")
	}
	follow.target = "other"
	if _, err = svc.StatusForRun(ctx, handle, "run"); err == nil {
		t.Fatal("changed assignment accepted")
	}
	follow.target = "run"
	binding.mismatch = true
	if _, err = svc.StatusForRun(ctx, handle, "run"); err == nil {
		t.Fatal("changed provider binding accepted")
	}
	binding.mismatch = false
	svc.AgentRead = false
	if _, err = db.Exec(`INSERT INTO mail_reply_wait_authorizations VALUES (?,?)`, handle, "b3298496-3512-47cb-8ebf-f3f08413a056"); err != nil {
		t.Fatal(err)
	}
	status := &statusFixture{active: true}
	svc.Authorizations = status
	if _, err = svc.StatusForRun(ctx, handle, "run"); err != nil {
		t.Fatalf("shared authorization wait: %v", err)
	}
	status.calls, status.revokeAt = 0, 2
	if _, err = svc.StatusForRun(ctx, handle, "run"); err == nil {
		t.Fatal("authorization revoked during lookup accepted")
	}
	status.revokeAt = 0
	status.active = false
	if _, err = svc.StatusForRun(ctx, handle, "run"); err == nil {
		t.Fatal("revoked shared authorization accepted")
	}
	svc.AgentRead = true
	if _, err = svc.StatusForRun(ctx, handle, "run"); err != nil {
		t.Fatalf("configured owner agent wait: %v", err)
	}
	if _, err = svc.StatusForRun(ctx, handle, "other"); err == nil {
		t.Fatal("configured access changed assigned run")
	}
	svc.AgentRead = false
	if _, err = svc.StatusForRun(ctx, handle, "run"); err == nil {
		t.Fatal("disabled access retained wait")
	}
}
