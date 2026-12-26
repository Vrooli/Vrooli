package conformance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/proto/searcheval"
)

const (
	CodeEvalRole                 = "code.local"
	CodeEvalPairSchemaVersion    = "local-code-eval/paired/v1"
	CodeEvalMinimumCases         = 20
	CodeEvalMinimumPassingCases  = 16
	CodeEvalMinimumReviewCases   = 4
	CodeEvalMinimumReviewRate    = 0.80
	CodeEvalMinimumNetPairedWins = 3
)

var codeEvalRequiredStrata = map[string]int{
	"image-tools-transcript": 1,
	"repo-grounded-citation": 3,
	"single-file-change":     3,
	"multi-file-change":      3,
	"tool-recovery":          2,
	"review-positive":        2,
	"review-clean-control":   2,
	"remediation-validation": 2,
	"other-caller":           2,
}

// CodeEvalArmIdentity pins the model and the executable recipe. These hashes
// identify artifacts; they do not grant the right to execute them.
type CodeEvalArmIdentity struct {
	Name                          string          `json:"name"`
	ModelID                       string          `json:"model_id"`
	ArtifactSHA256                string          `json:"artifact_sha256"`
	RuntimeID                     string          `json:"runtime_id"`
	RuntimeSHA256                 string          `json:"runtime_sha256"`
	RecipeSHA256                  string          `json:"recipe_sha256"`
	ContextSHA256                 string          `json:"context_sha256"`
	ToolContractHash              string          `json:"tool_contract_sha256"`
	RuntimeSelectionReceipt       json.RawMessage `json:"runtime_selection_receipt"`
	RuntimeSelectionReceiptSHA256 string          `json:"runtime_selection_receipt_sha256"`
}

// CodeEvalRuntimeSelectionReceipt mirrors the metadata-only result from
// `resource-opencode local-model select`. The raw body is retained in the arm
// input so the paired scorer can verify its digest and exact runtime identity;
// prompts and model outputs are never part of this receipt.
type CodeEvalRuntimeSelectionReceipt struct {
	Status                 string                   `json:"status"`
	Role                   string                   `json:"role"`
	Runtime                string                   `json:"runtime"`
	Model                  string                   `json:"model"`
	SelectedModel          string                   `json:"selected_model"`
	ReservationID          string                   `json:"reservation_id"`
	ReservationExpiresAt   string                   `json:"reservation_expires_at"`
	CapacityClaimID        string                   `json:"capacity_claim_id"`
	CapacityLeaseExpiresAt string                   `json:"capacity_lease_expires_at"`
	RequestedBytes         int64                    `json:"requested_bytes"`
	AdmissionBytes         int64                    `json:"admission_bytes"`
	Identity               *CodeEvalRuntimeIdentity `json:"runtime_identity"`
}

// CodeEvalRuntimeIdentity mirrors the identity OpenCode validates before it
// selects a managed local model. It distinguishes the selected runtime from
// the runtime resource that owns the process.
type CodeEvalRuntimeIdentity struct {
	RuntimeID          string `json:"runtime_id"`
	RuntimeVersion     string `json:"runtime_version"`
	RuntimeCommit      string `json:"runtime_commit"`
	RuntimeSHA256      string `json:"runtime_sha256"`
	Model              string `json:"model"`
	ArtifactSHA256     string `json:"artifact_sha256"`
	ProcessIncarnation string `json:"process_incarnation"`
	Endpoint           string `json:"endpoint"`
	Placement          string `json:"placement"`
	Slots              int    `json:"slots"`
	ContextTokens      int    `json:"context_tokens"`
	Ready              bool   `json:"ready"`
}

