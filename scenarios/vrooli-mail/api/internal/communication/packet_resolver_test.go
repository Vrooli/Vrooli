package communication

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/drafts"
)

type sourceFixture struct {
	content       []byte
	version       string
	allow, revoke bool
	reads, checks int
}

func (s *sourceFixture) ReadReviewFile(_ context.Context, scope ProposalScope, ref string) (ReviewSource, error) {
	s.reads++
	if !s.allow || scope.OwnerSubject != "owner" || scope.AccountID != "account" || ref != "evidence" {
		return ReviewSource{}, errors.New("denied")
	}
	return ReviewSource{Content: s.content, MediaType: "application/pdf", Version: s.version}, nil
}
func (s *sourceFixture) RecheckReviewFile(_ context.Context, scope ProposalScope, ref, version string) error {
	s.checks++
	if s.revoke || !s.allow || scope.OwnerSubject != "owner" || ref != "evidence" || version != s.version {
		return errors.New("revoked")
	}
	return nil
}

type uploadFixture struct {
	calls   int
	content []byte
}

func (u *uploadFixture) UploadBlob(_ context.Context, _ string, _ int64, _ string, src io.Reader) error {
	u.calls++
	data, err := io.ReadAll(src)
	u.content = data
	return err
}
func TestReviewFilesRequireSourceAuthorityAndRecheckBeforeSubmission(t *testing.T) {
	now := time.Now()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write"}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	d := &proposalDraftFixture{draft: drafts.Draft{ID: "draft", Scope: drafts.Scope{OwnerSubject: "owner", AccountID: "account"}, Revision: 1, Content: drafts.Content{Sender: "sender@example.test", To: []string{"to@example.test"}, Subject: "Subject", TextBody: "Body"}}}
	a := proposalAccountsFixture{account: accounts.Account{ID: "account", Provider: "gmail", ProviderAccountID: "provider", BindingID: "binding"}}
	submit := &proposalSubmitFixture{}
	source := &sourceFixture{content: []byte("synthetic evidence"), version: "version-1", allow: true}
	upload := &uploadFixture{}
	sum := sha256.Sum256(source.content)
	review := DecisionContext{Question: "Send?", Why: "Context", FollowUpOwner: "Owner", OnReply: "Review", OnSilence: "Wait", Verification: RecipientCheck{Status: "unverified", Details: "Not verified"}, ReviewFiles: []ReviewFile{{Name: "Product reference", Ref: "evidence", SHA256: hex.EncodeToString(sum[:])}}}
	svc := ProposalService{Drafts: d, Accounts: a, Grants: proposalGrantFixture{allowed: true}, Submitter: submit, Links: draftLinkFixture{}, Packets: AuthorizedPacketResolver{Source: source, Uploader: upload}, Now: func() time.Time { return now }}
	source.revoke = true
	if _, err := svc.RequestReview(ctx, "account", "draft", 1, "proposal", review, now.Add(time.Hour)); !errors.Is(err, ErrDecisionFilesUnavailable) || submit.calls != 0 || upload.calls != 1 {
		t.Fatalf("revoked %v upload=%d submit=%d", err, upload.calls, submit.calls)
	}
	source.revoke = false
	d.calls = 0
	result, err := svc.RequestReview(ctx, "account", "draft", 1, "proposal", review, now.Add(time.Hour))
	if err != nil || result.AskID != "fixture" || submit.calls != 1 || len(submit.ask.Attachments) != 1 || submit.ask.Attachments[0].Name != "evidence" || string(upload.content) != "synthetic evidence" {
		t.Fatalf("sealed %+v %v", result, err)
	}
	source.allow = false
	d.calls = 0
	if _, err = svc.RequestReview(ctx, "account", "draft", 1, "other", review, now.Add(time.Hour)); !errors.Is(err, ErrDecisionFilesUnavailable) || submit.calls != 1 {
		t.Fatalf("denied %v", err)
	}
	// A human can provide new bytes directly without inheriting document access.
	review.ReviewFiles[0].MediaType = "text/plain"
	review.ReviewFiles[0].Content = []byte("synthetic evidence")
	d.calls = 0
	if _, err = svc.RequestReview(ctx, "account", "draft", 1, "direct", review, now.Add(time.Hour)); err != nil || submit.calls != 2 || source.reads != 3 || string(upload.content) != "synthetic evidence" || len(submit.ask.Attachments) != 1 {
		t.Fatalf("direct review: %v reads=%d submits=%d", err, source.reads, submit.calls)
	}
}

