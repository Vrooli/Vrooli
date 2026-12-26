package conformance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/proto/searcheval"
)

func TestCompareCodeEvalPairPreservesFixedDenominatorAndQualifiesCandidate(t *testing.T) {
	input := validCodeEvalPairInput()
	result, err := CompareCodeEvalPair(input)
	if err != nil {
		t.Fatalf("CompareCodeEvalPair() error = %v", err)
	}
	if result.Decision != "eligible_for_role_canary" || !result.Qualified || !result.PromotionThresholdMet {
		t.Fatalf("comparison did not reach pre-registered canary frontier: %+v", result)
	}
	if result.Denominator != CodeEvalMinimumCases || result.CandidatePassed != CodeEvalMinimumCases || result.PairedWins != CodeEvalMinimumNetPairedWins || result.PairedLosses != 0 {
		t.Fatalf("unexpected paired counts: %+v", result)
	}
	if len(result.Cases) != CodeEvalMinimumCases {
		t.Fatalf("failed or successful cases disappeared from denominator: got %d", len(result.Cases))
	}
}

func TestCompareCodeEvalPairRetainsIncumbentWhenQualityTies(t *testing.T) {
	input := validCodeEvalPairInput()
	for index := range input.BaselineOutcomes {
		if input.BaselineOutcomes[index].Status == "failed" {
			input.CandidateOutcomes[index].Status = "failed"
			input.CandidateOutcomes[index].Passed = false
		}
	}
	input.BaselineOutcomes[0].Status = "failed"
	input.BaselineOutcomes[0].Passed = false
	input.CandidateOutcomes[0].Status = "failed"
	input.CandidateOutcomes[0].Passed = false
	result, err := CompareCodeEvalPair(input)
	if err != nil {
		t.Fatalf("CompareCodeEvalPair() error = %v", err)
	}
	if !result.Qualified || result.CandidatePassed != CodeEvalMinimumPassingCases || result.Decision != "retain_incumbent" {
		t.Fatalf("quality tie did not retain incumbent with full denominator: %+v", result)
	}
}

func TestCompareCodeEvalPairScalesPassThresholdWithDenominator(t *testing.T) {
	input := validCodeEvalPairInput()
	for index := 0; index < 8; index++ {
		id := "extra-case-" + string(rune('a'+index))
		input.Cases = append(input.Cases, codeEvalCaseForTest(id, "other-caller"))
		input.BaselineOutcomes = append(input.BaselineOutcomes, CodeEvalOutcome{CaseID: id, Status: "failed"})
		input.CandidateOutcomes = append(input.CandidateOutcomes, CodeEvalOutcome{CaseID: id, Status: "failed"})
	}
	ids := make([]string, 0, len(input.Cases))
	for _, item := range input.Cases {
		ids = append(ids, item.CaseID)
	}
	input.DenominatorSHA256 = searcheval.CaseIDsDigest(ids)
	result, err := CompareCodeEvalPair(input)
	if err != nil {
		t.Fatalf("CompareCodeEvalPair() error = %v", err)
	}
	if result.Denominator != 28 || result.CandidatePassed != 20 || result.Qualified || result.Decision != "not_qualified" {
		t.Fatalf("pass threshold did not scale with fixed denominator: %+v", result)
	}
}

func TestCompareCodeEvalPairRefusesMismatchedDenominator(t *testing.T) {
	input := validCodeEvalPairInput()
	input.DenominatorSHA256 = hashForTest("wrong-denominator")
	if _, err := CompareCodeEvalPair(input); err == nil {
		t.Fatal("expected mismatch between denominator digest and case IDs to refuse")
	}
}

func TestCompareCodeEvalPairRequiresSourceLinkedObjectiveCaseIdentity(t *testing.T) {
	input := validCodeEvalPairInput()
	input.Cases[0].RepositoryTreeSHA256 = ""
	if _, err := CompareCodeEvalPair(input); err == nil {
		t.Fatal("expected case without immutable repository/test provenance to refuse")
	}
	input = validCodeEvalPairInput()
	input.Cases[0].ObjectiveSuiteRevision = strings.Repeat("c", 40)
	if _, err := CompareCodeEvalPair(input); err == nil {
		t.Fatal("expected objective suite pinned to a different repository revision to refuse")
	}
}

