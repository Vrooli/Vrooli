package skillscripts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"research-desk/internal/childresult"
)

const landingTestRun = "789f4a02-8838-4c09-a6cb-6c67b65208fd"
const landingTestRef = "agent-manager-artifact:94089746-e6da-4974-bf3e-b9c46b1905cb"
const landingTestSHA = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

type landingDimensionCodeRunner struct {
	input []byte
	err   error
	code  Result
}

func (r *landingDimensionCodeRunner) Run(context.Context, string, []string, []byte) (Result, error) {
	return Result{}, errors.New("unexpected command runner call")
}

func (r *landingDimensionCodeRunner) RunCode(_ context.Context, _ string, _ []string, input []byte) (Result, error) {
	r.input = append([]byte(nil), input...)
	return r.code, r.err
}

func landingDimensionContract(t *testing.T, withRule bool) []byte {
	t.Helper()
	result := map[string]any{"state": "known", "dimensions": []any{map[string]any{"id": "dimension", "target": "target"}}}
	if withRule {
		result["dimensions"].([]any)[0].(map[string]any)["evidence_rule"] = map[string]any{
			"schema": "research-desk.dimension-owner-rule/v1", "owner": "research-desk.landing", "version": "v1",
			"topic": "topic", "workstream": "stream", "role": "result", "path": "evidence/result.txt",
			"verifier_path": "topics/topic/work/stream/verify_landing.py", "verifier_sha256": strings.Repeat("d", 64),
			"rule_sha256": strings.Repeat("e", 64),
		}
	}
	content := map[string]any{
		"schema": "research-desk.result-contract/v1", "topic": "topic", "workstream": "stream",
		"source_model":    map[string]any{"path": "topics/topic/model/MODEL.json", "sha256": strings.Repeat("a", 64)},
		"required_result": result, "quality_gates": map[string]any{"state": "unknown", "checks": []any{}},
		"needed_by":     map[string]any{"state": "unknown", "value": nil, "source": nil, "references": []any{}},
		"evidence_refs": []any{},
	}
	revision := map[string]any{}
	for _, key := range []string{"schema", "topic", "workstream", "source_model", "required_result", "quality_gates", "needed_by"} {
		revision[key] = content[key]
	}
	content["revision_sha256"] = landingDigestJSON(t, revision)
	content["snapshot_sha256"] = landingDigestJSON(t, content)
	raw, err := json.Marshal(content)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func landingDigestJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func TestLandingDimensionOwnerJoinsOnlyVerifiedChildHashAndKeepsRefsOpaque(t *testing.T) {
	sha := landingDigestJSON(t, "unused")
	_ = sha
	owner := landingDimensionCodeRunner{code: Result{Stdout: []byte(`{"schema":"research-desk.child-dimension-evidence/v1","dimensions":[{"dimension_id":"dimension","sha256":"` + landingTestSHA + `","state":"verified","result":"passed"}]}`)}}
	contract := landingDimensionContract(t, true)
	integrity := []childresult.ArtifactIntegrityVerification{{Ref: landingTestRef, SHA256: landingTestSHA,
		ActualSHA256: landingTestSHA, ContentSize: 42, State: childresult.StateVerified}}
	verified, err := (LandingDimensionOwner{Paths: Paths{Skills: "/repo/skills"}, Runner: &owner, ResearchDir: "/research"}).VerifyDimensions(
		context.Background(), "commission-a", landingTestRun, contract,
		[]childresult.DimensionArtifactRef{{DimensionID: "dimension", Ref: landingTestRef, SHA256: landingTestSHA}}, integrity)
	if err != nil {
		t.Fatal(err)
	}
	if len(verified) != 1 || verified[0].State != childresult.StateVerified || verified[0].LandingResult != "passed" {
		t.Fatalf("landing owner result = %+v", verified)
	}
	if strings.Contains(string(owner.input), landingTestRef) || strings.Contains(string(owner.input), "/research/") {
		t.Fatalf("child ref or owner home path leaked to landing owner input: %s", owner.input)
	}
	if !strings.Contains(string(owner.input), `"commission_id":"commission-a"`) {
		t.Fatalf("exact queried commission ID missing from landing owner request: %s", owner.input)
	}
}

func TestLandingDimensionOwnerRequiresCanonicalChildRunAndExactArtifactIntegrity(t *testing.T) {
	contract := landingDimensionContract(t, true)
	owner := &landingDimensionCodeRunner{code: Result{Stdout: []byte(`{"schema":"research-desk.child-dimension-evidence/v1","dimensions":[]}`)}}
	adapter := LandingDimensionOwner{Paths: Paths{Skills: "/repo/skills"}, Runner: owner, ResearchDir: "/research"}
	submitted := []childresult.DimensionArtifactRef{{DimensionID: "dimension", Ref: landingTestRef, SHA256: landingTestSHA}}
	if _, err := adapter.VerifyDimensions(context.Background(), "commission-a", "not-a-run", contract, submitted, nil); err == nil {
		t.Fatal("noncanonical run identity was accepted")
	}
	if len(owner.input) != 0 {
		t.Fatal("invalid child run reached the landing owner")
	}
	checks := []childresult.ArtifactIntegrityVerification{{Ref: landingTestRef, SHA256: landingTestSHA,
		ActualSHA256: strings.Repeat("c", 64), State: childresult.StateInvalid}}
	results, err := adapter.VerifyDimensions(context.Background(), "commission-a", landingTestRun, contract, submitted, checks)
	if err != nil || len(results) != 1 || results[0].State != childresult.StateInvalid {
		t.Fatalf("integrity mismatch result=%+v err=%v", results, err)
	}
	if len(owner.input) != 0 {
		t.Fatal("unverified child artifact reached the landing owner")
	}
}

func TestLandingDimensionOwnerLeavesUnboundAndUnavailableDimensionsUnknown(t *testing.T) {
	owner := &landingDimensionCodeRunner{}
	adapter := LandingDimensionOwner{Paths: Paths{Skills: "/repo/skills"}, Runner: owner, ResearchDir: "/research"}
	submitted := []childresult.DimensionArtifactRef{{DimensionID: "dimension", Ref: landingTestRef, SHA256: landingTestSHA}}
	verifiedArtifact := []childresult.ArtifactIntegrityVerification{{Ref: landingTestRef, SHA256: landingTestSHA,
		ActualSHA256: landingTestSHA, State: childresult.StateVerified}}
	unbound, err := adapter.VerifyDimensions(context.Background(), "commission-a", landingTestRun, landingDimensionContract(t, false), submitted, verifiedArtifact)
	if err != nil || len(unbound) != 1 || unbound[0].State != childresult.StateUnknown {
		t.Fatalf("unbound dimension=%+v err=%v", unbound, err)
	}
	if len(owner.input) != 0 {
		t.Fatal("unbound dimension reached a filesystem owner")
	}
	owner.err = errors.New("owner unavailable")
	_, err = adapter.VerifyDimensions(context.Background(), "commission-a", landingTestRun, landingDimensionContract(t, true), submitted, verifiedArtifact)
	if err == nil {
		t.Fatal("owner outage should be surfaced for caller to preserve unknown")
	}
}
