package replycapture

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/communication"
	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailbox"
)

type noticeFollowUp struct{ enabled bool }

type backgroundNoticeFixture struct{ calls, denyAt int }

func (a *backgroundNoticeFixture) Authorize(_ context.Context, grant, operation string) (accounts.BackgroundScope, error) {
	a.calls++
	if grant != "grant" || operation != accounts.BackgroundNoticeOperation || (a.denyAt > 0 && a.calls >= a.denyAt) {
		return accounts.BackgroundScope{}, errors.New("denied")
	}
	return accounts.BackgroundScope{OwnerSubject: "owner", AccountID: "account", BindingID: "binding"}, nil
}

type backgroundFollowFixture struct{ enabled bool }

func (f backgroundFollowFixture) Get(context.Context, string, string) (communication.FollowUp, error) {
	return communication.FollowUp{}, errors.New("human path used")
}
func (f backgroundFollowFixture) GetForBackground(_ context.Context, account, command, grant string, _ communication.BackgroundNoticeAuthority) (communication.FollowUp, error) {
	if account != "account" || command != "command" || grant != "grant" {
		return communication.FollowUp{}, errors.New("wrong scope")
	}
	return communication.FollowUp{ThreadID: "thread", InternetMessageID: "<original@example.test>", NotifyAccountOwner: f.enabled}, nil
}

func TestBackgroundNoticeChecksGrantAtDispatchAndApprovedTerms(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, schema := range []string{mailbox.Schema(), communication.Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	message := gmail.Message{ID: "reply", ThreadID: "thread", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "In-Reply-To", Value: "<original@example.test>"}}}}
	raw, _ := json.Marshal(message)
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES ('account','reply','thread','history',?,1,1); INSERT INTO mail_reply_candidates (owner_subject,account_id,command_id,provider_message_id,observed_unix_ms,active) VALUES ('owner','account','command','reply',1,1)`, raw); err != nil {
		t.Fatal(err)
	}
	sender := &fakeNoticeSender{}
	n := Notifier{DB: db, FollowUps: backgroundFollowFixture{enabled: true}, Sender: sender, Now: time.Now}
	authority := &backgroundNoticeFixture{denyAt: 3}
	if err = n.ProcessBackground(context.Background(), "grant", authority, 1); err == nil || len(sender.calls) != 0 {
		t.Fatalf("revocation: %v %+v", err, sender.calls)
	}
	authority.calls, authority.denyAt = 0, 0
	if err = n.ProcessBackground(context.Background(), "grant", authority, 1); err != nil || len(sender.calls) != 1 || sender.calls[0].owner != "owner" {
		t.Fatalf("notice: %v %+v", err, sender.calls)
	}
}

func (f noticeFollowUp) Get(_ context.Context, account, command string) (communication.FollowUp, error) {
	if account != "account" || command != "command" {
		return communication.FollowUp{}, errors.New("wrong scope")
	}
	return communication.FollowUp{ThreadID: "thread", InternetMessageID: "<original@example.test>", NotifyAccountOwner: f.enabled}, nil
}

type revokedFollowUp struct{ calls int }

func (f *revokedFollowUp) Get(context.Context, string, string) (communication.FollowUp, error) {
	f.calls++
	if f.calls > 1 {
		return communication.FollowUp{}, errors.New("revoked")
	}
	return communication.FollowUp{ThreadID: "thread", InternetMessageID: "<original@example.test>", NotifyAccountOwner: true}, nil
}

type noticeCall struct {
	owner, key string
	expiry     time.Time
}
type fakeNoticeSender struct {
	calls     []noticeCall
	fail      bool
	failFirst bool
	failure   error
}

func (s *fakeNoticeSender) SendPossibleReply(_ context.Context, owner, key string, expiry time.Time) (string, error) {
	s.calls = append(s.calls, noticeCall{owner, key, expiry})
	if s.failure != nil {
		return "", s.failure
	}
	if s.fail || (s.failFirst && len(s.calls) == 1) {
		return "", errors.New("lost response")
	}
	return "notice-id", nil
}

func TestExpiredNoticeRenewsOnlyAfterHubProvesAbsence(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, schema := range []string{mailbox.Schema(), communication.Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	message := gmail.Message{ID: "reply", ThreadID: "thread", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "In-Reply-To", Value: "<original@example.test>"}}}}
	raw, _ := json.Marshal(message)
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES ('account','reply','thread','history',?,1,1); INSERT INTO mail_reply_candidates (owner_subject,account_id,command_id,provider_message_id,observed_unix_ms,active) VALUES ('owner','account','command','reply',1,1)`, raw); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(10000, 0)
	sender := &fakeNoticeSender{failure: errors.New("uncertain")}
	n := Notifier{DB: db, FollowUps: noticeFollowUp{enabled: true}, Sender: sender, Now: func() time.Time { return now }}
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true})
	scope := communication.ProposalScope{OwnerSubject: "owner", AccountID: "account"}
	if err = n.Process(ctx, scope, 1); err == nil {
		t.Fatal("expected uncertain result")
	}
	now = now.Add(24 * time.Hour)
	if err = n.Process(ctx, scope, 1); err == nil || sender.calls[0] != sender.calls[1] {
		t.Fatal("uncertain retry changed terms")
	}
	now = now.Add(time.Minute)
	sender.failure = ErrExpiredNoticeAbsent
	if err = n.Process(ctx, scope, 1); err == nil || sender.calls[1] != sender.calls[2] {
		t.Fatal("absence check changed terms")
	}
	now = now.Add(time.Minute)
	sender.failure = nil
	if err = n.Process(ctx, scope, 1); err != nil || len(sender.calls) != 4 || sender.calls[3].key == sender.calls[0].key || !sender.calls[3].expiry.After(now) {
		t.Fatalf("renewed notice: %v %+v", err, sender.calls)
	}
}

