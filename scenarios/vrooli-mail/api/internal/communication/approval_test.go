package communication

import (
	"testing"
	"time"

	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	"google.golang.org/protobuf/proto"
)

func TestApprovalRequiresExactCurrentSnapshotAndVerifiedHuman(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	snapshot := exampleSnapshot()
	snapshot.Attachments = nil
	review := DecisionContext{Question: "Send?", Why: "Relevant.", FollowUpOwner: "Team", OnReply: "Review.", OnSilence: "Review later.", Verification: RecipientCheck{Status: "unverified", Details: "Not checked."}}
	req, err := BuildDecisionAsk("proposal", snapshot, review, now.Add(time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	stored := StoredProposal{Request: req, AskID: "ask", Status: "ready"}
	ask := &conversations.Ask{Id: "ask", Source: "vrooli-mail", RequesterRef: req.IdempotencyKey, Kind: "decision", TemplateName: "email-decision", Question: req.Question, Options: req.Options, TemplateData: req.TemplateData, State: "answered", Answer: "approve", AnsweredBy: "owner", AnsweredByIdentityKind: "verified_human", AnsweredByIdentitySource: "cloudflare_access", AnsweredAt: now.Add(-time.Minute).Format(time.RFC3339Nano), Deadline: req.Deadline}
	if _, err := verifyApproval(stored, ask, "owner", snapshot, now); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*conversations.Ask){
		"different owner": func(a *conversations.Ask) { a.AnsweredBy = "other" }, "unknown actor": func(a *conversations.Ask) { a.AnsweredByIdentityKind = "unknown" },
		"unknown authority": func(a *conversations.Ask) { a.AnsweredByIdentitySource = "" }, "revision changed": func(a *conversations.Ask) { a.RevisionCount = 1 },
		"different source": func(a *conversations.Ask) { a.Source = "other" }, "default answer": func(a *conversations.Ask) { a.State = "defaulted" },
		"late answer": func(a *conversations.Ask) { a.Late = true }, "different content": func(a *conversations.Ask) {
			a.TemplateData.Fields["body"].GetStringValue()
			a.TemplateData.Fields["body"] = nil
		},
		"deadline changed": func(a *conversations.Ask) { a.Deadline = now.Add(2 * time.Hour).Format(time.RFC3339) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			a := proto.Clone(ask).(*conversations.Ask)
			mutate(a)
			if _, err := verifyApproval(stored, a, "owner", snapshot, now); err == nil {
				t.Fatal("invalid approval accepted")
			}
		})
	}
	modified := snapshot
	modified.Bcc = []string{"different@example.test"}
	if _, err := verifyApproval(stored, ask, "owner", modified, now); err == nil {
		t.Fatal("changed snapshot accepted")
	}
	for name, mutate := range map[string]func(*Snapshot){
		"provider":         func(s *Snapshot) { s.ProviderID = "other" },
		"provider account": func(s *Snapshot) { s.ProviderAccountID = "other" },
		"connection":       func(s *Snapshot) { s.BindingID = "other" },
		"account":          func(s *Snapshot) { s.AccountID = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			changed := snapshot
			mutate(&changed)
			if _, err := verifyApproval(stored, ask, "owner", changed, now); err == nil {
				t.Fatal("approval accepted for changed account identity")
			}
		})
	}
	if _, err := verifyApproval(stored, ask, "owner", snapshot, now.Add(2*time.Hour)); err == nil {
		t.Fatal("expired approval accepted")
	}
}