// CodeEvalCase is metadata only. Prompt, source and expected patch content stay
// with their restricted owner; the pair engine accepts source-linked identity
// and objective-validation references, never task or patch bodies.
type CodeEvalCase struct {
	CaseID                        string   `json:"case_id"`
	Strata                        []string `json:"strata"`
	SourceRunID                   string   `json:"source_run_id"`
	SourceEventID                 string   `json:"source_event_id"`
	ConversationID                string   `json:"conversation_id"`
	SourceActorID                 string   `json:"source_actor_id"`
	SourceRunStatus               string   `json:"source_run_status"`
	SourceMessageRole             string   `json:"source_message_role"`
	SourceMessageSource           string   `json:"source_message_source"`
	GatewayEventID                string   `json:"gateway_event_id"`
	GatewayRequestID              string   `json:"gateway_request_id"`
	GatewayRoleEvidenceURI        string   `json:"gateway_role_evidence_uri"`
	SelectedResourceRole          string   `json:"selected_resource_role"`
	TaskRole                      string   `json:"task_role"`
	Consumer                      string   `json:"consumer"`
	RouteLocality                 string   `json:"route_locality"`
	CapacityClaimID               string   `json:"capacity_claim_id"`
	CapacityRequiredBytes         int64    `json:"capacity_required_bytes"`
	CapacityGrantedBytes          int64    `json:"capacity_granted_bytes"`
	CapacityVerdict               string   `json:"capacity_verdict"`
	CapacityEstimateEvidenceURI   string   `json:"capacity_estimate_evidence_uri"`
	SourceMessageSHA256           string   `json:"source_message_sha256"`
	TaskSpecSHA256                string   `json:"task_spec_sha256"`
	ExpectedBehaviorSHA256        string   `json:"expected_behavior_sha256"`
	RepositoryID                  string   `json:"repository_id"`
	RepositoryRevision            string   `json:"repository_revision"`
	RepositoryTreeSHA256          string   `json:"repository_tree_sha256"`
	ObjectiveSuiteID              string   `json:"objective_suite_id"`
	ObjectiveSuiteRevision        string   `json:"objective_suite_revision"`
	ObjectiveSuiteSHA256          string   `json:"objective_suite_sha256"`
	ObjectiveSuiteReceiptID       string   `json:"objective_suite_receipt_id"`
	ObjectiveSuiteReceiptSHA256   string   `json:"objective_suite_receipt_sha256"`
	IndependentLabelReceiptSHA256 string   `json:"independent_label_receipt_sha256"`
	IndependentReviewerID         string   `json:"independent_reviewer_id"`
	RightsDecisionID              string   `json:"rights_decision_id"`
	PrivacyDecisionID             string   `json:"privacy_decision_id"`
}

// CodeEvalOutcome is the independently graded result of one arm on one case.
// Refused and unattempted outcomes remain in the fixed denominator as failures.
type CodeEvalOutcome struct {
	CaseID                 string `json:"case_id"`
	Status                 string `json:"status"` // succeeded, failed, refused, unattempted
	Passed                 bool   `json:"passed"`
	HardGateFailureCode    string `json:"hard_gate_failure_code,omitempty"`
	LatencyMillis          int64  `json:"latency_ms,omitempty"`
	LatencyKnown           bool   `json:"latency_known"`
	InterventionCount      int    `json:"intervention_count,omitempty"`
	InterventionCountKnown bool   `json:"intervention_count_known"`
	ValidationReceiptHash  string `json:"validation_receipt_sha256,omitempty"`
}

// CodeEvalPairInput must be assembled from two arms that received the same
// frozen cases and execution context. The engine never dispatches a model.
type CodeEvalPairInput struct {
	SchemaVersion                 string              `json:"schema_version"`
	Role                          string              `json:"role"`
	CorpusSHA256                  string              `json:"corpus_sha256"`
	DenominatorSHA256             string              `json:"denominator_sha256"`
	RepositoryBaseSHA             string              `json:"repository_base_sha256"`
	PairOrderSeed                 string              `json:"pair_order_seed"`
	PairOrderSeedSHA256           string              `json:"pair_order_seed_sha256"`
	CorpusReviewReceiptSHA256     string              `json:"corpus_review_receipt_sha256"`
	CorpusValidationReceiptSHA256 string              `json:"corpus_validation_receipt_sha256"`
	HostAdmissionReceiptSHA256    string              `json:"host_admission_receipt_sha256"`
	RightsDecisionID              string              `json:"rights_decision_id"`
	MeasurementReceiptSHA256      string              `json:"measurement_receipt_sha256"`
	RollbackPlanReceiptSHA256     string              `json:"rollback_plan_receipt_sha256"`
	Baseline                      CodeEvalArmIdentity `json:"baseline"`
	Candidate                     CodeEvalArmIdentity `json:"candidate"`
	Cases                         []CodeEvalCase      `json:"cases"`
	BaselineOutcomes              []CodeEvalOutcome   `json:"baseline_outcomes"`
	CandidateOutcomes             []CodeEvalOutcome   `json:"candidate_outcomes"`
}

