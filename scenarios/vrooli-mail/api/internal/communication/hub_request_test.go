package communication

import (
	"strings"
	"testing"
	"time"

	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
)

func TestBuildDecisionAskBindsExactTermsAndFiles(t *testing.T) {
	snapshot := exampleSnapshot()
	check := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	deadline := check.Add(24 * time.Hour)
	review := DecisionContext{Question: "Send?", Why: "Relevant to recipient.", FollowUpOwner: "Team", OnReply: "Review response.", OnSilence: "Review in a week.", Verification: RecipientCheck{Status: "partial", Details: "Mailbox listed.", CheckedAt: &check}, ReviewFiles: []ReviewFile{{Name: "brief", Ref: "review/brief.pdf", SHA256: strings.Repeat("b", 64)}}, OutgoingRefs: []string{"outgoing"}}
	packet := []*conversations.AskAttachment{
		{Name: "review", Kind: conversations.AskAttachment_KIND_FOLDER, Entries: []*conversations.AskAttachmentEntry{{Path: "brief.pdf", Sha256: strings.Repeat("b", 64)}}},
		{Name: "outgoing", Kind: conversations.AskAttachment_KIND_FILE, Sha256: snapshot.Attachments[0].SHA256},
	}
	request, err := BuildDecisionAsk("proposal-1", snapshot, review, deadline, packet)
	if err != nil {
		t.Fatal(err)
	}
	digest, _ := snapshot.Digest()
	if request.TemplateName != "email-decision" || request.TemplateData.AsMap()["revision"] != digest || request.GetAnswerWindow() != "deadline" || request.GetDefaultAnswer() != "" {
		t.Fatal("decision does not bind expected terms")
	}
	again, err := BuildDecisionAsk("proposal-1", snapshot, review, deadline, packet)
	if err != nil || again.IdempotencyKey != request.IdempotencyKey {
		t.Fatalf("unstable idempotency: %v", err)
	}
	changed := review
	changed.Why = "Different context"
	other, err := BuildDecisionAsk("proposal-1", snapshot, changed, deadline, packet)
	if err != nil || other.IdempotencyKey == request.IdempotencyKey {
		t.Fatalf("changed context reused idempotency: %v", err)
	}
	packet[1].Sha256 = strings.Repeat("c", 64)
	if request.Attachments[1].Sha256 != snapshot.Attachments[0].SHA256 {
		t.Fatal("caller mutation changed built packet")
	}
	if _, err := BuildDecisionAsk("proposal-1", snapshot, review, deadline, packet); err == nil {
		t.Fatal("mismatched outgoing attachment accepted")
	}
	packet[1].Sha256 = snapshot.Attachments[0].SHA256
	packet[0].Entries[0].Path = "other.pdf"
	if _, err := BuildDecisionAsk("proposal-1", snapshot, review, deadline, packet); err == nil {
		t.Fatal("missing review file accepted")
	}
}
