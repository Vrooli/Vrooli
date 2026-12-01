package validationbroker

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"strings"

	"connectrpc.com/connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/proto"
)

var (
	candidateEvidenceHash     = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
	candidateEvidenceScenario = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	candidateEvidenceKind     = regexp.MustCompile(`^[a-z0-9_]+$`)
)

func validateCandidateEvidenceReference(candidate *validationv1.CandidateEvidenceReference, scenario string) error {
	if candidate == nil {
		return nil
	}
	scenario = strings.TrimSpace(scenario)
	candidateID := strings.TrimSpace(candidate.GetCandidateId())
	relativePath := strings.TrimSpace(candidate.GetRelativePath())
	cleanPath := path.Clean(relativePath)
	idPrefix := "code-facts:invariant-candidate:" + scenario + ":"
	if candidateID == "" || len(candidateID) > 512 || !candidateEvidenceScenario.MatchString(scenario) || candidate.GetScenario() != scenario ||
		!strings.HasPrefix(candidateID, idPrefix) || !strings.HasSuffix(candidateID, ":"+relativePath) ||
		relativePath == "" || relativePath != cleanPath || cleanPath == "." || path.IsAbs(cleanPath) || cleanPath == ".." || strings.HasPrefix(cleanPath, "../") || strings.Contains(relativePath, `\`) ||
		candidate.GetSourceLine() == 0 || !candidateEvidenceHash.MatchString(candidate.GetSourceFileSha256()) {
		return fmt.Errorf("candidate evidence requires an exact Code Facts candidate ID, scenario, relative path, line, and SHA-256")
	}
	kind := strings.TrimSuffix(strings.TrimPrefix(candidateID, idPrefix), ":"+relativePath)
	if !candidateEvidenceKind.MatchString(kind) {
		return fmt.Errorf("candidate evidence ID does not encode one supported candidate kind")
	}
	return nil
}

func validateCandidateEvidenceIdentity(candidate *validationv1.CandidateEvidenceReference, identity *validationv1.SourceIdentity) error {
	if candidate == nil {
		return nil
	}
	if err := validateCandidateEvidenceReference(candidate, candidate.GetScenario()); err != nil {
		return err
	}
	var candidateRoot *validationv1.ContentRootIdentity
	for _, root := range identity.GetRoots() {
		if root.GetName() == "candidate" {
			if candidateRoot != nil {
				return fmt.Errorf("candidate source identity root is ambiguous")
			}
			candidateRoot = root
		}
	}
	if candidateRoot == nil {
		return fmt.Errorf("candidate source identity root is unavailable")
	}
	wantDigest := "sha256:" + strings.ToLower(candidate.GetSourceFileSha256())
	matches := 0
	for _, file := range candidateRoot.GetFiles() {
		if file.GetPath() == candidate.GetRelativePath() && strings.EqualFold(file.GetDigest(), wantDigest) {
			matches++
		}
	}
	if matches != 1 {
		return fmt.Errorf("candidate source observation does not match exactly one file in the candidate identity")
	}
	return nil
}

func sameCandidateEvidence(a, b *validationv1.CandidateEvidenceReference) bool {
	return a != nil && b != nil && a.GetCandidateId() == b.GetCandidateId() && a.GetScenario() == b.GetScenario() &&
		a.GetRelativePath() == b.GetRelativePath() && a.GetSourceLine() == b.GetSourceLine() &&
		strings.EqualFold(a.GetSourceFileSha256(), b.GetSourceFileSha256())
}

func candidateReceiptMatch(receipt *validationv1.ValidationReceipt, intent *validationv1.ValidationIntent, requested *validationv1.CandidateEvidenceReference) (validationv1.CandidateReceiptMatchStatus, string) {
	unknown := validationv1.CandidateReceiptMatchStatus_CANDIDATE_RECEIPT_MATCH_STATUS_UNKNOWN
	if receipt == nil || intent == nil || requested == nil {
		return unknown, "durable receipt or candidate identity is unavailable"
	}
	if !sameCandidateEvidence(receipt.GetCandidateEvidence(), requested) || !sameCandidateEvidence(intent.GetCandidateEvidence(), requested) {
		return unknown, "receipt has no exact candidate-to-intent identity link"
	}
	if err := validateIntentCandidateEvidence(intent); err != nil {
		return unknown, "durable intent candidate scope is not verifiable: " + err.Error()
	}
	if receipt.GetState() != validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED {
		return unknown, "receipt is not a successful terminal receipt"
	}
	admitted, observed := receipt.GetAdmittedIdentity(), receipt.GetObservedIdentity()
	if admitted == nil || observed == nil || intent.GetExpectedIdentity() == nil || admitted.GetIdentity() == "" || admitted.GetIdentity() != observed.GetIdentity() || admitted.GetIdentity() != intent.GetExpectedIdentity().GetIdentity() {
		return unknown, "receipt has no matching admitted and observed source identity"
	}
	if err := validateCandidateEvidenceIdentity(requested, observed); err != nil {
		return unknown, err.Error()
	}
	return validationv1.CandidateReceiptMatchStatus_CANDIDATE_RECEIPT_MATCH_STATUS_EXACT_MATCH, "candidate ID, source observation, and successful receipt identity match exactly"
}

// GetCandidateReceiptMatch reads one caller-named durable receipt and never scans a scenario corpus.
func (s *Service) GetCandidateReceiptMatch(ctx context.Context, req *connect.Request[validationv1.GetCandidateReceiptMatchRequest]) (*connect.Response[validationv1.GetCandidateReceiptMatchResponse], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetReceiptId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("receipt_id is required"))
	}
	candidate := req.Msg.GetCandidate()
	if candidate == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("candidate identity is required"))
	}
	if err := validateCandidateEvidenceReference(candidate, candidate.GetScenario()); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	response := &validationv1.GetCandidateReceiptMatchResponse{
		Status:    validationv1.CandidateReceiptMatchStatus_CANDIDATE_RECEIPT_MATCH_STATUS_UNKNOWN,
		ReceiptId: strings.TrimSpace(req.Msg.GetReceiptId()), Candidate: proto.Clone(candidate).(*validationv1.CandidateEvidenceReference),
	}
	receipt, err := s.repo.Get(ctx, response.GetReceiptId())
	if err != nil {
		response.Reason = "durable receipt is unavailable"
		return connect.NewResponse(response), nil
	}
	intent, err := s.repo.GetIntent(ctx, receipt.GetReceiptId())
	if err != nil {
		response.Reason = "durable receipt intent is unavailable"
		return connect.NewResponse(response), nil
	}
	response.Status, response.Reason = candidateReceiptMatch(receipt, intent, candidate)
	return connect.NewResponse(response), nil
}

func validateIntentCandidateEvidence(intent *validationv1.ValidationIntent) error {
	candidate := intent.GetCandidateEvidence()
	if candidate == nil {
		return nil
	}
	if err := validateCandidateEvidenceReference(candidate, candidate.GetScenario()); err != nil {
		return err
	}
	if len(intent.GetTargets()) != 1 || intent.GetTargets()[0].GetKind() != commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_SCENARIO || intent.GetTargets()[0].GetId() != candidate.GetScenario() {
		return fmt.Errorf("candidate evidence requires one exact scenario validation target")
	}
	candidateRootCount := 0
	for _, input := range intent.GetContentInputs() {
		if input.GetName() != "candidate" {
			continue
		}
		candidateRootCount++
		if input.GetRoot() != "scenarios/"+candidate.GetScenario() || input.GetDependency() || input.GetWorkspaceSandboxSeal() != nil {
			return fmt.Errorf("candidate evidence requires the exact candidate scenario content root")
		}
	}
	if candidateRootCount != 1 {
		return fmt.Errorf("candidate evidence requires exactly one candidate scenario content root")
	}
	return validateCandidateEvidenceIdentity(candidate, intent.GetExpectedIdentity())
}

func cloneCandidateEvidence(candidate *validationv1.CandidateEvidenceReference) *validationv1.CandidateEvidenceReference {
	if candidate == nil {
		return nil
	}
	return proto.Clone(candidate).(*validationv1.CandidateEvidenceReference)
}