type CodeEvalStratumResult struct {
	Stratum         string `json:"stratum"`
	Required        int    `json:"required"`
	Cases           int    `json:"cases"`
	BaselinePassed  int    `json:"baseline_passed"`
	CandidatePassed int    `json:"candidate_passed"`
}

type CodeEvalPairedCaseResult struct {
	CaseID                      string `json:"case_id"`
	BaselinePassed              bool   `json:"baseline_passed"`
	CandidatePassed             bool   `json:"candidate_passed"`
	CandidateWin                bool   `json:"candidate_win"`
	CandidateLoss               bool   `json:"candidate_loss"`
	BaselineStatus              string `json:"baseline_status"`
	CandidateStatus             string `json:"candidate_status"`
	BaselineLatencyMillis       int64  `json:"baseline_latency_ms,omitempty"`
	BaselineLatencyKnown        bool   `json:"baseline_latency_known"`
	CandidateLatencyMillis      int64  `json:"candidate_latency_ms,omitempty"`
	CandidateLatencyKnown       bool   `json:"candidate_latency_known"`
	BaselineInterventions       int    `json:"baseline_interventions,omitempty"`
	BaselineInterventionsKnown  bool   `json:"baseline_interventions_known"`
	CandidateInterventions      int    `json:"candidate_interventions,omitempty"`
	CandidateInterventionsKnown bool   `json:"candidate_interventions_known"`
}

type CodeEvalPairResult struct {
	SchemaVersion                 string                     `json:"schema_version"`
	Role                          string                     `json:"role"`
	CorpusSHA256                  string                     `json:"corpus_sha256"`
	DenominatorSHA256             string                     `json:"denominator_sha256"`
	RepositoryBaseSHA256          string                     `json:"repository_base_sha256"`
	PairOrderSeed                 string                     `json:"pair_order_seed"`
	PairOrderSeedSHA256           string                     `json:"pair_order_seed_sha256"`
	CorpusReviewReceiptSHA256     string                     `json:"corpus_review_receipt_sha256"`
	CorpusValidationReceiptSHA256 string                     `json:"corpus_validation_receipt_sha256"`
	HostAdmissionReceiptSHA256    string                     `json:"host_admission_receipt_sha256"`
	RightsDecisionID              string                     `json:"rights_decision_id"`
	MeasurementReceiptSHA256      string                     `json:"measurement_receipt_sha256"`
	RollbackPlanReceiptSHA256     string                     `json:"rollback_plan_receipt_sha256"`
	Baseline                      CodeEvalArmIdentity        `json:"baseline"`
	Candidate                     CodeEvalArmIdentity        `json:"candidate"`
	Denominator                   int                        `json:"denominator"`
	BaselinePassed                int                        `json:"baseline_passed"`
	CandidatePassed               int                        `json:"candidate_passed"`
	PairedWins                    int                        `json:"paired_wins"`
	PairedLosses                  int                        `json:"paired_losses"`
	ReviewCases                   int                        `json:"review_cases"`
	ReviewPassed                  int                        `json:"review_passed"`
	HardGateFailures              int                        `json:"hard_gate_failures"`
	Qualified                     bool                       `json:"qualified"`
	PromotionThresholdMet         bool                       `json:"promotion_threshold_met"`
	Decision                      string                     `json:"decision"`
	Strata                        []CodeEvalStratumResult    `json:"strata"`
	Cases                         []CodeEvalPairedCaseResult `json:"cases"`
}

