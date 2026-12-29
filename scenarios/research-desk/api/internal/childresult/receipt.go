package childresult

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/google/uuid"
	apiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

const (
	StateVerified  = "verified"
	StateUnknown   = "unknown"
	StateInvalid   = "invalid"
	StateAmbiguous = "ambiguous"
	StateAvailable = "available"
	StateFailed    = "failed"
)

// Receipt is a read-only evidence projection. ReportValid means only that the
// structured report has the right envelope and exact assignment identity.
// Gate evidence and overall conformance remain unknown unless separately
// checked by their owner.
type Receipt struct {
	CommissionID           string
	ChildRunID             string
	ParentRunID            string
	ContractID             string
	ContractRevisionSHA256 string
	ObservedAt             string
	LineageState           string
	BindingState           string
	ResultState            string
	ReportValid            *bool
	ReportSchema           string
	ArtifactEvidenceState  string
	GateEvidenceState      string
	ConformanceState       string
	SubmittedPairs         []GateTarget
	SubmittedDimensions    []DimensionArtifactRef
	SubmittedArtifacts     []ArtifactRef
	SubmittedGateReceipts  []GateReceiptRef
	ArtifactVerifications  []ArtifactIntegrityVerification
	DimensionVerifications []DimensionEvidenceVerification
	GateReceiptChecks      []GateReceiptVerification
	Reasons                []string
	contractBytes          []byte
}

// DimensionEvidenceVerification separates owner application from target
// outcome. A verified failed landing is valid evidence that the target did not
// conform; it is not an invalid artifact or a failed gate receipt.
type DimensionEvidenceVerification struct {
	DimensionID   string `json:"dimension_id"`
	Ref           string `json:"ref"`
	SHA256        string `json:"sha256"`
	State         string `json:"state"`
	Reason        string `json:"reason,omitempty"`
	LandingResult string `json:"landing_result,omitempty"`
}

// ArtifactIntegrityVerification is Agent Manager's exact-run check of a
// submitted artifact reference and its current stored bytes. Verified means
// only that the artifact belongs to this child run and matches the submitted
// digest; dimension semantics remain separate.
type ArtifactIntegrityVerification struct {
	Ref          string `json:"ref"`
	SHA256       string `json:"sha256"`
	State        string `json:"state"`
	Reason       string `json:"reason,omitempty"`
	ActualSHA256 string `json:"actual_sha256,omitempty"`
	ContentSize  int64  `json:"content_size,omitempty"`
}

// GateReceiptVerification is the Research Model owner's result for one exact
// child-submitted receipt reference. A verified fail is evidence of a failed
// gate, not invalid evidence.
type GateReceiptVerification struct {
	CheckID                string `json:"check"`
	Target                 string `json:"target"`
	Ref                    string `json:"ref"`
	SHA256                 string `json:"sha256"`
	State                  string `json:"state"`
	Reason                 string `json:"reason,omitempty"`
	Result                 string `json:"result,omitempty"`
	Value                  *int   `json:"value,omitempty"`
	MeasuredAt             string `json:"measured_at,omitempty"`
	ContractRevisionSHA256 string `json:"contract_revision_sha256,omitempty"`
}