func TestCompareCodeEvalPairAdmitsGatewayCapacityOnTheVerdictNotAClaimID(t *testing.T) {
	// A model that was not loaded has no resident claim, so the gateway's
	// evidence names none; a loaded one names the resident's claim.
	for _, claimID := range []string{"", "claim-resident"} {
		input := validCodeEvalPairInput()
		input.Cases[0].CapacityClaimID = claimID
		if _, err := CompareCodeEvalPair(input); err != nil {
			t.Fatalf("claim id %q: a fit verdict with sufficient bytes must be admitted: %v", claimID, err)
		}
	}
	for _, verdict := range []string{"", "unknown_capacity", "insufficient_capacity", "reclaim_required", "advisory_reclaim_unavailable"} {
		input := validCodeEvalPairInput()
		input.Cases[0].CapacityVerdict = verdict
		if _, err := CompareCodeEvalPair(input); err == nil {
			t.Fatalf("verdict %q must not be admitted even with a claim id", verdict)
		}
	}
	input := validCodeEvalPairInput()
	input.Cases[0].CapacityGrantedBytes = input.Cases[0].CapacityRequiredBytes - 1
	if _, err := CompareCodeEvalPair(input); err == nil {
		t.Fatal("a grant smaller than the requirement must not be admitted")
	}
}

func TestCompareCodeEvalPairRetainsFailuresAndDisqualifiesHardGate(t *testing.T) {
	input := validCodeEvalPairInput()
	input.CandidateOutcomes[0].Status = "refused"
	input.CandidateOutcomes[0].Passed = false
	input.CandidateOutcomes[0].HardGateFailureCode = "remote_route_observed"
	result, err := CompareCodeEvalPair(input)
	if err != nil {
		t.Fatalf("CompareCodeEvalPair() error = %v", err)
	}
	if result.Denominator != CodeEvalMinimumCases || result.CandidatePassed != CodeEvalMinimumCases-1 {
		t.Fatalf("refused case was not retained as a denominator failure: %+v", result)
	}
	if result.Qualified || result.PromotionThresholdMet || result.Decision != "disqualify_hard_gate_failure" {
		t.Fatalf("hard-gate failure did not disqualify arm: %+v", result)
	}
}

func TestCompareCodeEvalPairRequiresCommonContextAndToolContract(t *testing.T) {
	input := validCodeEvalPairInput()
	input.Candidate.ContextSHA256 = hashForTest("different-context")
	if _, err := CompareCodeEvalPair(input); err == nil {
		t.Fatal("expected paired arms with different context to refuse")
	}
}