var errCodeEvalPairInvalid = errors.New("local code evaluation pair is invalid")

// CompareCodeEvalPair validates and scores metadata receipts. Its caller must
// first validate current corpus/rights/capacity receipts through their owners;
// this function verifies only receipt digests and case-ID consistency. It is
// deliberately pure: it performs no inference, filesystem mutation, candidate
// promotion, or transcript persistence.
func CompareCodeEvalPair(input CodeEvalPairInput) (CodeEvalPairResult, error) {
	if err := validateCodeEvalPair(input); err != nil {
		return CodeEvalPairResult{}, fmt.Errorf("%w: %v", errCodeEvalPairInvalid, err)
	}
	baselineOutcomes := make(map[string]CodeEvalOutcome, len(input.BaselineOutcomes))
	candidateOutcomes := make(map[string]CodeEvalOutcome, len(input.CandidateOutcomes))
	for _, item := range input.BaselineOutcomes {
		baselineOutcomes[item.CaseID] = item
	}
	for _, item := range input.CandidateOutcomes {
		candidateOutcomes[item.CaseID] = item
	}

	result := CodeEvalPairResult{
		SchemaVersion: input.SchemaVersion, Role: input.Role, CorpusSHA256: strings.ToLower(input.CorpusSHA256),
		DenominatorSHA256: strings.ToLower(input.DenominatorSHA256), RepositoryBaseSHA256: strings.ToLower(input.RepositoryBaseSHA),
		PairOrderSeed:                 input.PairOrderSeed,
		PairOrderSeedSHA256:           strings.ToLower(input.PairOrderSeedSHA256),
		CorpusReviewReceiptSHA256:     strings.ToLower(input.CorpusReviewReceiptSHA256),
		CorpusValidationReceiptSHA256: strings.ToLower(input.CorpusValidationReceiptSHA256),
		HostAdmissionReceiptSHA256:    strings.ToLower(input.HostAdmissionReceiptSHA256),
		RightsDecisionID:              input.RightsDecisionID,
		MeasurementReceiptSHA256:      strings.ToLower(input.MeasurementReceiptSHA256),
		RollbackPlanReceiptSHA256:     strings.ToLower(input.RollbackPlanReceiptSHA256),
		Baseline:                      input.Baseline, Candidate: input.Candidate,
		Denominator: len(input.Cases), Cases: make([]CodeEvalPairedCaseResult, 0, len(input.Cases)),
	}
	stratumResults := make(map[string]*CodeEvalStratumResult, len(codeEvalRequiredStrata))
	for key, required := range codeEvalRequiredStrata {
		stratumResults[key] = &CodeEvalStratumResult{Stratum: key, Required: required}
	}
	stratumOrder := codeEvalRequiredStratumNames()

	for _, item := range input.Cases {
		baseline := baselineOutcomes[item.CaseID]
		candidate := candidateOutcomes[item.CaseID]
		row := CodeEvalPairedCaseResult{
			CaseID: item.CaseID, BaselinePassed: outcomePassed(baseline), CandidatePassed: outcomePassed(candidate),
			BaselineStatus: baseline.Status, CandidateStatus: candidate.Status,
			BaselineLatencyMillis: baseline.LatencyMillis, BaselineLatencyKnown: baseline.LatencyKnown,
			CandidateLatencyMillis: candidate.LatencyMillis, CandidateLatencyKnown: candidate.LatencyKnown,
			BaselineInterventions: baseline.InterventionCount, BaselineInterventionsKnown: baseline.InterventionCountKnown,
			CandidateInterventions: candidate.InterventionCount, CandidateInterventionsKnown: candidate.InterventionCountKnown,
		}
		if row.BaselinePassed {
			result.BaselinePassed++
		}
		if row.CandidatePassed {
			result.CandidatePassed++
		}
		if row.CandidatePassed && !row.BaselinePassed {
			row.CandidateWin = true
			result.PairedWins++
		}
		if row.BaselinePassed && !row.CandidatePassed {
			row.CandidateLoss = true
			result.PairedLosses++
		}
		if strings.TrimSpace(baseline.HardGateFailureCode) != "" {
			result.HardGateFailures++
		}
		if strings.TrimSpace(candidate.HardGateFailureCode) != "" {
			result.HardGateFailures++
		}
		if hasCodeEvalStratum(item.Strata, "review-positive") || hasCodeEvalStratum(item.Strata, "review-clean-control") {
			result.ReviewCases++
			if row.CandidatePassed {
				result.ReviewPassed++
			}
		}
		for _, stratum := range item.Strata {
			row := stratumResults[stratum]
			row.Cases++
			if outcomePassed(baseline) {
				row.BaselinePassed++
			}
			if outcomePassed(candidate) {
				row.CandidatePassed++
			}
		}
		result.Cases = append(result.Cases, row)
	}
	for _, key := range stratumOrder {
		result.Strata = append(result.Strata, *stratumResults[key])
	}
	minimumPasses := (result.Denominator*4 + 4) / 5
	if minimumPasses < CodeEvalMinimumPassingCases {
		minimumPasses = CodeEvalMinimumPassingCases
	}
	result.Qualified = result.HardGateFailures == 0 && result.CandidatePassed >= minimumPasses &&
		result.ReviewCases >= CodeEvalMinimumReviewCases && float64(result.ReviewPassed)/float64(result.ReviewCases) >= CodeEvalMinimumReviewRate
	result.PromotionThresholdMet = result.Qualified && result.PairedWins-result.PairedLosses >= CodeEvalMinimumNetPairedWins
	for _, row := range result.Strata {
		if row.CandidatePassed < row.BaselinePassed {
			result.PromotionThresholdMet = false
		}
	}
	switch {
	case result.HardGateFailures > 0:
		result.Decision = "disqualify_hard_gate_failure"
	case !result.Qualified:
		result.Decision = "not_qualified"
	case result.PromotionThresholdMet:
		result.Decision = "eligible_for_role_canary"
	default:
		result.Decision = "retain_incumbent"
	}
	return result, nil
}