// ApplyGateReceiptVerifications retains a per-reference state and promotes
// aggregate gate evidence only when every declared pair has one verified
// receipt. Required-result artifacts remain unverified, so conformance stays
// unknown regardless of this aggregate gate result.
func ApplyGateReceiptVerifications(receipt Receipt, checks []GateReceiptVerification) Receipt {
	receipt.GateReceiptChecks = append([]GateReceiptVerification(nil), checks...)
	receipt.GateEvidenceState = StateUnknown
	receipt.ConformanceState = StateUnknown
	byReference := make(map[GateReceiptRef][]GateReceiptVerification, len(checks))
	for _, check := range checks {
		if check.State == StateInvalid {
			receipt.GateEvidenceState = StateInvalid
		}
		ref := GateReceiptRef{CheckID: check.CheckID, Target: check.Target, Ref: check.Ref, SHA256: check.SHA256}
		byReference[ref] = append(byReference[ref], check)
	}
	// ParseReport guarantees at most one submitted receipt per declared pair.
	verified := make(map[GateTarget]bool)
	for _, ref := range receipt.SubmittedGateReceipts {
		pair := GateTarget{CheckID: ref.CheckID, Target: ref.Target}
		rows := byReference[ref]
		switch {
		case len(rows) != 1 || rows[0].State != StateVerified:
			receipt.addGateReason("gate_receipt_unverified", pair)
		case rows[0].Result == "fail":
			receipt.addGateReason("gate_verified_failed", pair)
			verified[pair] = true
		case rows[0].Result == "pass":
			verified[pair] = true
		default:
			receipt.addGateReason("gate_result_unknown", pair)
		}
	}
	if receipt.GateEvidenceState == StateInvalid || len(receipt.SubmittedPairs) == 0 ||
		len(verified) != len(receipt.SubmittedPairs) || len(checks) != len(receipt.SubmittedGateReceipts) {
		return receipt
	}
	for _, pair := range receipt.SubmittedPairs {
		if !verified[pair] {
			return receipt
		}
	}
	receipt.GateEvidenceState = StateVerified
	return receipt
}

// The partition may be a valid subset. Expose gaps in frozen contract order
// without changing partition validity or inventing submitted references.
func (r *Receipt) recordGateCoverage(contract *contractSnapshot) {
	declared := make(map[GateTarget]bool)
	for _, pair := range r.SubmittedPairs {
		declared[pair] = true
	}
	referenced := make(map[GateTarget]bool)
	for _, ref := range r.SubmittedGateReceipts {
		referenced[GateTarget{CheckID: ref.CheckID, Target: ref.Target}] = true
	}
	for _, check := range contract.QualityGates.Checks {
		for _, target := range check.Targets {
			pair := GateTarget{CheckID: check.ID, Target: target}
			switch {
			case !declared[pair]:
				r.addGateReason("planned_gate_not_in_partition", pair)
			case !referenced[pair]:
				r.addGateReason("gate_receipt_missing", pair)
			}
		}
	}
}

func (r *Receipt) addGateReason(code string, pair GateTarget) {
	r.Reasons = append(r.Reasons, fmt.Sprintf("%s check_id=%q target=%q", code, pair.CheckID, pair.Target))
}

// ApplyArtifactIntegrityVerifications retains per-reference owner results and
// aggregates only complete, unambiguous coverage. It never promotes required-
// result conformance.
func ApplyArtifactIntegrityVerifications(receipt Receipt, checks []ArtifactIntegrityVerification) Receipt {
	receipt.ArtifactVerifications = append([]ArtifactIntegrityVerification(nil), checks...)
	receipt.ArtifactEvidenceState = StateUnknown
	receipt.ConformanceState = StateUnknown
	if len(receipt.SubmittedArtifacts) == 0 || len(checks) != len(receipt.SubmittedArtifacts) {
		return receipt
	}
	byReference := make(map[ArtifactRef]int, len(checks))
	for _, check := range checks {
		byReference[ArtifactRef{Ref: check.Ref, SHA256: check.SHA256}]++
	}
	allVerified := true
	invalid := false
	for _, submitted := range receipt.SubmittedArtifacts {
		key := ArtifactRef{Ref: submitted.Ref, SHA256: submitted.SHA256}
		if byReference[key] != 1 {
			return receipt
		}
		var state string
		for _, check := range checks {
			if check.Ref == key.Ref && check.SHA256 == key.SHA256 {
				state = check.State
				break
			}
		}
		switch state {
		case StateVerified:
		case StateInvalid:
			invalid = true
		default:
			allVerified = false
		}
	}
	if invalid {
		receipt.ArtifactEvidenceState = StateInvalid
	} else if allVerified {
		receipt.ArtifactEvidenceState = StateVerified
	}
	return receipt
}

