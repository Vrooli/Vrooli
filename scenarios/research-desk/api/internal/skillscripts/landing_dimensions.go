package skillscripts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/google/uuid"
	"research-desk/internal/childresult"
)

// LandingDimensionOwner applies only the explicit pinned Research Desk landing
// rules in the frozen model contract. Child artifact refs are never paths.
type LandingDimensionOwner struct {
	Paths       Paths
	Runner      Runner
	ResearchDir string
}

const verifyLandingDimensionsCode = `
import json, runpy, sys
from pathlib import Path
module = runpy.run_path(sys.argv[1])
payload = json.load(sys.stdin)
out = []
for item in payload["dimensions"]:
    result = module["verify_dimension_binding"](Path(sys.argv[2]), item["rule"], item["sha256"], payload["commission_id"])
    out.append({"dimension_id": item["dimension_id"], "sha256": item["sha256"], **result})
print(json.dumps({"schema": "research-desk.child-dimension-evidence/v1", "dimensions": out}, sort_keys=True))
`

type landingDimensionInput struct {
	DimensionID string                             `json:"dimension_id"`
	SHA256      string                             `json:"sha256"`
	Rule        *childresult.DimensionEvidenceRule `json:"rule"`
}

type landingDimensionOutput struct {
	DimensionID   string `json:"dimension_id"`
	SHA256        string `json:"sha256"`
	State         string `json:"state"`
	Reason        string `json:"reason"`
	LandingResult string `json:"result"`
}

type landingDimensionResponse struct {
	Schema     string                   `json:"schema"`
	Dimensions []landingDimensionOutput `json:"dimensions"`
}

// VerifyDimensions validates every selector against the frozen contract,
// admits only exact-run Agent Manager integrity results, then asks landing.py
// to compare hashes at its own bound role paths and execute its pinned owner.
func (l LandingDimensionOwner) VerifyDimensions(ctx context.Context, commissionID, childRunID string, contract []byte,
	submitted []childresult.DimensionArtifactRef, artifacts []childresult.ArtifactIntegrityVerification) ([]childresult.DimensionEvidenceVerification, error) {
	runID, runErr := uuid.Parse(childRunID)
	if runErr != nil || runID == uuid.Nil || runID.String() != childRunID || commissionID == "" || len(contract) == 0 || len(submitted) == 0 || len(submitted) > childresult.MaxPairs {
		return nil, errors.New("landing dimension verification request is incomplete")
	}
	contractDigestBytes := sha256.Sum256(contract)
	contractDigest := hex.EncodeToString(contractDigestBytes[:])
	parsed, err := childresult.ParseContract(contract, contractDigest)
	if err != nil || parsed.RequiredResult.State != "known" {
		return nil, errors.New("frozen required-result contract is unavailable")
	}
	byDimension := make(map[string]childresult.DimensionArtifactRef, len(submitted))
	for _, row := range submitted {
		if row.DimensionID == "" || byDimension[row.DimensionID].DimensionID != "" {
			return nil, errors.New("submitted dimension artifact selectors are ambiguous")
		}
		byDimension[row.DimensionID] = row
	}
	verifiedArtifacts := make(map[childresult.ArtifactRef][]childresult.ArtifactIntegrityVerification)
	for _, row := range artifacts {
		verifiedArtifacts[childresult.ArtifactRef{Ref: row.Ref, SHA256: row.SHA256}] = append(verifiedArtifacts[childresult.ArtifactRef{Ref: row.Ref, SHA256: row.SHA256}], row)
	}
	out := make([]childresult.DimensionEvidenceVerification, 0, len(parsed.RequiredResult.Dimensions))
	payload := struct {
		CommissionID string                  `json:"commission_id"`
		Dimensions   []landingDimensionInput `json:"dimensions"`
	}{CommissionID: commissionID, Dimensions: []landingDimensionInput{}}
	for _, dimension := range parsed.RequiredResult.Dimensions {
		item := byDimension[dimension.ID]
		result := childresult.DimensionEvidenceVerification{DimensionID: dimension.ID, Ref: item.Ref, SHA256: item.SHA256, State: childresult.StateUnknown, Reason: "dimension_has_no_supported_owner_rule"}
		if item.DimensionID == "" {
			result.Reason = "dimension_artifact_binding_missing"
			out = append(out, result)
			continue
		}
		if dimension.EvidenceRule == nil {
			out = append(out, result)
			continue
		}
		ownerRows := verifiedArtifacts[childresult.ArtifactRef{Ref: item.Ref, SHA256: item.SHA256}]
		if len(ownerRows) != 1 {
			result.Reason = "agent_manager_exact_child_artifact_verification_missing_or_ambiguous"
			out = append(out, result)
			continue
		}
		if ownerRows[0].State == childresult.StateInvalid || (ownerRows[0].ActualSHA256 != "" && ownerRows[0].ActualSHA256 != item.SHA256) {
			result.State, result.Reason = childresult.StateInvalid, "agent_manager_child_artifact_integrity_mismatch"
			out = append(out, result)
			continue
		}
		if ownerRows[0].State != childresult.StateVerified || ownerRows[0].ActualSHA256 != item.SHA256 {
			result.Reason = "agent_manager_child_artifact_integrity_unknown"
			out = append(out, result)
			continue
		}
		result.Reason = "landing_owner_unavailable"
		payload.Dimensions = append(payload.Dimensions, landingDimensionInput{
			DimensionID: dimension.ID, SHA256: item.SHA256, Rule: dimension.EvidenceRule,
		})
		out = append(out, result)
	}
	if len(payload.Dimensions) == 0 {
		return out, nil
	}
	runner, ok := l.Runner.(CodeRunner)
	if !ok {
		return out, errors.New("Research Desk Python runner does not support owner-internal landing verification")
	}
	input, err := json.Marshal(payload)
	if err != nil {
		return out, err
	}
	script := filepath.Join(l.Paths.Coordination(), "scripts", "landing.py")
	result, err := runner.RunCode(ctx, verifyLandingDimensionsCode, []string{script, l.ResearchDir}, input)
	if err != nil {
		return out, err
	}
	var response landingDimensionResponse
	if err := json.Unmarshal(result.Stdout, &response); err != nil {
		return out, fmt.Errorf("landing.py returned invalid dimension evidence JSON: %w", err)
	}
	if result.ExitCode != 0 || response.Schema != "research-desk.child-dimension-evidence/v1" || len(response.Dimensions) != len(payload.Dimensions) {
		return out, errors.New("landing.py returned incomplete dimension evidence")
	}
	ownerResults := make(map[string]landingDimensionOutput, len(response.Dimensions))
	for _, row := range response.Dimensions {
		if _, duplicate := ownerResults[row.DimensionID]; duplicate {
			return out, errors.New("landing.py repeated a dimension evidence result")
		}
		ownerResults[row.DimensionID] = row
	}
	for index := range out {
		owner, exists := ownerResults[out[index].DimensionID]
		if !exists {
			continue
		}
		if owner.SHA256 != out[index].SHA256 ||
			(owner.State != childresult.StateVerified && owner.State != childresult.StateUnknown && owner.State != childresult.StateInvalid) ||
			(owner.State == childresult.StateVerified && owner.LandingResult != "passed" && owner.LandingResult != "failed") ||
			(owner.State != childresult.StateVerified && owner.Reason == "") {
			return out, errors.New("landing.py dimension result did not match its exact selector")
		}
		out[index].State, out[index].Reason, out[index].LandingResult = owner.State, owner.Reason, owner.LandingResult
	}
	return out, nil
}