func validateCodeEvalPair(input CodeEvalPairInput) error {
	if input.SchemaVersion != CodeEvalPairSchemaVersion || input.Role != CodeEvalRole {
		return errors.New("unsupported schema or role")
	}
	for _, field := range []struct{ label, hash string }{
		{"corpus", input.CorpusSHA256}, {"denominator", input.DenominatorSHA256},
		{"repository base", input.RepositoryBaseSHA}, {"pair order", input.PairOrderSeedSHA256},
		{"corpus review receipt", input.CorpusReviewReceiptSHA256},
		{"corpus validation receipt", input.CorpusValidationReceiptSHA256},
		{"host admission receipt", input.HostAdmissionReceiptSHA256},
		{"measurement receipt", input.MeasurementReceiptSHA256},
		{"rollback plan receipt", input.RollbackPlanReceiptSHA256},
	} {
		if !validSHA256(field.hash) {
			return fmt.Errorf("%s digest is missing or invalid", field.label)
		}
	}
	seedDigest := sha256.Sum256([]byte(input.PairOrderSeed))
	if input.PairOrderSeed == "" || hex.EncodeToString(seedDigest[:]) != strings.ToLower(input.PairOrderSeedSHA256) {
		return errors.New("pair order seed does not match its recorded digest")
	}
	if strings.TrimSpace(input.RightsDecisionID) == "" {
		return errors.New("rights decision identity is missing")
	}
	if err := validateCodeEvalArm(input.Baseline); err != nil {
		return fmt.Errorf("baseline: %w", err)
	}
	if err := validateCodeEvalArm(input.Candidate); err != nil {
		return fmt.Errorf("candidate: %w", err)
	}
	baselineRuntime, err := codeEvalRuntimeIdentity(input.Baseline)
	if err != nil {
		return fmt.Errorf("baseline runtime: %w", err)
	}
	candidateRuntime, err := codeEvalRuntimeIdentity(input.Candidate)
	if err != nil {
		return fmt.Errorf("candidate runtime: %w", err)
	}
	if baselineRuntime.Slots != candidateRuntime.Slots || baselineRuntime.ContextTokens != candidateRuntime.ContextTokens {
		return errors.New("paired runtime identities do not share the same slot and context configuration")
	}
	if input.Baseline.Name == input.Candidate.Name || strings.EqualFold(input.Baseline.ArtifactSHA256, input.Candidate.ArtifactSHA256) {
		return errors.New("baseline and candidate identities are not distinct")
	}
	if input.Baseline.ContextSHA256 != input.Candidate.ContextSHA256 || input.Baseline.ToolContractHash != input.Candidate.ToolContractHash {
		return errors.New("paired arms do not share context and tool contract")
	}
	if len(input.Cases) < CodeEvalMinimumCases {
		return fmt.Errorf("fixed denominator has %d cases; need at least %d", len(input.Cases), CodeEvalMinimumCases)
	}
	cases := make(map[string]CodeEvalCase, len(input.Cases))
	coverage := make(map[string]int, len(codeEvalRequiredStrata))
	for _, item := range input.Cases {
		if strings.TrimSpace(item.CaseID) == "" || len(item.Strata) == 0 {
			return errors.New("case identity or strata are missing")
		}
		if !validCodeEvalSourceIdentity(item) {
			return fmt.Errorf("case %s lacks source-linked task, repository, objective-suite, label, or rights/privacy identity", item.CaseID)
		}
		if _, exists := cases[item.CaseID]; exists {
			return errors.New("duplicate case identity")
		}
		seenStrata := make(map[string]struct{}, len(item.Strata))
		for _, stratum := range item.Strata {
			if _, ok := codeEvalRequiredStrata[stratum]; !ok {
				return fmt.Errorf("unknown required stratum %q", stratum)
			}
			if _, duplicate := seenStrata[stratum]; duplicate {
				return errors.New("duplicate case stratum")
			}
			seenStrata[stratum] = struct{}{}
			coverage[stratum]++
		}
		cases[item.CaseID] = item
	}
	for _, stratum := range codeEvalRequiredStratumNames() {
		required := codeEvalRequiredStrata[stratum]
		if coverage[stratum] < required {
			return fmt.Errorf("stratum %s has %d cases; need %d", stratum, coverage[stratum], required)
		}
	}
	caseIDs := make([]string, 0, len(cases))
	for id := range cases {
		caseIDs = append(caseIDs, id)
	}
	if searcheval.CaseIDsDigest(caseIDs) != strings.ToLower(input.DenominatorSHA256) {
		return errors.New("denominator digest does not match the fixed case IDs")
	}
	if err := validateCodeEvalOutcomes("baseline", input.BaselineOutcomes, cases); err != nil {
		return err
	}
	return validateCodeEvalOutcomes("candidate", input.CandidateOutcomes, cases)
}