func TestUncertainNoticeDoesNotBlockLaterReply(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, schema := range []string{mailbox.Schema(), communication.Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	for i, id := range []string{"first", "later"} {
		message := gmail.Message{ID: id, ThreadID: "thread", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "In-Reply-To", Value: "<original@example.test>"}}}}
		raw, _ := json.Marshal(message)
		if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES ('account',?,'thread','history',?,1,1)`, id, raw); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(`INSERT INTO mail_reply_candidates (owner_subject,account_id,command_id,provider_message_id,observed_unix_ms,active) VALUES ('owner','account','command',?,?,1)`, id, i+1); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Unix(10000, 0)
	sender := &fakeNoticeSender{failFirst: true}
	n := Notifier{DB: db, FollowUps: noticeFollowUp{enabled: true}, Sender: sender, Now: func() time.Time { return now }}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true}
	ctx := identity.WithPrincipal(context.Background(), p)
	scope := communication.ProposalScope{OwnerSubject: "owner", AccountID: "account"}
	if err = n.Process(ctx, scope, 3); err == nil || len(sender.calls) != 2 {
		t.Fatalf("later notice: err=%v calls=%d", err, len(sender.calls))
	}
	if sender.calls[0].key == sender.calls[1].key {
		t.Fatal("different replies shared a notice key")
	}
	now = now.Add(time.Minute)
	if err = n.Process(ctx, scope, 2); err != nil || len(sender.calls) != 3 {
		t.Fatalf("retry: err=%v calls=%d", err, len(sender.calls))
	}
	if sender.calls[0] != sender.calls[2] {
		t.Fatalf("retry changed notice terms: %+v", sender.calls)
	}
}

func TestReplyNoticeUsesApprovedOwnerAndStableTermsAfterLostResponse(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, schema := range []string{mailbox.Schema(), communication.Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	message := gmail.Message{ID: "reply", ThreadID: "thread", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "In-Reply-To", Value: "<original@example.test>"}}}}
	raw, _ := json.Marshal(message)
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES ('account','reply','thread','history',?,1,1); INSERT INTO mail_reply_candidates (owner_subject,account_id,command_id,provider_message_id,observed_unix_ms,active) VALUES ('owner','account','command','reply',1,1)`, raw); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(10000, 0)
	sender := &fakeNoticeSender{fail: true}
	notifier := Notifier{DB: db, FollowUps: noticeFollowUp{enabled: true}, Sender: sender, Now: func() time.Time { return now }}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true, ExpiresAt: now.Add(48 * time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	scope := communication.ProposalScope{OwnerSubject: "owner", AccountID: "account"}
	if err = notifier.Process(ctx, scope, 1); err == nil || len(sender.calls) != 1 {
		t.Fatalf("lost response: %v calls=%d", err, len(sender.calls))
	}
	sender.fail = false
	now = now.Add(time.Hour)
	if err = notifier.Process(ctx, scope, 2); err != nil || len(sender.calls) != 2 {
		t.Fatalf("retry: %v calls=%d", err, len(sender.calls))
	}
	if sender.calls[0] != sender.calls[1] || sender.calls[0].owner != "owner" {
		t.Fatalf("notice terms changed: %+v", sender.calls)
	}
	if err = notifier.Process(ctx, scope, 1); err != nil || len(sender.calls) != 2 {
		t.Fatalf("duplicate notice: %v", err)
	}
	other := p
	other.Subject = "other"
	if err = notifier.Process(identity.WithPrincipal(context.Background(), other), scope, 1); err == nil {
		t.Fatal("different owner accepted")
	}
}