func TestReviewFileResolverRejectsUnverifiedBytesAndUnsafeNames(t *testing.T) {
	source := &sourceFixture{content: []byte("bytes"), version: "v", allow: true}
	upload := &uploadFixture{}
	resolver := AuthorizedPacketResolver{Source: source, Uploader: upload}
	scope := ProposalScope{OwnerSubject: "owner", AccountID: "account"}
	snapshot := Snapshot{AccountID: "account"}
	review := DecisionContext{ReviewFiles: []ReviewFile{{Name: "Evidence", Ref: "evidence", SHA256: strings.Repeat("0", 64)}}}
	if _, err := resolver.ResolveDecisionPacket(context.Background(), scope, snapshot, review); !errors.Is(err, ErrDecisionFilesUnavailable) || upload.calls != 0 {
		t.Fatalf("hash mismatch %v uploads=%d", err, upload.calls)
	}
	review.ReviewFiles[0].Ref = "../secret"
	before := source.reads
	if _, err := resolver.ResolveDecisionPacket(context.Background(), scope, snapshot, review); !errors.Is(err, ErrDecisionFilesUnavailable) || source.reads != before {
		t.Fatalf("unsafe reference %v", err)
	}
}

func TestDirectReviewFileRequiresIndependentHumanAndChecksBytes(t *testing.T) {
	content := []byte("synthetic owner-provided evidence")
	sum := sha256.Sum256(content)
	upload := &uploadFixture{}
	source := &sourceFixture{}
	resolver := AuthorizedPacketResolver{Source: source, Uploader: upload}
	scope := ProposalScope{OwnerSubject: "owner", AccountID: "account"}
	snapshot := Snapshot{AccountID: "account"}
	review := DecisionContext{ReviewFiles: []ReviewFile{{Name: "Evidence", Ref: "review-1", SHA256: hex.EncodeToString(sum[:]), MediaType: "text/plain", Content: content}}}
	human := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Issuer: "issuer", Verified: true, ExpiresAt: time.Now().Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), human)
	agent := human
	agent.Kind, agent.Subject, agent.Owner, agent.Source = identity.ActorAgent, "run", "owner", identity.SourceAgentProvenance
	if _, err := resolver.ResolveDecisionPacket(identity.WithPrincipal(context.Background(), agent), scope, snapshot, review); !errors.Is(err, ErrDecisionFilesUnavailable) || upload.calls != 0 {
		t.Fatalf("agent supplied direct bytes: %v", err)
	}
	packet, err := resolver.ResolveDecisionPacket(ctx, scope, snapshot, review)
	if err != nil || upload.calls != 1 || string(upload.content) != string(content) || source.reads != 0 || len(packet.Attachments) != 1 {
		t.Fatalf("human file: %+v %v", packet, err)
	}
	if err = packet.Recheck(ctx); err != nil {
		t.Fatal(err)
	}
	other := human
	other.Subject = "other"
	if err = packet.Recheck(identity.WithPrincipal(context.Background(), other)); !errors.Is(err, ErrDecisionFilesUnavailable) {
		t.Fatalf("changed human: %v", err)
	}
	review.ReviewFiles[0].Content = []byte("changed")
	if _, err = resolver.ResolveDecisionPacket(ctx, scope, snapshot, review); !errors.Is(err, ErrDecisionFilesUnavailable) || upload.calls != 1 {
		t.Fatalf("changed bytes: %v", err)
	}
}

type outgoingFixture struct {
	item    drafts.Attachment
	content []byte
}

func (f *outgoingFixture) Read(_ context.Context, scope drafts.Scope, ref string) (drafts.Attachment, []byte, error) {
	if scope.OwnerSubject != "owner" || scope.AccountID != "account" || ref != f.item.Ref {
		return drafts.Attachment{}, nil, ErrDecisionFilesUnavailable
	}
	return f.item, f.content, nil
}

func TestInlineDraftMappingIsPartOfReviewedSnapshot(t *testing.T) {
	data := []byte("image")
	sum := sha256.Sum256(data)
	source := &outgoingFixture{item: drafts.Attachment{Ref: "inline-ref", Filename: "image.png", MediaType: "image/png", SHA256: hex.EncodeToString(sum[:]), SizeBytes: int64(len(data))}, content: data}
	account := accounts.Account{ID: "account", Provider: "gmail", ProviderAccountID: "provider", BindingID: "binding"}
	draft := drafts.Draft{Scope: drafts.Scope{OwnerSubject: "owner", AccountID: "account"}, Content: drafts.Content{Sender: "sender@example.test", To: []string{"to@example.test"}, HTMLBody: `<img src="cid:logo@example.test">`, AttachmentRefs: []string{"inline-ref"}, AttachmentContentIDs: []string{"logo@example.test"}}}
	snapshot, err := snapshotFromDraft(context.Background(), account, draft, source)
	if err != nil || len(snapshot.Attachments) != 1 || snapshot.Attachments[0].Disposition != "inline" || snapshot.Attachments[0].ContentID != "logo@example.test" {
		t.Fatalf("snapshot=%+v err=%v", snapshot, err)
	}
	before, err := snapshot.Digest()
	if err != nil {
		t.Fatal(err)
	}
	draft.Content.AttachmentContentIDs[0] = "other@example.test"
	if _, err = snapshotFromDraft(context.Background(), account, draft, source); err == nil {
		t.Fatal("unresolved inline reference accepted")
	}
	draft.Content.HTMLBody = `<img src="cid:other@example.test">`
	changed, err := snapshotFromDraft(context.Background(), account, draft, source)
	if err != nil {
		t.Fatal(err)
	}
	after, err := changed.Digest()
	if err != nil || before == after {
		t.Fatalf("mapping changed without digest change: %v", err)
	}
	draft.Content.AttachmentContentIDs = []string{"one@example.test", "other@example.test"}
	if _, err = snapshotFromDraft(context.Background(), account, draft, source); err == nil {
		t.Fatal("mismatched inline mapping accepted")
	}
}

