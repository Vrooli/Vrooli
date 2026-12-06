package communication

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestDecisionDataUsesExactSnapshotAndHubSchema(t *testing.T) {
	snapshot := exampleSnapshot()
	checked := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	ctx := DecisionContext{Question: "Send?", Why: "Relevant to the recipient.", FollowUpOwner: "Team", FollowUpAgentRunID: "run-123", OnReply: "Review response.", OnSilence: "Review in a week.", NotifyAccountOwner: true, Verification: RecipientCheck{Status: "partial", Details: "Mailbox listed; role unconfirmed.", CheckedAt: &checked}, ReviewFiles: []ReviewFile{{Name: "example", Ref: "review/example", SHA256: strings.Repeat("b", 64)}}, OutgoingRefs: []string{"outgoing.pdf"}}
	data, err := DecisionData(snapshot, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if data["body"] != snapshot.TextBody || data["htmlBody"] != snapshot.HTMLBody || data["sender"] != snapshot.Sender || data["threadId"] != snapshot.ThreadID {
		t.Fatal("decision diverged from snapshot")
	}
	if data["followUp"].(map[string]any)["notifyAccountOwner"] != true {
		t.Fatal("owner notification choice missing")
	}
	if data["followUp"].(map[string]any)["agentRunId"] != "run-123" {
		t.Fatal("follow-up agent target missing")
	}
	bad := ctx
	bad.FollowUpAgentRunID = "../other"
	if _, err := DecisionData(snapshot, bad); err == nil {
		t.Fatal("unsafe follow-up target accepted")
	}
	digest, _ := snapshot.Digest()
	if data["revision"] != digest {
		t.Fatal("revision differs from snapshot digest")
	}
	recipients := data["recipients"].([]any)
	if len(recipients) != 3 || recipients[2].(map[string]any)["address"] != snapshot.Bcc[0] {
		t.Fatalf("recipients: %+v", recipients)
	}
	attachment := data["attachments"].([]any)[0].(map[string]any)
	if attachment["sha256"] != snapshot.Attachments[0].SHA256 || attachment["name"] != snapshot.Attachments[0].Filename {
		t.Fatal("attachment differs from snapshot")
	}
	if _, err := structpb.NewStruct(data); err != nil {
		t.Fatalf("protobuf data: %v", err)
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	var instance any
	if err := json.Unmarshal(encoded, &instance); err != nil {
		t.Fatal(err)
	}
	schema, err := jsonschema.Compile("../../../../notification-hub/skills/notification-hub/kit/schemas/email-decision.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(instance); err != nil {
		t.Fatalf("Hub schema: %v", err)
	}
	ctx.OutgoingRefs = nil
	if _, err := DecisionData(snapshot, ctx); err == nil {
		t.Fatal("missing outgoing reference accepted")
	}
	ctx.OutgoingRefs = []string{"outgoing.pdf"}
	snapshot.Attachments[0].SizeBytes = 1<<53 + 1
	if _, err := DecisionData(snapshot, ctx); err == nil {
		t.Fatal("imprecise protobuf byte count accepted")
	}
	snapshot.Attachments[0].SizeBytes = 12
	ctx.Verification.CheckedAt = nil
	if _, err := DecisionData(snapshot, ctx); err == nil {
		t.Fatal("undated verification accepted")
	}
}
