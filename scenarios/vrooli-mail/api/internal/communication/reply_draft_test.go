package communication

import (
	"context"
	"strings"
	"testing"

	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/drafts"
)

func TestReplyDraftThreadContextReachesDecisionAndMIME(t *testing.T) {
	a := accounts.Account{ID: "account", Provider: "gmail", ProviderAccountID: "provider", BindingID: "binding"}
	d := drafts.Draft{Scope: drafts.Scope{OwnerSubject: "owner", AccountID: "account"}, Content: drafts.Content{Sender: "owner@example.test", To: []string{"recipient@example.test"}, Subject: "Re: Test", TextBody: "Reply", ThreadID: "thread", InReplyTo: "<original@example.test>", References: []string{"<earlier@example.test>", "<original@example.test>"}}}
	snapshot, err := snapshotFromDraft(context.Background(), a, d, nil)
	if err != nil || snapshot.ThreadID != "thread" || snapshot.InReplyTo != d.Content.InReplyTo || len(snapshot.References) != 2 {
		t.Fatalf("snapshot %+v %v", snapshot, err)
	}
	review := DecisionContext{Question: "Send?", Why: "Reply", FollowUpOwner: "Owner", OnReply: "Review", OnSilence: "Wait", Verification: RecipientCheck{Status: "unverified", Details: "Unverified"}}
	data, err := DecisionData(snapshot, review)
	if err != nil || data["threadId"] != "thread" || data["inReplyTo"] != d.Content.InReplyTo {
		t.Fatalf("decision %+v %v", data, err)
	}
	raw, err := BuildMIME(context.Background(), snapshot, "<new@example.test>", nil)
	if err != nil || !strings.Contains(string(raw), "In-Reply-To: <original@example.test>\r\n") || !strings.Contains(string(raw), "References: <earlier@example.test> <original@example.test>\r\n") {
		t.Fatalf("MIME headers missing: %v", err)
	}
	d.Content.InReplyTo = "invalid\r\nBcc: victim@example.test"
	if _, err = snapshotFromDraft(context.Background(), a, d, nil); err == nil {
		t.Fatal("unsafe reply header accepted for review")
	}
}