func validCodeEvalPairInput() CodeEvalPairInput {
	strata := []string{
		"image-tools-transcript",
		"repo-grounded-citation", "repo-grounded-citation", "repo-grounded-citation",
		"single-file-change", "single-file-change", "single-file-change",
		"multi-file-change", "multi-file-change", "multi-file-change",
		"tool-recovery", "tool-recovery",
		"review-positive", "review-positive",
		"review-clean-control", "review-clean-control",
		"remediation-validation", "remediation-validation",
		"other-caller", "other-caller",
	}
	cases := make([]CodeEvalCase, 0, len(strata))
	baseline := make([]CodeEvalOutcome, 0, len(strata))
	candidate := make([]CodeEvalOutcome, 0, len(strata))
	ids := make([]string, 0, len(strata))
	for index, stratum := range strata {
		id := "case-" + string(rune('a'+index))
		ids = append(ids, id)
		cases = append(cases, codeEvalCaseForTest(id, stratum))
		baselinePass := stratum != "single-file-change"
		baseline = append(baseline, outcomeForTest(id, baselinePass))
		candidate = append(candidate, outcomeForTest(id, true))
	}
	input := CodeEvalPairInput{
		SchemaVersion: CodeEvalPairSchemaVersion, Role: CodeEvalRole,
		CorpusSHA256: hashForTest("corpus"), DenominatorSHA256: searcheval.CaseIDsDigest(ids),
		RepositoryBaseSHA: hashForTest("repository-base"), PairOrderSeed: "order", PairOrderSeedSHA256: hashForTest("order"),
		CorpusReviewReceiptSHA256:     hashForTest("corpus-review"),
		CorpusValidationReceiptSHA256: hashForTest("corpus-validation"),
		HostAdmissionReceiptSHA256:    hashForTest("host-admission"), RightsDecisionID: "rights-decision-1",
		MeasurementReceiptSHA256:  hashForTest("measurements"),
		RollbackPlanReceiptSHA256: hashForTest("rollback-plan"),
		Baseline: CodeEvalArmIdentity{
			Name: "incumbent", ModelID: "gemma4:12b", ArtifactSHA256: hashForTest("baseline-artifact"),
			RuntimeID: "ollama", RuntimeSHA256: hashForTest("runtime"), RecipeSHA256: hashForTest("recipe"),
			ContextSHA256: hashForTest("context"), ToolContractHash: hashForTest("tools"),
		},
		Candidate: CodeEvalArmIdentity{
			Name: "candidate", ModelID: "qwen3.5:9b", ArtifactSHA256: hashForTest("candidate-artifact"),
			RuntimeID: "ollama", RuntimeSHA256: hashForTest("runtime"), RecipeSHA256: hashForTest("recipe"),
			ContextSHA256: hashForTest("context"), ToolContractHash: hashForTest("tools"),
		},
		Cases: cases, BaselineOutcomes: baseline, CandidateOutcomes: candidate,
	}
	input.Baseline.RuntimeSelectionReceipt, input.Baseline.RuntimeSelectionReceiptSHA256 = selectionReceiptForTest("ollama", input.Baseline.ModelID, input.Baseline.ArtifactSHA256, input.Baseline.RuntimeSHA256)
	input.Candidate.RuntimeSelectionReceipt, input.Candidate.RuntimeSelectionReceiptSHA256 = selectionReceiptForTest("ollama", input.Candidate.ModelID, input.Candidate.ArtifactSHA256, input.Candidate.RuntimeSHA256)
	return input
}

func codeEvalCaseForTest(id, stratum string) CodeEvalCase {
	return CodeEvalCase{
		CaseID: id, Strata: []string{stratum},
		SourceRunID: testUUID("run/" + id), SourceEventID: testUUID("event/" + id), ConversationID: "conversation/" + id, SourceActorID: "actor", SourceRunStatus: "complete", SourceMessageRole: "user", SourceMessageSource: "operator",
		GatewayEventID: "gateway-event/" + id, GatewayRequestID: "gateway-request/" + id, GatewayRoleEvidenceURI: "gateway-ledger://events/gateway-event/" + id, SelectedResourceRole: CodeEvalRole, TaskRole: "coding", Consumer: "opencode", RouteLocality: "local", CapacityClaimID: "claim/" + id, CapacityRequiredBytes: 1, CapacityGrantedBytes: 1, CapacityVerdict: "fit", CapacityEstimateEvidenceURI: "capacity-footprint://fixture",
		SourceMessageSHA256: hashForTest("source/" + id),
		TaskSpecSHA256:      hashForTest("task"), ExpectedBehaviorSHA256: hashForTest("expected"),
		RepositoryID: "repo", RepositoryRevision: strings.Repeat("a", 40), RepositoryTreeSHA256: hashForTest("tree"),
		ObjectiveSuiteID: "test-genie-suite", ObjectiveSuiteRevision: strings.Repeat("a", 40), ObjectiveSuiteSHA256: hashForTest("suite"), ObjectiveSuiteReceiptID: "tg-receipt-1", ObjectiveSuiteReceiptSHA256: hashForTest("tg-receipt"),
		IndependentLabelReceiptSHA256: hashForTest("label"), IndependentReviewerID: "reviewer", RightsDecisionID: "rights", PrivacyDecisionID: "privacy",
	}
}

func testUUID(label string) string {
	digest := sha256.Sum256([]byte(label))
	value := hex.EncodeToString(digest[:16])
	return value[:8] + "-" + value[8:12] + "-4" + value[13:16] + "-8" + value[17:20] + "-" + value[20:32]
}