// ApplyDimensionEvidenceVerifications promotes required-result conformance
// only when every frozen dimension has a supported owner result and passes.
func ApplyDimensionEvidenceVerifications(receipt Receipt, checks []DimensionEvidenceVerification) Receipt {
	receipt.DimensionVerifications = append([]DimensionEvidenceVerification(nil), checks...)
	receipt.ConformanceState = StateUnknown
	if len(receipt.contractBytes) == 0 || len(receipt.SubmittedDimensions) == 0 {
		return receipt
	}
	snapshotDigest := sha256.Sum256(receipt.contractBytes)
	contract, err := ParseContract(receipt.contractBytes, hex.EncodeToString(snapshotDigest[:]))
	if err != nil || contract.RequiredResult.State != "known" || len(contract.RequiredResult.Dimensions) != len(receipt.SubmittedDimensions) || len(checks) != len(contract.RequiredResult.Dimensions) {
		return receipt
	}
	byDimension := make(map[string]int, len(checks))
	submitted := make(map[string]DimensionArtifactRef, len(receipt.SubmittedDimensions))
	for _, dimension := range receipt.SubmittedDimensions {
		submitted[dimension.DimensionID] = dimension
	}
	for _, check := range checks {
		byDimension[check.DimensionID]++
	}
	state := StateVerified
	for _, required := range contract.RequiredResult.Dimensions {
		if required.EvidenceRule == nil || byDimension[required.ID] != 1 {
			if state != StateInvalid && state != StateFailed {
				state = StateUnknown
			}
			continue
		}
		var result *DimensionEvidenceVerification
		for index := range checks {
			if checks[index].DimensionID == required.ID {
				result = &checks[index]
				break
			}
		}
		if result == nil || result.Ref != submitted[required.ID].Ref || result.SHA256 != submitted[required.ID].SHA256 {
			if state != StateInvalid && state != StateFailed {
				state = StateUnknown
			}
			continue
		}
		switch {
		case result.State == StateInvalid:
			state = StateInvalid
		case result.State != StateVerified:
			if state != StateInvalid && state != StateFailed {
				state = StateUnknown
			}
		case result.LandingResult == "failed":
			if state != StateInvalid {
				state = StateFailed
			}
		case result.LandingResult != "passed":
			if state != StateInvalid && state != StateFailed {
				state = StateUnknown
			}
		}
	}
	receipt.ConformanceState = state
	return receipt
}

// ContractSnapshot returns a copy of the exact declaration bytes verified by
// InspectBinding, for the canonical Research Model owner adapter.
func (receipt Receipt) ContractSnapshot() []byte {
	return append([]byte(nil), receipt.contractBytes...)
}