func TestOutgoingAttachmentIsProjectedSealedAndRechecked(t *testing.T) {
	ctx := context.Background()
	data := []byte("synthetic outgoing bytes")
	sum := sha256.Sum256(data)
	source := &outgoingFixture{item: drafts.Attachment{Ref: "outbound-ref", Filename: "offer.pdf", MediaType: "application/pdf", SHA256: hex.EncodeToString(sum[:]), SizeBytes: int64(len(data))}, content: data}
	account := accounts.Account{ID: "account", Provider: "gmail", ProviderAccountID: "provider", BindingID: "binding"}
	draft := drafts.Draft{ID: "draft", Scope: drafts.Scope{OwnerSubject: "owner", AccountID: "account"}, Revision: 1, Content: drafts.Content{Sender: "sender@example.test", To: []string{"recipient@example.test"}, Subject: "Example", TextBody: "Message", AttachmentRefs: []string{source.item.Ref}}}
	snapshot, err := snapshotFromDraft(ctx, account, draft, source)
	if err != nil || len(snapshot.Attachments) != 1 || snapshot.Attachments[0].SHA256 != source.item.SHA256 {
		t.Fatalf("snapshot %+v %v", snapshot, err)
	}
	uploader := &uploadFixture{}
	resolver := AuthorizedPacketResolver{Source: &sourceFixture{}, DraftAttachments: source, Uploader: uploader}
	review := DecisionContext{Question: "Send?", Why: "Context", FollowUpOwner: "Owner", OnReply: "Read", OnSilence: "Wait", Verification: RecipientCheck{Status: "unverified", Details: "Not checked"}, OutgoingRefs: []string{"outgoing-1"}, OutgoingSourceRefs: []string{source.item.Ref}}
	sealed, err := resolver.ResolveDecisionPacket(ctx, ProposalScope{OwnerSubject: "owner", AccountID: "account"}, snapshot, review)
	if err != nil || len(sealed.Attachments) != 1 || string(uploader.content) != string(data) {
		t.Fatalf("packet %+v %v", sealed, err)
	}
	ask, err := BuildDecisionAsk("proposal", snapshot, review, time.Now().Add(time.Hour), sealed.Attachments)
	if err != nil || !snapshotMatchesDecision(snapshot, ask.TemplateData) {
		t.Fatalf("decision %v", err)
	}
	if err = sealed.Recheck(ctx); err != nil {
		t.Fatal(err)
	}
	principal := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Issuer: "issuer", Verified: true, Scopes: []string{"vrooli-mail:write"}, ExpiresAt: time.Now().Add(time.Hour)}
	submitter := &proposalSubmitFixture{}
	svc := ProposalService{Drafts: &proposalDraftFixture{draft: draft}, Accounts: proposalAccountsFixture{account: account}, Grants: proposalGrantFixture{allowed: true}, Submitter: submitter, Links: draftLinkFixture{}, Packets: resolver, Attachments: source, Now: time.Now}
	review.OutgoingRefs, review.OutgoingSourceRefs = nil, nil
	if _, err = svc.RequestReview(identity.WithPrincipal(ctx, principal), "account", "draft", 1, "proposal", review, time.Now().Add(time.Hour)); err != nil || submitter.calls != 1 || len(submitter.ask.Attachments) != 1 {
		t.Fatalf("request with outgoing attachment: %v", err)
	}
	source.content = []byte("changed outgoing bytes")
	if err = sealed.Recheck(ctx); !errors.Is(err, ErrDecisionFilesUnavailable) {
		t.Fatalf("changed file accepted: %v", err)
	}
	if _, err = BuildMIME(ctx, snapshot, "<fixture@example.test>", draftMIMESource{reader: source, scope: draft.Scope, refs: draft.Content.AttachmentRefs}); !errors.Is(err, ErrMessageConstruction) {
		t.Fatalf("changed file reached MIME: %v", err)
	}
}