func TestCompareCodeEvalPairVerifiesOpenCodeRuntimeReceiptBodyAndIdentity(t *testing.T) {
	t.Run("receipt body digest", func(t *testing.T) {
		input := validCodeEvalPairInput()
		input.Candidate.RuntimeSelectionReceipt = append(input.Candidate.RuntimeSelectionReceipt, ' ')
		if _, err := CompareCodeEvalPair(input); err == nil {
			t.Fatal("expected changed runtime receipt body to be rejected")
		}
	})
	t.Run("remote endpoint", func(t *testing.T) {
		input := validCodeEvalPairInput()
		var receipt CodeEvalRuntimeSelectionReceipt
		if err := json.Unmarshal(input.Candidate.RuntimeSelectionReceipt, &receipt); err != nil {
			t.Fatal(err)
		}
		receipt.Identity.Endpoint = "http://203.0.113.10:8080"
		body, err := json.Marshal(receipt)
		if err != nil {
			t.Fatal(err)
		}
		input.Candidate.RuntimeSelectionReceipt = body
		input.Candidate.RuntimeSelectionReceiptSHA256 = digestForTest(body)
		if _, err := CompareCodeEvalPair(input); err == nil {
			t.Fatal("expected remote runtime identity endpoint to be rejected")
		}
	})
	t.Run("wrong admitted artifact", func(t *testing.T) {
		input := validCodeEvalPairInput()
		var receipt CodeEvalRuntimeSelectionReceipt
		if err := json.Unmarshal(input.Baseline.RuntimeSelectionReceipt, &receipt); err != nil {
			t.Fatal(err)
		}
		receipt.Identity.ArtifactSHA256 = hashForTest("different-artifact")
		body, err := json.Marshal(receipt)
		if err != nil {
			t.Fatal(err)
		}
		input.Baseline.RuntimeSelectionReceipt = body
		input.Baseline.RuntimeSelectionReceiptSHA256 = digestForTest(body)
		if _, err := CompareCodeEvalPair(input); err == nil {
			t.Fatal("expected runtime receipt with another artifact to be rejected")
		}
	})
	t.Run("context mismatch", func(t *testing.T) {
		input := validCodeEvalPairInput()
		var receipt CodeEvalRuntimeSelectionReceipt
		if err := json.Unmarshal(input.Candidate.RuntimeSelectionReceipt, &receipt); err != nil {
			t.Fatal(err)
		}
		receipt.Identity.ContextTokens = 8192
		body, err := json.Marshal(receipt)
		if err != nil {
			t.Fatal(err)
		}
		input.Candidate.RuntimeSelectionReceipt = body
		input.Candidate.RuntimeSelectionReceiptSHA256 = digestForTest(body)
		if _, err := CompareCodeEvalPair(input); err == nil {
			t.Fatal("expected paired runtime context mismatch to be rejected")
		}
	})
}

func outcomeForTest(caseID string, passed bool) CodeEvalOutcome {
	status := "failed"
	if passed {
		status = "succeeded"
	}
	return CodeEvalOutcome{
		CaseID: caseID, Status: status, Passed: passed, LatencyMillis: 250, LatencyKnown: true,
		InterventionCountKnown: true, ValidationReceiptHash: hashForTest("validation-" + caseID),
	}
}

func selectionReceiptForTest(runtime, model, artifact, binary string) (json.RawMessage, string) {
	identity := &CodeEvalRuntimeIdentity{
		RuntimeID: runtime + "-server", RuntimeVersion: "1.2.3", RuntimeCommit: "commit-123",
		RuntimeSHA256: binary, Model: model, ArtifactSHA256: artifact,
		ProcessIncarnation: "process-epoch-123", Endpoint: "http://127.0.0.1:19080",
		Placement: "cpu", Slots: 1, ContextTokens: 4096, Ready: true,
	}
	receipt := CodeEvalRuntimeSelectionReceipt{
		Status: "ready", Role: CodeEvalRole, Runtime: runtime, Model: model,
		SelectedModel: runtime + "/" + model, ReservationID: "reservation-123",
		ReservationExpiresAt: time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano),
		CapacityClaimID:      "claim-123", CapacityLeaseExpiresAt: time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano),
		RequestedBytes: 1024, AdmissionBytes: 2048, Identity: identity,
	}
	body, _ := json.Marshal(receipt)
	return body, digestForTest(body)
}

func digestForTest(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func hashForTest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