// InspectBinding proves a unique child/direct-parent relation in a complete
// commission tree and compares the child's immutable binding to exactly one
// declaration on that parent by parent ID, ID, digest and exact bytes. The
// caller must first prove the tree root is the commission's exact retained
// Agent Manager root; tree-local membership alone is not commission identity.
func InspectBinding(commissionID string, tree *apiv1.RunTree, childRunID, contractID string) Receipt {
	receipt := Receipt{
		CommissionID: commissionID, ChildRunID: childRunID, ContractID: contractID,
		LineageState: StateUnknown, BindingState: StateUnknown, ResultState: StateUnknown,
		ArtifactEvidenceState: StateUnknown, GateEvidenceState: StateUnknown, ConformanceState: StateUnknown,
	}
	if _, err := uuid.Parse(childRunID); err != nil || strings.ToLower(childRunID) != childRunID || strings.TrimSpace(contractID) == "" {
		receipt.Reasons = append(receipt.Reasons, "child_run_or_contract_selector_invalid")
		return receipt
	}
	if tree == nil || tree.GetRoot() == nil || tree.GetTruncated() {
		receipt.Reasons = append(receipt.Reasons, "complete_commission_tree_unavailable")
		return receipt
	}
	counts := map[string]int{}
	nodes := map[string][]*apiv1.RunTreeNode{}
	malformed := false
	var visit func(*apiv1.RunTreeNode, string, bool)
	visit = func(node *apiv1.RunTreeNode, expectedParent string, root bool) {
		if node == nil {
			malformed = true
			return
		}
		id := node.GetRunId()
		if _, err := uuid.Parse(id); err != nil || strings.ToLower(id) != id {
			malformed = true
		}
		if root {
			if node.ParentRunId != nil && node.GetParentRunId() != "" {
				malformed = true
			}
		} else if node.GetParentRunId() != expectedParent {
			malformed = true
		}
		counts[id]++
		nodes[id] = append(nodes[id], node)
		for _, child := range node.GetChildren() {
			visit(child, id, false)
		}
	}
	visit(tree.GetRoot(), "", true)
	if malformed || int32(countsByNode(nodes)) != tree.GetNodeCount() || tree.GetNodeCount() <= 0 {
		receipt.Reasons = append(receipt.Reasons, "complete_commission_tree_malformed_or_node_count_mismatch")
		return receipt
	}
	if counts[childRunID] == 0 {
		receipt.Reasons = append(receipt.Reasons, "child_not_in_commission_tree")
		return receipt
	}
	if counts[childRunID] != 1 {
		receipt.LineageState = StateAmbiguous
		receipt.Reasons = append(receipt.Reasons, "child_run_id_is_not_unique_in_commission_tree")
		return receipt
	}
	child := nodes[childRunID][0]
	parentID := child.GetParentRunId()
	parents := nodes[parentID]
	if parentID == "" || len(parents) != 1 {
		receipt.LineageState = StateUnknown
		receipt.Reasons = append(receipt.Reasons, "direct_parent_missing_or_ambiguous")
		return receipt
	}
	receipt.ParentRunID = parentID
	receipt.LineageState = StateVerified
	binding := child.GetAdmissionContractBinding()
	if binding == nil {
		receipt.Reasons = append(receipt.Reasons, "child_contract_binding_missing")
		return receipt
	}
	if binding.GetParentRunId() != parentID {
		receipt.BindingState = StateInvalid
		receipt.Reasons = append(receipt.Reasons, "binding_parent_does_not_match_direct_parent")
		return receipt
	}
	if binding.GetContractId() != contractID {
		receipt.BindingState = StateInvalid
		receipt.Reasons = append(receipt.Reasons, "binding_contract_id_does_not_match_selector")
		return receipt
	}
	var declaration *domainv1.AdmissionContractSnapshot
	declarationCount := 0
	for _, item := range parents[0].GetAdmissionContracts() {
		if item.GetContractId() == contractID {
			declaration = item
			declarationCount++
		}
	}
	if declarationCount != 1 || declaration == nil {
		if declarationCount > 1 {
			receipt.BindingState = StateAmbiguous
			receipt.Reasons = append(receipt.Reasons, "direct_parent_contract_declaration_is_ambiguous")
		} else {
			receipt.Reasons = append(receipt.Reasons, "direct_parent_contract_declaration_missing")
		}
		return receipt
	}
	if binding.GetSha256() != declaration.GetSha256() || !validDigest(binding.GetSha256()) {
		receipt.BindingState = StateInvalid
		receipt.Reasons = append(receipt.Reasons, "binding_digest_does_not_match_direct_parent_declaration")
		return receipt
	}
	digest := sha256.Sum256(declaration.GetJsonSnapshot())
	if hex.EncodeToString(digest[:]) != declaration.GetSha256() {
		receipt.BindingState = StateInvalid
		receipt.Reasons = append(receipt.Reasons, "direct_parent_declaration_digest_does_not_match_exact_bytes")
		return receipt
	}
	contract, err := ParseContract(declaration.GetJsonSnapshot(), declaration.GetSha256())
	if err != nil {
		receipt.BindingState = StateInvalid
		receipt.Reasons = append(receipt.Reasons, "direct_parent_contract_snapshot_invalid")
		return receipt
	}
	if expected := "research:" + contract.Topic + ":" + contract.Workstream; contractID != expected {
		receipt.BindingState = StateInvalid
		receipt.Reasons = append(receipt.Reasons, "contract_id_does_not_match_frozen_topic_and_workstream")
		return receipt
	}
	receipt.BindingState = StateVerified
	receipt.ContractRevisionSHA256 = contract.RevisionSHA256
	receipt.contractBytes = append([]byte(nil), declaration.GetJsonSnapshot()...)
	return receipt
}

