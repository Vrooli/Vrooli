package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/coreactivation"
)

func TestRootWorkerModesCannotBeCombinedWithPressureReporting(t *testing.T) {
	for _, args := range [][]string{{"--core-update-capability", "--report-only"}, {"--reconcile-core-updates", "--report-only"}, {"--core-update-execute", "id", "store", "--report-only"}, {"--enroll-core-updates", "--report-only"}, {"--submit-core-update", "image", "root", "--report-only"}, {"--rollback-verified-core-update", "id", "candidate", "--report-only"}} {
		var out, stderr bytes.Buffer
		if handled, code := runCoreActivationCommand(args, &out, &stderr); !handled || code != 2 || out.Len() != 0 {
			t.Fatalf("mixed invocation reached root effects: %v %t %d", args, handled, code)
		}
	}
	var out, stderr bytes.Buffer
	if handled, _ := runCoreActivationCommand([]string{"--report-only"}, &out, &stderr); handled {
		t.Fatal("pressure reporting entered activation mode")
	}
}

func TestVerifiedRollbackModeRequiresExactFixedArguments(t *testing.T) {
	for _, args := range [][]string{{"--rollback-verified-core-update"}, {"--rollback-verified-core-update", "id"}, {"--rollback-verified-core-update", "id", "candidate", "extra"}} {
		var out, stderr bytes.Buffer
		handled, code := runCoreActivationCommand(args, &out, &stderr)
		if !handled || code != 2 || out.Len() != 0 || !strings.Contains(stderr.String(), "invalid fixed root update invocation") {
			t.Fatalf("invalid rollback invocation reached effects: %v handled=%t code=%d out=%q err=%q", args, handled, code, out.String(), stderr.String())
		}
	}
}

func TestVerifiedRollbackReceiptRequiresRestoredExactOperation(t *testing.T) {
	previous := rollbackVerifiedRootUpdate
	t.Cleanup(func() { rollbackVerifiedRootUpdate = previous })
	const id = "11111111111111111111111111111111"
	const candidate = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	var gotHome, gotID, gotCandidate string
	rollbackVerifiedRootUpdate = func(_ context.Context, home, operationID, candidateSHA string) (coreactivation.Record, error) {
		gotHome, gotID, gotCandidate = home, operationID, candidateSHA
		return coreactivation.Record{ID: id, CandidateSHA: candidate, Phase: coreactivation.FailedRestored, FailureClass: coreactivation.FailurePostVerificationPublication}, nil
	}
	var out, stderr bytes.Buffer
	if code := runVerifiedCoreUpdateRollback(context.Background(), "/home/test", id, candidate, &out, &stderr); code != 0 {
		t.Fatalf("valid verified rollback was rejected: code=%d stderr=%q", code, stderr.String())
	}
	if gotHome != "/home/test" || gotID != id || gotCandidate != candidate {
		t.Fatalf("rollback request binding = %q/%q/%q", gotHome, gotID, gotCandidate)
	}
	var receipt struct {
		ID           string               `json:"id"`
		Phase        coreactivation.Phase `json:"phase"`
		FailureClass string               `json:"failure_class"`
	}
	if err := json.Unmarshal(out.Bytes(), &receipt); err != nil || receipt.ID != id || receipt.Phase != coreactivation.FailedRestored || receipt.FailureClass != coreactivation.FailurePostVerificationPublication {
		t.Fatalf("rollback receipt = %q, err=%v", out.String(), err)
	}

	for _, tc := range []struct {
		name   string
		record coreactivation.Record
		err    error
	}{
		{name: "still verified", record: coreactivation.Record{ID: id, CandidateSHA: candidate, Phase: coreactivation.Verified, FailureClass: coreactivation.FailurePostVerificationPublication}},
		{name: "wrong operation", record: coreactivation.Record{ID: strings.Repeat("2", 32), CandidateSHA: candidate, Phase: coreactivation.FailedRestored, FailureClass: coreactivation.FailurePostVerificationPublication}},
		{name: "wrong candidate", record: coreactivation.Record{ID: id, CandidateSHA: strings.Repeat("b", 64), Phase: coreactivation.FailedRestored, FailureClass: coreactivation.FailurePostVerificationPublication}},
		{name: "wrong class", record: coreactivation.Record{ID: id, CandidateSHA: candidate, Phase: coreactivation.FailedRestored, FailureClass: "verification"}},
		{name: "recover error", record: coreactivation.Record{ID: id, CandidateSHA: candidate, Phase: coreactivation.Restoring, FailureClass: coreactivation.FailurePostVerificationPublication}, err: errors.New("restore remains unresolved")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rollbackVerifiedRootUpdate = func(context.Context, string, string, string) (coreactivation.Record, error) { return tc.record, tc.err }
			var output, diagnostics bytes.Buffer
			if code := runVerifiedCoreUpdateRollback(context.Background(), "/home/test", id, candidate, &output, &diagnostics); code == 0 {
				t.Fatalf("invalid rollback result accepted: %#v", tc)
			}
			if diagnostics.Len() == 0 {
				t.Fatal("rejected rollback did not explain its failure")
			}
		})
	}
}

func TestRefusalReasonStaysWithinTheInstallerReceiptBound(t *testing.T) {
	short := "core activation: another activation remains unresolved"
	if boundedRefusalReason(short) != short {
		t.Fatal("a short refusal reason was altered")
	}
	var long strings.Builder
	long.WriteString("candidate changes the persistent-state contract:")
	for long.Len() < 20<<10 {
		long.WriteString("\n  - owner resources: stored type internal/resources.ManagedServiceState field Example added (json \"example\", type string)")
	}
	bounded := boundedRefusalReason(long.String())
	if len(bounded) > 7<<10 || !strings.HasSuffix(bounded, "compare them in full)") || strings.Contains(bounded[:len(bounded)-200], "(json \"example\", type stri\n") {
		t.Fatalf("bounded reason is %d bytes or cut mid-entry", len(bounded))
	}
}

func TestOperatorModesRefuseAgentSessionsBeforeAnyEffect(t *testing.T) {
	old := operatorCallerEvidence
	t.Cleanup(func() { operatorCallerEvidence = old })
	operatorCallerEvidence = func() string { return "its process runs in the agent session scope vrooli-agent-codex-1.scope" }
	for _, args := range [][]string{{"--enroll-core-updates"}, {"--disable-core-updates"}, {"--retry-core-update", "/candidate", "/repo"}} {
		var out, stderr bytes.Buffer
		handled, code := runCoreActivationCommand(args, &out, &stderr)
		if !handled || code != 1 || out.Len() != 0 || !strings.Contains(stderr.String(), "operator decision") || !strings.Contains(stderr.String(), "vrooli-agent-codex-1") {
			t.Fatalf("%v from an agent session was not refused first: %t %d %q", args, handled, code, stderr.String())
		}
	}
}