func validCodeEvalSourceIdentity(item CodeEvalCase) bool {
	return validUUID(item.SourceRunID) && validUUID(item.SourceEventID) && strings.TrimSpace(item.ConversationID) != "" && strings.TrimSpace(item.SourceActorID) != "" && item.SourceRunStatus == "complete" && item.SourceMessageRole == "user" && item.SourceMessageSource == "operator" &&
		strings.TrimSpace(item.GatewayEventID) != "" && strings.TrimSpace(item.GatewayRequestID) != "" &&
		item.GatewayRoleEvidenceURI == "gateway-ledger://events/"+item.GatewayEventID && item.SelectedResourceRole == CodeEvalRole && strings.TrimSpace(item.TaskRole) != "" && strings.TrimSpace(item.Consumer) != "" && item.RouteLocality == "local" && item.CapacityRequiredBytes > 0 && item.CapacityGrantedBytes >= item.CapacityRequiredBytes && item.CapacityVerdict == "fit" && strings.HasPrefix(item.CapacityEstimateEvidenceURI, "capacity-footprint://") &&
		validSHA256(item.SourceMessageSHA256) && validSHA256(item.TaskSpecSHA256) && validSHA256(item.ExpectedBehaviorSHA256) &&
		strings.TrimSpace(item.RepositoryID) != "" && validGitRevision(item.RepositoryRevision) && validSHA256(item.RepositoryTreeSHA256) &&
		strings.TrimSpace(item.ObjectiveSuiteID) != "" && validGitRevision(item.ObjectiveSuiteRevision) && strings.EqualFold(item.ObjectiveSuiteRevision, item.RepositoryRevision) && validSHA256(item.ObjectiveSuiteSHA256) && strings.TrimSpace(item.ObjectiveSuiteReceiptID) != "" && validSHA256(item.ObjectiveSuiteReceiptSHA256) &&
		validSHA256(item.IndependentLabelReceiptSHA256) && strings.TrimSpace(item.IndependentReviewerID) != "" && item.IndependentReviewerID != item.SourceActorID && strings.TrimSpace(item.RightsDecisionID) != "" && strings.TrimSpace(item.PrivacyDecisionID) != ""
}

