package communication

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/identity"
	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/drafts"
)

type changingApproval struct {
	observation ApprovalObservation
	backing     ApprovalReader
	calls       int
	beforeClaim func()
}

type sendBindingFixture struct{}

func (sendBindingFixture) Resolve(_ context.Context, owner, connection, binding string) (accounts.Binding, error) {
	return accounts.Binding{OwnerSubject: owner, ConnectionID: connection, BindingID: binding, Provider: "gmail", ProviderAccountID: "provider", Address: "sender@example.test", SendEnabled: true}, nil
}

func (a *changingApproval) ReadApproval(ctx context.Context, scope ProposalScope, id string, snapshot Snapshot, now time.Time) (ApprovalObservation, error) {
	a.calls++
	if a.calls == 2 && a.beforeClaim != nil {
		a.beforeClaim()
	}
	if a.backing != nil {
		return a.backing.ReadApproval(ctx, scope, id, snapshot, now)
	}
	return a.observation, nil
}
func TestReviewedSenderBindsApprovalToCurrentDraftAtClaim(t *testing.T) {
	for _, change := range []string{"unchanged", "stale_agent", "shared_agent", "shared_revoked", "attached", "corrupt", "draft", "grant", "alias"} {
		t.Run(change, func(t *testing.T) {
			db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "mail.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			db.SetMaxOpenConns(1)
			for _, schema := range []string{accounts.Schema(), drafts.Schema(), Schema()} {
				if _, err = db.Exec(schema); err != nil {
					t.Fatal(err)
				}
			}
			now := time.Now().UTC()
			ctx := context.Background()
			p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write"}, ExpiresAt: now.Add(time.Hour)}
			if change == "stale_agent" || change == "shared_agent" || change == "shared_revoked" {
				p.Kind, p.Subject, p.Owner, p.Issuer, p.Source = identity.ActorAgent, "run-1", "owner", "", identity.SourceAgentProvenance
			}
			if change == "shared_agent" || change == "shared_revoked" {
				p.Grant = &identity.OperationGrant{ID: "grant", Approver: "owner", Operations: []string{"mail.send.approved"}, Targets: []string{"vrooli-mail:account/account"}, ExpiresAt: now.Add(time.Hour)}
			}
			authorized := identity.WithPrincipal(ctx, p)
			account := accounts.Account{ID: "account", Provider: "gmail", ProviderAccountID: "provider", BindingID: "binding", Address: "sender@example.test"}
			if err = accounts.NewSQLRepository(db).Create(ctx, account); err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec(`INSERT INTO mail_account_bindings VALUES (?,?,?,?)`, account.ID, "owner", "connection", account.BindingID); err != nil {
				t.Fatal(err)
			}
			if change != "shared_agent" && change != "shared_revoked" {
				if _, err = db.Exec(`INSERT INTO mail_account_send_grants VALUES (?,?,?,?,?,?,?)`, account.ID, "owner", string(p.Kind), string(p.Source), p.Issuer, p.Subject, now.Add(time.Hour).Unix()); err != nil {
					t.Fatal(err)
				}
			}
			if _, err = db.Exec(`INSERT INTO mail_verified_sender_aliases VALUES (?,?,?,?,?)`, account.ID, account.BindingID, account.Address, now.Add(-time.Minute).Unix(), now.Add(time.Hour).Unix()); err != nil {
				t.Fatal(err)
			}
			repo := drafts.NewSQLRepository(db)
			blobs := blobstore.NewMemoryBlobStore()
			attachments := &drafts.AttachmentStore{Repository: repo, Blobs: func(context.Context) (blobstore.BlobStore, error) { return blobs, nil }}
			content := drafts.Content{Sender: account.Address, To: []string{"to@example.test"}, Subject: "Subject", TextBody: "Body"}
			if change == "attached" || change == "corrupt" {
				file, e := attachments.Put(ctx, drafts.Scope{OwnerSubject: "owner", AccountID: account.ID}, "offer.txt", "text/plain", []byte("synthetic attachment"))
				if e != nil {
					t.Fatal(e)
				}
				content.AttachmentRefs = []string{file.Ref}
			}
			draft, err := repo.Create(ctx, drafts.Scope{OwnerSubject: "owner", AccountID: account.ID}, "draft", content)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := snapshotFromDraft(ctx, account, draft, attachments)
			if err != nil {
				t.Fatal(err)
			}
			digest, _ := snapshot.Digest()
			scope := ProposalScope{OwnerSubject: "owner", AccountID: account.ID}
			links := NewSQLDraftLinks(db)
			if err = links.Link(ctx, scope, "proposal", DraftLink{DraftID: draft.ID, Revision: draft.Revision, Digest: digest}); err != nil {
				t.Fatal(err)
			}
			review := DecisionContext{Question: "Send?", Why: "Synthetic", FollowUpOwner: "Owner", OnReply: "Review", OnSilence: "Wait", Verification: RecipientCheck{Status: "unverified", Details: "Not checked"}}
			var packet []*conversations.AskAttachment
			if change == "attached" || change == "corrupt" {
				review.OutgoingRefs = []string{"outgoing-1"}
				packet = []*conversations.AskAttachment{{Name: "outgoing-1", Kind: conversations.AskAttachment_KIND_FILE, Sha256: snapshot.Attachments[0].SHA256}}
			}
			ask, err := BuildDecisionAsk("proposal", snapshot, review, now.Add(time.Hour), packet)
			if err != nil {
				t.Fatal(err)
			}
			ledger := NewSQLProposalLedger(db)
			if err = ledger.Reserve(ctx, scope, "proposal", ask); err != nil {
				t.Fatal(err)
			}
			if err = ledger.Record(ctx, scope, "proposal", "ask", true); err != nil {
				t.Fatal(err)
			}
			fixtureHub := &hubFixture{ask: &conversations.Ask{Id: "ask", Source: "vrooli-mail", RequesterRef: ask.IdempotencyKey, Kind: "decision", TemplateName: ask.TemplateName, Question: ask.Question, Options: ask.Options, TemplateData: ask.TemplateData, Attachments: ask.Attachments, State: "answered", Answer: "decline", AnsweredBy: "owner", AnsweredByIdentityKind: "verified_human", AnsweredByIdentitySource: "cloudflare_access", AnsweredAt: now.Add(-time.Minute).Format(time.RFC3339Nano), Deadline: ask.Deadline}}
			approval := &changingApproval{backing: HubSubmitter{Reader: fixtureHub, Proposals: ledger, Authorization: func(context.Context) (string, error) { return "Bearer fixture-token", nil }}}
			if change != "unchanged" && change != "stale_agent" && change != "attached" && change != "corrupt" {
				approval.beforeClaim = func() {
					switch change {
					case "draft":
						draft.Content.Subject = "Changed"
						if _, err := repo.Save(ctx, draft.Scope, draft.ID, draft.Revision, draft.Content); err != nil {
							t.Fatal(err)
						}
					case "grant":
						if _, err := db.Exec(`DELETE FROM mail_account_send_grants`); err != nil {
							t.Fatal(err)
						}
					case "alias":
						if _, err := db.Exec(`DELETE FROM mail_verified_sender_aliases`); err != nil {
							t.Fatal(err)
						}
					case "shared_revoked":
						p.Grant.ExpiresAt = now.Add(-time.Second)
					}
				}
			}
			provider := &providerFixture{receipt: ProviderReceipt{MessageID: "provider-message", ThreadID: "provider-thread"}}
			var grants SendGrants = accounts.NewSQLGrantReader(db)
			if change == "shared_agent" || change == "shared_revoked" {
				grants = accounts.BindingAwareGrants{Local: accounts.NewSQLGrantReader(db), DB: db, Bindings: sendBindingFixture{}}
			}
			sender := ReviewedSender{Drafts: repo, Attachments: attachments, Accounts: accounts.NewSQLRepository(db), Grants: grants, Links: links, Commands: NewSQLSendLedger(db), Approvals: approval, Provider: provider, Now: func() time.Time { return now }}
			if change == "stale_agent" {
				fixtureHub.ask.Answer = "approve"
				if _, err := sender.Send(authorized, account.ID, "proposal", "command"); !errors.Is(err, ErrSendNotAuthorized) || provider.calls != 0 {
					t.Fatalf("stale per-run grant accepted: %v calls=%d", err, provider.calls)
				}
				return
			}
			if _, err := sender.Send(authorized, account.ID, "proposal", "command"); !errors.Is(err, ErrSendNotAuthorized) || provider.calls != 0 {
				t.Fatalf("declined approval accepted: %v calls=%d", err, provider.calls)
			}
			fixtureHub.ask.Answer = "approve"
			approval.calls = 0
			if change == "corrupt" {
				_, key, e := repo.GetAttachment(ctx, draft.Scope, content.AttachmentRefs[0])
				if e != nil {
					t.Fatal(e)
				}
				if e = blobs.Put(ctx, key, bytes.NewReader([]byte("different bytes")), "text/plain"); e != nil {
					t.Fatal(e)
				}
				if _, e = sender.Send(authorized, account.ID, "proposal", "command"); !errors.Is(e, ErrDecisionFilesUnavailable) || provider.calls != 0 {
					t.Fatalf("corrupt attachment submitted: %v calls=%d", e, provider.calls)
				}
				return
			}
			receipt, err := sender.Send(authorized, account.ID, "proposal", "command")
			if change != "unchanged" && change != "shared_agent" && change != "attached" {
				if !errors.Is(err, ErrSendConflict) || provider.calls != 0 {
					t.Fatalf("edited draft sent %+v %v calls=%d", receipt, err, provider.calls)
				}
				return
			}
			if err != nil || receipt.MessageID != "provider-message" || provider.calls != 1 {
				t.Fatalf("send %+v %v calls=%d", receipt, err, provider.calls)
			}
			if change == "attached" && !bytes.Contains(provider.raw, []byte(base64.StdEncoding.EncodeToString([]byte("synthetic attachment")))) {
				t.Fatal("approved attachment bytes missing from provider MIME")
			}
			if _, err = sender.Send(authorized, account.ID, "proposal", "command"); !errors.Is(err, ErrSendConflict) || provider.calls != 1 {
				t.Fatalf("duplicate %v calls=%d", err, provider.calls)
			}
		})
	}
}