func TestReplyNoticeSkipsPlansWithoutOptIn(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, schema := range []string{mailbox.Schema(), communication.Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	message := gmail.Message{ID: "reply", ThreadID: "thread", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "References", Value: "<original@example.test>"}}}}
	raw, _ := json.Marshal(message)
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES ('account','reply','thread','history',?,1,1); INSERT INTO mail_reply_candidates (owner_subject,account_id,command_id,provider_message_id,observed_unix_ms,active) VALUES ('owner','account','command','reply',1,1)`, raw); err != nil {
		t.Fatal(err)
	}
	sender := &fakeNoticeSender{}
	n := Notifier{DB: db, FollowUps: noticeFollowUp{}, Sender: sender, Now: time.Now}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true}
	if err = n.Process(identity.WithPrincipal(context.Background(), p), communication.ProposalScope{OwnerSubject: "owner", AccountID: "account"}, 2); err != nil || len(sender.calls) != 0 {
		t.Fatalf("unapproved notice: %v", err)
	}
}

func TestReplyNoticeRechecksAuthorityBeforeSending(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, schema := range []string{mailbox.Schema(), communication.Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	message := gmail.Message{ID: "reply", ThreadID: "thread", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "In-Reply-To", Value: "<original@example.test>"}}}}
	raw, _ := json.Marshal(message)
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES ('account','reply','thread','history',?,1,1); INSERT INTO mail_reply_candidates (owner_subject,account_id,command_id,provider_message_id,observed_unix_ms,active) VALUES ('owner','account','command','reply',1,1)`, raw); err != nil {
		t.Fatal(err)
	}
	sender := &fakeNoticeSender{}
	n := Notifier{DB: db, FollowUps: &revokedFollowUp{}, Sender: sender, Now: time.Now}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true}
	if err = n.Process(identity.WithPrincipal(context.Background(), p), communication.ProposalScope{OwnerSubject: "owner", AccountID: "account"}, 1); err == nil || len(sender.calls) != 0 {
		t.Fatalf("revoked authority: %v", err)
	}
}

func TestDamagedReplyDoesNotBlockLaterNoticeAndRetriesAfterRepair(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, schema := range []string{mailbox.Schema(), communication.Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	message := gmail.Message{ID: "later", ThreadID: "thread", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "In-Reply-To", Value: "<original@example.test>"}}}}
	raw, _ := json.Marshal(message)
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES ('account','broken','thread','history',x'7b',1,1); INSERT INTO mail_captured_messages VALUES ('account','later','thread','history',?,1,1); INSERT INTO mail_reply_candidates (owner_subject,account_id,command_id,provider_message_id,observed_unix_ms,active) VALUES ('owner','account','command','broken',1,1),('owner','account','command','later',2,1)`, raw); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(10000, 0)
	sender := &fakeNoticeSender{}
	n := Notifier{DB: db, FollowUps: noticeFollowUp{enabled: true}, Sender: sender, Now: func() time.Time { return now }}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true}
	ctx := identity.WithPrincipal(context.Background(), p)
	scope := communication.ProposalScope{OwnerSubject: "owner", AccountID: "account"}
	if err = n.Process(ctx, scope, 3); err == nil || len(sender.calls) != 1 {
		t.Fatalf("later notice: err=%v calls=%d", err, len(sender.calls))
	}
	message.ID = "broken"
	raw, _ = json.Marshal(message)
	if _, err = db.Exec(`UPDATE mail_captured_messages SET payload_json=? WHERE provider_message_id='broken'`, raw); err != nil {
		t.Fatal(err)
	}
	if err = n.Process(ctx, scope, 2); err != nil || len(sender.calls) != 1 {
		t.Fatalf("retry delay: err=%v calls=%d", err, len(sender.calls))
	}
	now = now.Add(time.Minute)
	if err = n.Process(ctx, scope, 2); err != nil || len(sender.calls) != 2 {
		t.Fatalf("repaired notice: err=%v calls=%d", err, len(sender.calls))
	}
	var retries int
	if err = db.QueryRow(`SELECT count(*) FROM mail_reply_notice_retries`).Scan(&retries); err != nil || retries != 0 {
		t.Fatalf("retry cleanup: count=%d err=%v", retries, err)
	}
}
