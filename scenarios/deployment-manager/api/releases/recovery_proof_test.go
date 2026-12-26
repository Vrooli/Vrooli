package releases

import (
	"testing"
	"time"
)

func TestRecoveryProofBindsActionAndHealth(t *testing.T) {
	for _, tc := range []struct{ action, outcome, health string }{
		{"halt", "halted", "stopped"}, {"withdraw", "withdrawn", "stopped"},
		{"rollback", "rolled_back", "healthy"}, {"rollback", "rolled_back", "channel_restored"},
		{"forward_repair", "forward_repaired", "healthy"}, {"forward_repair", "forward_repaired", "channel_updated"},
	} {
		r := RecoveryReceipt{ReceiptID: "id", ReleaseID: "release", CandidateID: "candidate", DestinationRevisionID: "revision", DeploymentID: "target", ExternalReceipt: "proof", ObservedAt: time.Now(), Action: tc.action, Outcome: tc.outcome, Health: tc.health}
		if !r.Valid() {
			t.Fatalf("valid receipt rejected: %+v", tc)
		}
		for _, other := range []string{"halt", "withdraw", "rollback", "forward_repair", "unknown"} {
			if other == tc.action {
				continue
			}
			r.Action = other
			if r.Valid() {
				t.Fatalf("%s accepted %+v", other, tc)
			}
		}
		r.Action = tc.action
		r.Health = "channel_updated"
		if tc.action == "forward_repair" {
			r.Health = "channel_restored"
		}
		if r.Valid() {
			t.Fatalf("accepted unrelated health for %s", tc.action)
		}
	}
}

func TestRecoveryPreviewCannotProveExecution(t *testing.T) {
	q := RecoveryRequest{CandidateID: "candidate", DestinationRevisionID: "revision", Action: "rollback", DryRun: true}
	r := RecoveryReceipt{ReleaseID: "release", CandidateID: q.CandidateID, DestinationRevisionID: q.DestinationRevisionID, DeploymentID: "target", Action: q.Action, Outcome: "preview", DryRun: true, PreviewRef: "preview"}
	matches := func() bool { return q.matchesReceipt(&r, "release", "target") }
	if !matches() || r.Valid() {
		t.Fatal("preview must be accepted only as a preview")
	}
	q.DryRun = false
	q.PreviewRef = "preview"
	if matches() {
		t.Fatal("execution accepted a preview")
	}
	r.ReceiptID, r.ExternalReceipt, r.ObservedAt = "receipt", "owner", time.Now()
	r.DryRun, r.Outcome, r.Health = false, "rolled_back", "healthy"
	if !matches() {
		t.Fatal("matching effect was rejected")
	}
	q.PreviewRef = "other"
	if matches() {
		t.Fatal("effect attests a different preview")
	}
	q.DryRun = true
	if matches() {
		t.Fatal("preview accepted a completed effect")
	}
}