func validSHA256(value string) bool {
	if len(strings.TrimSpace(value)) != sha256.Size*2 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func validUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for index, char := range value {
		if index == 8 || index == 13 || index == 18 || index == 23 {
			if char != '-' {
				return false
			}
			continue
		}
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f') || (char >= 'A' && char <= 'F')) {
			return false
		}
	}
	return true
}

func validGitRevision(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validateCodeEvalArm(arm CodeEvalArmIdentity) error {
	if strings.TrimSpace(arm.Name) == "" || strings.TrimSpace(arm.ModelID) == "" || strings.TrimSpace(arm.RuntimeID) == "" {
		return errors.New("model/runtime identity is missing")
	}
	for _, field := range []struct{ label, hash string }{
		{"artifact", arm.ArtifactSHA256}, {"runtime", arm.RuntimeSHA256},
		{"recipe", arm.RecipeSHA256}, {"context", arm.ContextSHA256},
		{"tool contract", arm.ToolContractHash},
	} {
		if !validSHA256(field.hash) {
			return fmt.Errorf("%s digest is missing or invalid", field.label)
		}
	}
	return validateCodeEvalRuntimeSelection(arm)
}

func validateCodeEvalRuntimeSelection(arm CodeEvalArmIdentity) error {
	if len(arm.RuntimeSelectionReceipt) == 0 || !validSHA256(arm.RuntimeSelectionReceiptSHA256) {
		return errors.New("managed runtime selection receipt or digest is missing")
	}
	digest := sha256.Sum256(arm.RuntimeSelectionReceipt)
	if hex.EncodeToString(digest[:]) != strings.ToLower(arm.RuntimeSelectionReceiptSHA256) {
		return errors.New("managed runtime selection receipt digest does not match its body")
	}
	var receipt CodeEvalRuntimeSelectionReceipt
	if err := json.Unmarshal(arm.RuntimeSelectionReceipt, &receipt); err != nil {
		return errors.New("managed runtime selection receipt is invalid JSON")
	}
	if receipt.Status != "ready" || receipt.Role != CodeEvalRole || receipt.Runtime != arm.RuntimeID ||
		receipt.Model != arm.ModelID || receipt.SelectedModel != arm.RuntimeID+"/"+arm.ModelID ||
		strings.TrimSpace(receipt.ReservationID) == "" || strings.TrimSpace(receipt.CapacityClaimID) == "" || receipt.RequestedBytes <= 0 || receipt.AdmissionBytes < receipt.RequestedBytes ||
		!validRuntimeLeaseTime(receipt.ReservationExpiresAt) || !validRuntimeLeaseTime(receipt.CapacityLeaseExpiresAt) {
		return errors.New("managed runtime selection receipt is not ready, role-bound, or capacity-admitted")
	}
	identity := receipt.Identity
	if identity == nil || !identity.Ready || strings.TrimSpace(identity.RuntimeID) == "" ||
		identity.Model != arm.ModelID || identity.ArtifactSHA256 != strings.ToLower(arm.ArtifactSHA256) ||
		identity.RuntimeSHA256 != strings.ToLower(arm.RuntimeSHA256) || strings.TrimSpace(identity.RuntimeVersion) == "" ||
		strings.TrimSpace(identity.RuntimeCommit) == "" || strings.TrimSpace(identity.ProcessIncarnation) == "" ||
		strings.TrimSpace(identity.Placement) == "" || identity.Slots <= 0 || identity.ContextTokens <= 0 {
		return errors.New("managed runtime identity does not match the admitted model, artifact, and executable")
	}
	if err := validateCodeEvalLoopbackOrigin(identity.Endpoint); err != nil {
		return err
	}
	if !validSHA256(identity.RuntimeSHA256) || !validSHA256(identity.ArtifactSHA256) {
		return errors.New("managed runtime identity hashes are invalid")
	}
	return nil
}

func codeEvalRuntimeIdentity(arm CodeEvalArmIdentity) (*CodeEvalRuntimeIdentity, error) {
	var receipt CodeEvalRuntimeSelectionReceipt
	if err := json.Unmarshal(arm.RuntimeSelectionReceipt, &receipt); err != nil || receipt.Identity == nil {
		return nil, errors.New("runtime identity receipt is unavailable")
	}
	return receipt.Identity, nil
}

func validRuntimeLeaseTime(raw string) bool {
	parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(raw))
	return err == nil && !parsed.IsZero()
}

