package gmail

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/servicetoken"
	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/communication"
	"vrooli-mail/internal/drafts"
)

func TestMailHubSyntheticRoundTrip(t *testing.T) {
	if os.Getenv("VROOLI_RUN_MAIL_HUB_JOURNEY") != "1" {
		t.Skip("run make test-hub-journey from Vrooli Mail")
	}
	hub, err := url.Parse(os.Getenv("VROOLI_MAIL_TEST_HUB"))
	if err != nil || hub.Scheme != "http" || hub.Hostname() != "127.0.0.1" || hub.User != nil {
		t.Fatal("the journey requires its synthetic loopback Hub")
	}
	ctx := t.Context()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(accounts.Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO mail_accounts VALUES ('a','gmail','google-sub','binding','a','a@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','connection','binding')"); err != nil {
		t.Fatal(err)
	}
	cfg := HubGatewayConfig{
		ResolveURL: func(context.Context) (string, error) { return strings.TrimRight(hub.String(), "/") + "/api/v1", nil },
		TokenOptions: []servicetoken.Option{servicetoken.WithExchanger(func(_ context.Context, _ string) (servicetoken.Exchanged, error) {
			return servicetoken.Exchanged{AccessToken: "synthetic-hub-token", ExpiresAt: time.Now().Add(time.Hour), Subject: hubSendSubject, Audience: hubReadAudience, Scopes: []string{hubSendScope}}, nil
		})},
	}
	reader, err := NewHubGateway(db, func(context.Context) (string, error) { return "synthetic-exchange", nil }, HubGatewayConfig{
		ResolveURL: cfg.ResolveURL,
		HTTPClient: &http.Client{Transport: journeyHTTPTransport{t: t}},
		TokenOptions: []servicetoken.Option{servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
			return servicetoken.Exchanged{AccessToken: "synthetic-hub-token", ExpiresAt: time.Now().Add(time.Hour), Subject: hubReadSubject, Audience: hubReadAudience, Scopes: []string{hubReadScope}}, nil
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := boundMailbox(ctx, db, "binding"); err != nil {
		t.Fatalf("synthetic mailbox binding: %v", err)
	}
	if _, err := reader.transport.tokens.Token(ctx); err != nil {
		t.Fatalf("synthetic Hub service token: %v", err)
	}
	profile, err := (Reader{Gateway: reader}).GetProfile(ctx, "binding")
	if err != nil {
		status, data, readErr := reader.Read(ctx, "binding", "/profile", nil, maxResponseBytes)
		t.Fatalf("read profile=%+v err=%v; direct Hub read status=%d body=%q err=%v", profile, err, status, data, readErr)
	}
	if profile.EmailAddress != "mail@example.test" {
		t.Fatalf("read profile=%+v", profile)
	}
	modifier, err := NewHubModifier(db, func(context.Context) (string, error) { return "synthetic-exchange", nil }, HubGatewayConfig{
		ResolveURL: cfg.ResolveURL,
		TokenOptions: []servicetoken.Option{servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
			return servicetoken.Exchanged{AccessToken: "synthetic-hub-token", ExpiresAt: time.Now().Add(time.Hour), Subject: hubModifySubject, Audience: hubReadAudience, Scopes: []string{hubModifyScope}}, nil
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	if receipt, err := modifier.Modify(ctx, "binding", "message", "unarchive"); err != nil || receipt.MessageID != "message" {
		t.Fatalf("modify receipt=%+v err=%v", receipt, err)
	}
	sender, err := NewHubSender(db, func(context.Context) (string, error) { return "synthetic-exchange", nil }, cfg)
	if err != nil {
		t.Fatal(err)
	}
	reconcileLostReviewedSend(t, db, sender, Reader{Gateway: reader})

	receipt, err := sender.Submit(ctx, "binding", "thread", []byte("synthetic"))
	if err == nil || receipt.MessageID != "" || receipt.ThreadID != "" {
		t.Fatalf("revoked provider scope must remain uncertain without resubmission: receipt=%+v err=%v", receipt, err)
	}
}

type journeyHTTPTransport struct{ t *testing.T }

func (tr journeyHTTPTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	response, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		tr.t.Errorf("synthetic Hub HTTP request failed: %v", err)
		return nil, err
	}
	return response, nil
}

type reviewedSendAsk struct{ ask *conversations.Ask }

func (f reviewedSendAsk) GetAsk(_ context.Context, req *connect.Request[conversations.GetAskRequest]) (*connect.Response[conversations.GetAskResponse], error) {
	if req.Msg.AskId != f.ask.Id || req.Header().Get("Authorization") != "Bearer fixture-approval-reader" {
		return nil, errors.New("unexpected approval read")
	}
	return connect.NewResponse(&conversations.GetAskResponse{Ask: f.ask}), nil
}

func reconcileLostReviewedSend(t *testing.T, db *sql.DB, provider communication.SendProvider, reader Reader) {
	t.Helper()
	ctx := t.Context()
	now := time.Now().UTC()
	principal := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "fixture", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read", "vrooli-mail:write"}, ExpiresAt: now.Add(time.Hour)}
	ctx = identity.WithPrincipal(ctx, principal)
	for _, schema := range []string{drafts.Schema(), communication.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{
		"INSERT INTO mail_account_read_grants VALUES ('a',?,?,?,?,?)",
		"INSERT INTO mail_account_send_grants VALUES ('a','owner',?,?,?,?,?)",
	} {
		if _, err := db.Exec(query, string(principal.Kind), string(principal.Source), principal.Issuer, principal.Subject, principal.ExpiresAt.Unix()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO mail_verified_sender_aliases VALUES ('a','binding','a@example.test',?,?)", now.Add(-time.Minute).Unix(), principal.ExpiresAt.Unix()); err != nil {
		t.Fatal(err)
	}

	const proposalID, commandID = "proposal", "lost-response"
	repo := drafts.NewSQLRepository(db)
	scope := communication.ProposalScope{OwnerSubject: "owner", AccountID: "a"}
	content := drafts.Content{Sender: "a@example.test", To: []string{"recipient@example.test"}, Subject: "Reviewed send", TextBody: "Synthetic message", ThreadID: "thread", InReplyTo: "<parent@example.test>"}
	draft, err := repo.Create(ctx, drafts.Scope{OwnerSubject: scope.OwnerSubject, AccountID: scope.AccountID}, "draft", content)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := communication.Snapshot{
		AccountID: "a", ProviderID: "gmail", ProviderAccountID: "google-sub", BindingID: "binding",
		Sender: content.Sender, To: content.To, Subject: content.Subject, TextBody: content.TextBody, ThreadID: content.ThreadID, InReplyTo: content.InReplyTo,
	}
	digest, err := snapshot.Digest()
	if err != nil {
		t.Fatal(err)
	}
	links := communication.NewSQLDraftLinks(db)
	if err := links.Link(ctx, scope, proposalID, communication.DraftLink{DraftID: draft.ID, Revision: draft.Revision, Digest: digest}); err != nil {
		t.Fatal(err)
	}
	review := communication.DecisionContext{Question: "Send?", Why: "Synthetic", FollowUpOwner: "Owner", OnReply: "Review", OnSilence: "Wait", Verification: communication.RecipientCheck{Status: "unverified", Details: "Test fixture"}}
	ask, err := communication.BuildDecisionAsk(proposalID, snapshot, review, now.Add(time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	proposals := communication.NewSQLProposalLedger(db)
	if err := proposals.Reserve(ctx, scope, proposalID, ask); err != nil {
		t.Fatal(err)
	}
	if err := proposals.Record(ctx, scope, proposalID, "ask", true); err != nil {
		t.Fatal(err)
	}
	decision := &conversations.Ask{
		Id: "ask", Source: "vrooli-mail", RequesterRef: ask.IdempotencyKey, Kind: "decision",
		TemplateName: ask.TemplateName, Question: ask.Question, Options: ask.Options, TemplateData: ask.TemplateData, Attachments: ask.Attachments,
		State: "answered", Answer: "approve", AnsweredBy: "owner", AnsweredByIdentityKind: "verified_human",
		AnsweredByIdentitySource: "personal_local", AnsweredAt: now.Add(-time.Minute).Format(time.RFC3339Nano), Deadline: ask.Deadline,
	}
	approval := communication.HubSubmitter{Reader: reviewedSendAsk{decision}, Proposals: proposals, Authorization: func(context.Context) (string, error) { return "Bearer fixture-approval-reader", nil }}
	grants, mailbox := accounts.NewSQLGrantReader(db), accounts.NewSQLRepository(db)
	commands := communication.NewSQLSendLedger(db)
	sender := communication.ReviewedSender{Drafts: repo, Accounts: mailbox, Grants: grants, Links: links, Commands: commands, Approvals: approval, Provider: provider, Now: func() time.Time { return now }}

	if receipt, err := sender.Send(ctx, scope.AccountID, proposalID, commandID); !errors.Is(err, communication.ErrSendOutcomeUnknown) || receipt != (communication.ProviderReceipt{}) {
		t.Fatalf("lost response: receipt=%+v err=%v", receipt, err)
	}
	command, err := commands.Get(ctx, scope, commandID)
	if err != nil || command.State != "uncertain" || command.ProviderMessageID != "" || command.ProviderThreadID != "" {
		t.Fatalf("uncertain ledger entry: %+v err=%v", command, err)
	}
	if _, err := sender.Send(ctx, scope.AccountID, proposalID, commandID); !errors.Is(err, communication.ErrSendConflict) {
		t.Fatalf("uncertain command allowed redispatch: %v", err)
	}

	reconciler := communication.SendReconciler{Commands: commands, Finder: SentFinder{Reader: reader}, Grants: grants, Accounts: mailbox}
	receipt, err := reconciler.Reconcile(ctx, scope.AccountID, commandID)
	if err != nil || receipt != (communication.ProviderReceipt{MessageID: "message", ThreadID: "thread"}) {
		t.Fatalf("reconciled receipt: %+v err=%v", receipt, err)
	}
	command, err = commands.Get(ctx, scope, commandID)
	if err != nil || command.State != "sent" || command.ProviderMessageID != receipt.MessageID || command.ProviderThreadID != receipt.ThreadID {
		t.Fatalf("reconciled ledger entry: %+v err=%v", command, err)
	}
	t.Log("reviewed command persisted uncertain, refused retry, then reconciled to sent through Hub")
}