// EvaluateRun adds the exact GetRun result to a proven binding. A report is
// valid only when Agent Manager returned one successful structured value and
// Research Desk validates its versioned identity/envelope. No child-authored
// claim or artifact digest is treated as a verified gate result.
func EvaluateRun(receipt Receipt, run *domainv1.Run) Receipt {
	if receipt.LineageState != StateVerified || receipt.BindingState != StateVerified {
		return receipt
	}
	if run == nil || run.GetId() != receipt.ChildRunID {
		receipt.Reasons = append(receipt.Reasons, "exact_child_run_result_unavailable_or_identity_mismatch")
		return receipt
	}
	if run.GetParentRunId() != receipt.ParentRunID {
		receipt.ResultState = StateInvalid
		receipt.Reasons = append(receipt.Reasons, "exact_child_run_parent_identity_mismatch")
		return receipt
	}
	// Continuations can retain the previous invocation's structured output.
	// Do not present it as a new report while a repair is running. A failed
	// turn can still carry useful evidence, but cannot close the assignment.
	switch run.GetStatus() {
	case domainv1.RunStatus_RUN_STATUS_COMPLETE:
	case domainv1.RunStatus_RUN_STATUS_FAILED, domainv1.RunStatus_RUN_STATUS_CANCELLED:
		receipt.Reasons = append(receipt.Reasons, "child_attempt_incomplete_retained_evidence_only")
	case domainv1.RunStatus_RUN_STATUS_RUNNING, domainv1.RunStatus_RUN_STATUS_STARTING,
		domainv1.RunStatus_RUN_STATUS_PENDING, domainv1.RunStatus_RUN_STATUS_PARKED,
		domainv1.RunStatus_RUN_STATUS_NEEDS_REVIEW:
		receipt.Reasons = append(receipt.Reasons, "child_not_settled_recheck_current_run")
		return receipt
	default:
		receipt.Reasons = append(receipt.Reasons, "child_lifecycle_unknown")
		return receipt
	}
	result := run.GetResult()
	if result == nil {
		receipt.Reasons = append(receipt.Reasons, "canonical_child_result_missing")
		return receipt
	}
	selection := result.GetSelection()
	if selection == nil {
		receipt.Reasons = append(receipt.Reasons, "canonical_child_final_output_selection_unavailable")
		return receipt
	}
	switch selection.GetStatus() {
	case domainv1.FinalOutputSelectionStatus_FINAL_OUTPUT_SELECTION_STATUS_SELECTED:
	case domainv1.FinalOutputSelectionStatus_FINAL_OUTPUT_SELECTION_STATUS_AMBIGUOUS:
		receipt.ResultState = StateAmbiguous
		receipt.Reasons = append(receipt.Reasons, "agent_manager_result_selection_ambiguous")
		return receipt
	default:
		receipt.Reasons = append(receipt.Reasons, "canonical_child_final_output_selection_unavailable")
		return receipt
	}
	structured := result.GetStructured()
	if structured == nil {
		receipt.Reasons = append(receipt.Reasons, "child_result_is_unstructured")
		return receipt
	}
	switch structured.GetStatus() {
	case domainv1.StructuredResultStatus_STRUCTURED_RESULT_STATUS_AMBIGUOUS:
		receipt.ResultState = StateAmbiguous
		receipt.Reasons = append(receipt.Reasons, "agent_manager_result_selection_ambiguous")
		return receipt
	case domainv1.StructuredResultStatus_STRUCTURED_RESULT_STATUS_SUCCESS:
	case domainv1.StructuredResultStatus_STRUCTURED_RESULT_STATUS_INVALID:
		receipt.ResultState = StateInvalid
		receipt.Reasons = append(receipt.Reasons, "agent_manager_structured_result_invalid")
		return receipt
	default:
		receipt.Reasons = append(receipt.Reasons, "agent_manager_structured_result_unavailable_or_abstained")
		return receipt
	}
	contract, err := ParseContract(receipt.contractBytes, func() string {
		digest := sha256.Sum256(receipt.contractBytes)
		return hex.EncodeToString(digest[:])
	}())
	if err != nil {
		receipt.Reasons = append(receipt.Reasons, "bound_contract_snapshot_cannot_be_reloaded")
		return receipt
	}
	if contract.ChildResultSchema == nil {
		receipt.Reasons = append(receipt.Reasons, "frozen_child_result_schema_missing")
		return receipt
	}
	wantSchemaDigest := "sha256:" + contract.ChildResultSchema.SHA256
	if structured.GetSchemaDigest() == "" {
		receipt.Reasons = append(receipt.Reasons, "agent_manager_structured_result_schema_digest_missing")
		return receipt
	}
	if structured.GetSchemaDigest() != wantSchemaDigest {
		receipt.ResultState = StateInvalid
		receipt.Reasons = append(receipt.Reasons, "agent_manager_structured_result_schema_digest_mismatch")
		return receipt
	}
	receipt.ResultState = StateAvailable
	report, err := ParseReport(structured.GetValue(), contract)
	if err != nil {
		valid := false
		receipt.ReportValid = &valid
		receipt.Reasons = append(receipt.Reasons, "child_result_report_invalid")
		return receipt
	}
	valid := true
	receipt.ReportValid = &valid
	receipt.ReportSchema = report.Schema
	receipt.SubmittedPairs = append([]GateTarget(nil), report.Partition...)
	receipt.SubmittedDimensions = append([]DimensionArtifactRef(nil), report.DimensionArtifacts...)
	receipt.SubmittedArtifacts = append([]ArtifactRef(nil), report.Artifacts...)
	receipt.SubmittedGateReceipts = append([]GateReceiptRef(nil), report.GateReceipts...)
	receipt.ArtifactEvidenceState = StateUnknown
	receipt.GateEvidenceState = StateUnknown
	receipt.ConformanceState = StateUnknown
	receipt.Reasons = append(receipt.Reasons,
		"report_valid_establishes_only_schema_and_assignment_identity",
		"gate_receipt_references_are_submitted_unverified_evidence",
		"artifact_references_are_submitted_unverified_evidence",
		"artifact_integrity_does_not_prove_required_result_dimension_semantics",
	)
	receipt.recordGateCoverage(contract)
	if contract.RequiredResult.State != "known" {
		receipt.Reasons = append(receipt.Reasons, "frozen_required_result_is_unknown")
	}
	if contract.QualityGates.State != "known" {
		receipt.Reasons = append(receipt.Reasons, "frozen_quality_gates_are_unknown")
	}
	return receipt
}

func countsByNode(nodes map[string][]*apiv1.RunTreeNode) int {
	count := 0
	for _, matches := range nodes {
		count += len(matches)
	}
	return count
}

func (r Receipt) HasBoundSnapshot() bool { return len(r.contractBytes) != 0 }

func (r Receipt) String() string {
	return fmt.Sprintf("child %s: lineage=%s binding=%s result=%s report_valid=%v gates=%s conformance=%s", r.ChildRunID, r.LineageState, r.BindingState, r.ResultState, r.ReportValid, r.GateEvidenceState, r.ConformanceState)
}