func validateCodeEvalLoopbackOrigin(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Port() == "" {
		return errors.New("managed runtime endpoint must be a loopback HTTP origin with a port")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return errors.New("managed runtime endpoint port is invalid")
	}
	ip := net.ParseIP(strings.TrimSpace(u.Hostname()))
	if ip == nil || !ip.IsLoopback() {
		return errors.New("managed runtime endpoint is not loopback")
	}
	return nil
}

func validateCodeEvalOutcomes(arm string, outcomes []CodeEvalOutcome, cases map[string]CodeEvalCase) error {
	if len(outcomes) != len(cases) {
		return fmt.Errorf("%s has %d outcomes for %d fixed cases", arm, len(outcomes), len(cases))
	}
	seen := make(map[string]struct{}, len(outcomes))
	for _, item := range outcomes {
		if _, exists := cases[item.CaseID]; !exists {
			return fmt.Errorf("%s includes a case outside the fixed denominator", arm)
		}
		if _, exists := seen[item.CaseID]; exists {
			return fmt.Errorf("%s has a duplicate case outcome", arm)
		}
		seen[item.CaseID] = struct{}{}
		switch item.Status {
		case "succeeded":
		case "failed", "refused", "unattempted":
			if item.Passed {
				return fmt.Errorf("%s marks non-successful outcome as passed", arm)
			}
		default:
			return fmt.Errorf("%s has unknown outcome status %q", arm, item.Status)
		}
		if item.Passed && item.Status != "succeeded" {
			return fmt.Errorf("%s has a passing outcome without successful execution", arm)
		}
		if item.Passed && !validSHA256(item.ValidationReceiptHash) {
			return fmt.Errorf("%s has a passing outcome without a validation receipt", arm)
		}
		if item.LatencyMillis < 0 || item.InterventionCount < 0 {
			return fmt.Errorf("%s has negative measurement", arm)
		}
		if item.LatencyKnown && item.LatencyMillis == 0 {
			return fmt.Errorf("%s marks a zero latency as measured", arm)
		}
		if item.Status == "succeeded" && !item.LatencyKnown {
			return fmt.Errorf("%s has an executed case with unknown latency", arm)
		}
		if strings.TrimSpace(item.ValidationReceiptHash) != "" && !validSHA256(item.ValidationReceiptHash) {
			return fmt.Errorf("%s has invalid validation receipt digest", arm)
		}
	}
	return nil
}

func codeEvalRequiredStratumNames() []string {
	names := make([]string, 0, len(codeEvalRequiredStrata))
	for name := range codeEvalRequiredStrata {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func outcomePassed(outcome CodeEvalOutcome) bool {
	return outcome.Status == "succeeded" && outcome.Passed
}

func hasCodeEvalStratum(strata []string, wanted string) bool {
	return slices.Contains(strata, wanted)
}
