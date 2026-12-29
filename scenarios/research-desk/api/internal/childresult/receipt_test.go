package childresult

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	apiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"google.golang.org/protobuf/proto"
)

const (
	rootID     = "d47163a3-1ba3-5e7b-96dd-e6f8fc450b3f"
	childID    = "789f4a02-8838-4c09-a6cb-6c67b65208fd"
	artifactID = "94089746-e6da-4974-bf3e-b9c46b1905cb"
	contractID = "research:topic:stream"
)

func contractFixture(t *testing.T) ([]byte, string, string) {
	return contractFixtureWithRule(t, nil)
}

func contractFixtureWithRule(t *testing.T, rule *DimensionEvidenceRule, extraTargets ...string) ([]byte, string, string) {
	t.Helper()
	dimension := map[string]any{"id": "dimension", "target": "target text"}
	if rule != nil {
		encoded, err := json.Marshal(rule)
		if err != nil {
			t.Fatal(err)
		}
		var value map[string]any
		if err := json.Unmarshal(encoded, &value); err != nil {
			t.Fatal(err)
		}
		dimension["evidence_rule"] = value
	}
	content := map[string]any{
		"schema": ContractSchema, "topic": "topic", "workstream": "stream",
		"source_model":    map[string]any{"path": "topics/topic/MODEL.json", "sha256": string(repeat('a', 64))},
		"required_result": map[string]any{"state": "known", "dimensions": []any{dimension}},
		"quality_gates": map[string]any{"state": "known", "checks": []any{map[string]any{
			"id": "gate-1", "name": "Gate one", "state": "known", "targets": append([]string{"target-a"}, extraTargets...),
			"method": map[string]any{"kind": "command", "command": "check <target>"}, "observations": []any{},
		}}},
		"needed_by":     map[string]any{"state": "unknown", "value": nil, "source": nil, "references": []any{}},
		"evidence_refs": []any{},
	}
	revision := map[string]any{}
	for _, key := range []string{"schema", "topic", "workstream", "source_model", "required_result", "quality_gates", "needed_by"} {
		revision[key] = content[key]
	}
	revisionHash := canonicalDigest(revision)
	content["revision_sha256"] = revisionHash
	resultSchema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"schema":                   map[string]any{"const": ReportSchema},
			"contract_revision_sha256": map[string]any{"const": revisionHash},
			"workstream":               map[string]any{"const": "stream"},
			"partition":                map[string]any{"type": "array"},
			"dimension_artifacts":      map[string]any{"type": "array"},
			"artifacts":                map[string]any{"type": "array", "minItems": 1},
			"gate_receipts":            map[string]any{"type": "array"},
		},
		"required":             []any{"schema", "contract_revision_sha256", "workstream", "partition", "dimension_artifacts", "artifacts", "gate_receipts"},
		"additionalProperties": false,
	}
	content["child_result_schema"] = map[string]any{
		"schema": ChildResultSchema, "path": "result-schemas/topic--stream.schema.json",
		"sha256": canonicalDigest(resultSchema), "json_schema": resultSchema,
	}
	content["snapshot_sha256"] = canonicalDigest(content)
	raw, err := json.Marshal(content)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw)
	return raw, hex.EncodeToString(digest[:]), revisionHash
}

func repeat(value byte, n int) []byte {
	result := make([]byte, n)
	for i := range result {
		result[i] = value
	}
	return result
}

func fixture(t *testing.T, extraTargets ...string) (*apiv1.RunTree, *domainv1.Run, []byte, string, string) {
	t.Helper()
	rawContract, digest, revision := contractFixtureWithRule(t, nil, extraTargets...)
	parent := rootID
	parentNode := &apiv1.RunTreeNode{
		RunId:              rootID,
		AdmissionContracts: []*domainv1.AdmissionContractSnapshot{{ContractId: contractID, JsonSnapshot: rawContract, Sha256: digest}},
		Children: []*apiv1.RunTreeNode{{RunId: childID, ParentRunId: &parent,
			AdmissionContractBinding: &domainv1.AdmissionContractBinding{ParentRunId: rootID, ContractId: contractID, Sha256: digest},
		}},
	}
	tree := &apiv1.RunTree{Root: parentNode, NodeCount: 2}
	report, err := json.Marshal(Report{
		Schema: ReportSchema, ContractRevisionSHA256: revision, Workstream: "stream",
		Partition:          []GateTarget{{CheckID: "gate-1", Target: "target-a"}},
		DimensionArtifacts: []DimensionArtifactRef{{DimensionID: "dimension", Ref: ArtifactRefPrefix + artifactID, SHA256: string(repeat('b', 64))}},
		Artifacts:          []ArtifactRef{{Ref: ArtifactRefPrefix + artifactID, SHA256: string(repeat('b', 64))}},
		GateReceipts:       []GateReceiptRef{{CheckID: "gate-1", Target: "target-a", Ref: "receipts/gate.json", SHA256: string(repeat('c', 64))}},
	})
	if err != nil {
		t.Fatal(err)
	}
	run := &domainv1.Run{Id: childID, Status: domainv1.RunStatus_RUN_STATUS_COMPLETE, ParentRunId: &parent, Result: &domainv1.RunResult{
		Selection:  &domainv1.FinalOutputSelection{Status: domainv1.FinalOutputSelectionStatus_FINAL_OUTPUT_SELECTION_STATUS_SELECTED},
		Structured: &domainv1.StructuredResult{Status: domainv1.StructuredResultStatus_STRUCTURED_RESULT_STATUS_SUCCESS, Value: report},
	}}
	contract, err := ParseContract(rawContract, digest)
	if err != nil {
		t.Fatal(err)
	}
	run.Result.Structured.SchemaDigest = "sha256:" + contract.ChildResultSchema.SHA256
	return tree, run, rawContract, digest, revision
}

func TestManagedChildReportBindsToExactContractButDoesNotPromoteClaims(t *testing.T) {
	tree, run, _, _, revision := fixture(t)
	receipt := InspectBinding("commission-1", tree, childID, contractID)
	if receipt.LineageState != StateVerified || receipt.BindingState != StateVerified || receipt.ContractRevisionSHA256 != revision {
		t.Fatalf("binding receipt = %+v", receipt)
	}
	receipt = EvaluateRun(receipt, run)
	if receipt.ResultState != StateAvailable || receipt.ReportValid == nil || !*receipt.ReportValid {
		t.Fatalf("valid envelope receipt = %+v", receipt)
	}
	if receipt.GateEvidenceState != StateUnknown || receipt.ConformanceState != StateUnknown {
		t.Fatalf("self-attested references must not verify gates or conformance: %+v", receipt)
	}
	if len(receipt.SubmittedPairs) != 1 || len(receipt.SubmittedDimensions) != 1 || len(receipt.SubmittedArtifacts) != 1 || len(receipt.SubmittedGateReceipts) != 1 {
		t.Fatalf("submitted evidence references not preserved: %+v", receipt)
	}
}

func TestManagedChildResultRequiresExactFrozenStructuredSchemaDigest(t *testing.T) {
	tree, run, _, _, _ := fixture(t)
	base := InspectBinding("commission-1", tree, childID, contractID)

	run.Result.Structured.SchemaDigest = ""
	got := EvaluateRun(base, run)
	if got.ResultState != StateUnknown || got.ReportValid != nil || !containsReason(got.Reasons, "agent_manager_structured_result_schema_digest_missing") {
		t.Fatalf("missing schema digest must remain unknown: %+v", got)
	}

	run.Result.Structured.SchemaDigest = "sha256:" + strings.Repeat("0", 64)
	got = EvaluateRun(base, run)
	if got.ResultState != StateInvalid || got.ReportValid != nil || !containsReason(got.Reasons, "agent_manager_structured_result_schema_digest_mismatch") {
		t.Fatalf("mismatched schema digest must be rejected: %+v", got)
	}
}

func TestFrozenSchemaDigestMatchesAgentManagerJSONEncoding(t *testing.T) {
	_, _, raw, _, _ := fixture(t)
	var snapshot map[string]any
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	identity := "target <&>\u2028"
	snapshot["workstream"] = identity
	revision := map[string]any{}
	for _, key := range []string{"schema", "topic", "workstream", "source_model", "required_result", "quality_gates", "needed_by"} {
		revision[key] = snapshot[key]
	}
	revisionHash := canonicalDigest(revision)
	snapshot["revision_sha256"] = revisionHash
	binding := snapshot["child_result_schema"].(map[string]any)
	binding["path"] = "result-schemas/topic--" + identity + ".schema.json"
	schema := binding["json_schema"].(map[string]any)
	properties := schema["properties"].(map[string]any)
	properties["workstream"].(map[string]any)["const"] = identity
	properties["contract_revision_sha256"].(map[string]any)["const"] = revisionHash
	binding["sha256"] = structuredSchemaDigest(schema)
	delete(snapshot, "snapshot_sha256")
	snapshot["snapshot_sha256"] = canonicalDigest(snapshot)
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(encoded)
	if _, err := ParseContract(encoded, hex.EncodeToString(digest[:])); err != nil {
		t.Fatalf("Go-escaped schema identity did not verify: %v", err)
	}
}

func TestLegacyContractRemainsReadableButCannotAcceptUnboundChildResult(t *testing.T) {
	tree, run, raw, _, _ := fixture(t)
	var legacy map[string]any
	if err := json.Unmarshal(raw, &legacy); err != nil {
		t.Fatal(err)
	}
	delete(legacy, "child_result_schema")
	delete(legacy, "snapshot_sha256")
	legacy["snapshot_sha256"] = canonicalDigest(legacy)
	legacyRaw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	legacyDigest := sha256.Sum256(legacyRaw)
	tree.Root.AdmissionContracts[0].JsonSnapshot = legacyRaw
	tree.Root.AdmissionContracts[0].Sha256 = hex.EncodeToString(legacyDigest[:])
	tree.Root.Children[0].AdmissionContractBinding.Sha256 = hex.EncodeToString(legacyDigest[:])
	parsed, err := ParseContract(legacyRaw, hex.EncodeToString(legacyDigest[:]))
	if err != nil || parsed.ChildResultSchema != nil {
		t.Fatalf("legacy frozen contract should remain readable: contract=%+v err=%v", parsed, err)
	}
	got := EvaluateRun(InspectBinding("commission-1", tree, childID, contractID), run)
	if got.ResultState != StateUnknown || got.ReportValid != nil || !containsReason(got.Reasons, "frozen_child_result_schema_missing") {
		t.Fatalf("legacy result without schema binding must remain unknown: %+v", got)
	}
	legacy["child_result_schema"] = nil
	delete(legacy, "snapshot_sha256")
	legacy["snapshot_sha256"] = canonicalDigest(legacy)
	nullRaw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	nullDigest := sha256.Sum256(nullRaw)
	if _, err := ParseContract(nullRaw, hex.EncodeToString(nullDigest[:])); err == nil {
		t.Fatal("explicit null child schema must not masquerade as a legacy contract")
	}
}

func containsReason(reasons []string, want string) bool {
	for _, reason := range reasons {
		if reason == want {
			return true
		}
	}
	return false
}

func TestArtifactReferencesAreRunScopedAndRequireCanonicalOwnerIDs(t *testing.T) {
	tree, run, rawContract, digest, _ := fixture(t)
	contract, err := ParseContract(rawContract, digest)
	if err != nil {
		t.Fatal(err)
	}
	report, err := ParseReport(run.GetResult().GetStructured().GetValue(), contract)
	if err != nil || len(report.Artifacts) != 1 || report.Artifacts[0].Ref != ArtifactRefPrefix+artifactID {
		t.Fatalf("canonical owner reference rejected: report=%+v err=%v", report, err)
	}
	report.Artifacts[0].Ref = "work/result.md"
	report.DimensionArtifacts[0].Ref = "work/result.md"
	run.Result.Structured.Value, err = json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	invalid := EvaluateRun(InspectBinding("commission-1", tree, childID, contractID), run)
	if invalid.ReportValid == nil || *invalid.ReportValid {
		t.Fatalf("v2 accepted a path-like artifact ref: %+v", invalid)
	}

	// Existing v1 reports remain readable, but their path refs cannot be
	// mistaken for v2 run-owned artifact IDs or promoted to verified evidence.
	report.Schema = ReportSchemaV1
	report.Artifacts[0].Ref = "work/result.md"
	report.DimensionArtifacts[0].Ref = "work/result.md"
	run.Result.Structured.Value, err = json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	legacy := EvaluateRun(InspectBinding("commission-1", tree, childID, contractID), run)
	if legacy.ReportValid == nil || !*legacy.ReportValid || legacy.ArtifactEvidenceState != StateUnknown {
		t.Fatalf("legacy v1 report should remain valid but unverified: %+v", legacy)
	}
}

func TestArtifactIntegrityCoverageNeverPromotesDimensionConformance(t *testing.T) {
	base := Receipt{
		ArtifactEvidenceState: StateUnknown, ConformanceState: StateUnknown,
		SubmittedArtifacts: []ArtifactRef{{Ref: ArtifactRefPrefix + artifactID, SHA256: string(repeat('b', 64))}},
	}
	verified := ApplyArtifactIntegrityVerifications(base, []ArtifactIntegrityVerification{{
		Ref: ArtifactRefPrefix + artifactID, SHA256: string(repeat('b', 64)), State: StateVerified,
		ActualSHA256: string(repeat('b', 64)), ContentSize: 512,
	}})
	if verified.ArtifactEvidenceState != StateVerified || verified.ConformanceState != StateUnknown {
		t.Fatalf("exact bytes may verify integrity but not target semantics: %+v", verified)
	}
	invalid := ApplyArtifactIntegrityVerifications(base, []ArtifactIntegrityVerification{{
		Ref: ArtifactRefPrefix + artifactID, SHA256: string(repeat('b', 64)), State: StateInvalid,
		Reason: "payload_digest_mismatch", ActualSHA256: string(repeat('c', 64)),
	}})
	if invalid.ArtifactEvidenceState != StateInvalid || invalid.ConformanceState != StateUnknown {
		t.Fatalf("digest contradiction must not claim conformance: %+v", invalid)
	}
	unknown := ApplyArtifactIntegrityVerifications(base, []ArtifactIntegrityVerification{{
		Ref: ArtifactRefPrefix + artifactID, SHA256: string(repeat('b', 64)), State: StateUnknown,
		Reason: "artifact_payload_exceeds_owner_cap",
	}})
	if unknown.ArtifactEvidenceState != StateUnknown || unknown.ConformanceState != StateUnknown {
		t.Fatalf("unavailable integrity must remain unknown: %+v", unknown)
	}
}

func TestGateReceiptVerificationsArePerReferenceAndAggregateOnlyCompleteCoverage(t *testing.T) {
	base := Receipt{
		GateEvidenceState: StateUnknown, ConformanceState: StateUnknown,
		SubmittedPairs: []GateTarget{{CheckID: "gate-1", Target: "target-a"}, {CheckID: "gate-2", Target: "target-b"}},
		SubmittedGateReceipts: []GateReceiptRef{
			{CheckID: "gate-1", Target: "target-a", Ref: "a.json", SHA256: string(repeat('a', 64))},
			{CheckID: "gate-2", Target: "target-b", Ref: "b.json", SHA256: string(repeat('b', 64))},
		},
	}
	value := 1
	first := GateReceiptVerification{CheckID: "gate-1", Target: "target-a", Ref: "a.json", SHA256: string(repeat('a', 64)),
		State: StateVerified, Result: "pass", Value: &value, ContractRevisionSHA256: string(repeat('c', 64))}
	partial := ApplyGateReceiptVerifications(base, []GateReceiptVerification{first,
		{CheckID: "gate-2", Target: "target-b", Ref: "b.json", SHA256: string(repeat('b', 64)), State: StateUnknown, Reason: "superseded"},
	})
	if partial.GateEvidenceState != StateUnknown || partial.ConformanceState != StateUnknown || len(partial.GateReceiptChecks) != 2 || partial.GateReceiptChecks[0].State != StateVerified {
		t.Fatalf("partial evidence should retain exact per-reference state without promoting the partition: %+v", partial)
	}
	complete := ApplyGateReceiptVerifications(base, []GateReceiptVerification{first,
		{CheckID: "gate-2", Target: "target-b", Ref: "b.json", SHA256: string(repeat('b', 64)), State: StateVerified, Result: "fail", Value: func() *int { v := 0; return &v }(), ContractRevisionSHA256: string(repeat('c', 64))},
	})
	if complete.GateEvidenceState != StateVerified || complete.ConformanceState != StateUnknown {
		t.Fatalf("complete gate receipt coverage should not promote artifact conformance: %+v", complete)
	}
	invalid := ApplyGateReceiptVerifications(base, []GateReceiptVerification{{State: StateInvalid}})
	if invalid.GateEvidenceState != StateInvalid || invalid.ConformanceState != StateUnknown {
		t.Fatalf("proved contradiction should mark only gate evidence invalid: %+v", invalid)
	}
}

func TestManagedChildRequiresCompleteUniqueTreeMembership(t *testing.T) {
	tree, _, _, _, _ := fixture(t)
	truncated := proto.Clone(tree).(*apiv1.RunTree)
	truncated.Truncated = true
	if got := InspectBinding("commission-1", truncated, childID, contractID); got.LineageState != StateUnknown {
		t.Fatalf("truncated tree lineage = %+v", got)
	}
	duplicate := proto.Clone(tree).(*apiv1.RunTree)
	duplicate.NodeCount = 3
	duplicate.Root.Children = append(duplicate.Root.Children, duplicate.Root.Children[0])
	if got := InspectBinding("commission-1", duplicate, childID, contractID); got.LineageState != StateAmbiguous {
		t.Fatalf("duplicate child lineage = %+v", got)
	}
	if got := InspectBinding("commission-1", tree, "a2b3", contractID); got.LineageState != StateUnknown {
		t.Fatalf("non-UUID child lineage = %+v", got)
	}
}

func TestManagedChildBindingRequiresExactDirectParentDeclaration(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(*apiv1.RunTree)
		selector string
		want     string
	}{
		{name: "wrong parent", mutate: func(tree *apiv1.RunTree) {
			tree.Root.Children[0].AdmissionContractBinding.ParentRunId = "ebd7a86a-36fa-4c79-a778-a3f82b35e49f"
		}, want: StateInvalid},
		{name: "wrong contract", mutate: func(tree *apiv1.RunTree) {
			tree.Root.Children[0].AdmissionContractBinding.ContractId = "research:topic:other"
		}, want: StateInvalid},
		{name: "wrong digest", mutate: func(tree *apiv1.RunTree) {
			tree.Root.Children[0].AdmissionContractBinding.Sha256 = string(repeat('d', 64))
		}, want: StateInvalid},
		{name: "duplicate parent declaration", mutate: func(tree *apiv1.RunTree) {
			tree.Root.AdmissionContracts = append(tree.Root.AdmissionContracts, tree.Root.AdmissionContracts[0])
		}, want: StateAmbiguous},
		{name: "declaration bytes changed under old digest", mutate: func(tree *apiv1.RunTree) {
			tree.Root.AdmissionContracts[0].JsonSnapshot = append([]byte(nil), tree.Root.AdmissionContracts[0].JsonSnapshot...)
			tree.Root.AdmissionContracts[0].JsonSnapshot[len(tree.Root.AdmissionContracts[0].JsonSnapshot)-2] ^= 1
		}, want: StateInvalid},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tree, _, _, _, _ := fixture(t)
			tc.mutate(tree)
			selector := tc.selector
			if selector == "" {
				selector = contractID
			}
			got := InspectBinding("commission-1", tree, childID, selector)
			if got.BindingState != tc.want {
				t.Fatalf("binding = %+v, want %s", got, tc.want)
			}
		})
	}
}

func TestManagedChildResultAvailabilityRemainsUnknownWithoutUnambiguousStructuredResult(t *testing.T) {
	tests := []struct {
		name   string
		result *domainv1.RunResult
		want   string
	}{
		{name: "absent"},
		{name: "unstructured", result: &domainv1.RunResult{FinalOutput: "claimed success"}},
		{name: "ambiguous", result: &domainv1.RunResult{Selection: &domainv1.FinalOutputSelection{Status: domainv1.FinalOutputSelectionStatus_FINAL_OUTPUT_SELECTION_STATUS_SELECTED}, Structured: &domainv1.StructuredResult{Status: domainv1.StructuredResultStatus_STRUCTURED_RESULT_STATUS_AMBIGUOUS}}, want: StateAmbiguous},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tree, run, _, _, _ := fixture(t)
			run.Result = tc.result
			receipt := EvaluateRun(InspectBinding("commission-1", tree, childID, contractID), run)
			want := tc.want
			if want == "" {
				want = StateUnknown
			}
			if receipt.ResultState != want || receipt.ReportValid != nil || receipt.GateEvidenceState != StateUnknown {
				t.Fatalf("result availability = %+v, want %s", receipt, want)
			}
		})
	}
}

func TestAmbiguousFinalOutputCannotBeReportedAsAvailable(t *testing.T) {
	tree, run, _, _, _ := fixture(t)
	run.Result.Selection.Status = domainv1.FinalOutputSelectionStatus_FINAL_OUTPUT_SELECTION_STATUS_AMBIGUOUS
	receipt := EvaluateRun(InspectBinding("commission-1", tree, childID, contractID), run)
	if receipt.ResultState != StateAmbiguous || receipt.ReportValid != nil {
		t.Fatalf("ambiguous final output = %+v", receipt)
	}
}

func TestValidAgentManagerStructuredValueWithInvalidReportIsNotConformance(t *testing.T) {
	tree, run, _, _, _ := fixture(t)
	run.Result.Structured.Value = []byte(`{"schema":"research-desk.child-result/v1","workstream":"stream"}`)
	receipt := EvaluateRun(InspectBinding("commission-1", tree, childID, contractID), run)
	if receipt.ResultState != StateAvailable || receipt.ReportValid == nil || *receipt.ReportValid || receipt.ConformanceState != StateUnknown {
		t.Fatalf("invalid report should remain explicit and unscored: %+v", receipt)
	}
}

func TestUnknownGateContractAllowsEmptyPartitionWithoutClaimingEvidence(t *testing.T) {
	raw, _, _ := contractFixture(t)
	var snapshot map[string]any
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	snapshot["quality_gates"] = map[string]any{"state": "unknown", "checks": []any{}}
	revision := map[string]any{}
	for _, key := range []string{"schema", "topic", "workstream", "source_model", "required_result", "quality_gates", "needed_by"} {
		revision[key] = snapshot[key]
	}
	snapshot["revision_sha256"] = canonicalDigest(revision)
	delete(snapshot, "snapshot_sha256")
	snapshot["snapshot_sha256"] = canonicalDigest(snapshot)
	contract, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(contract)
	parsed, err := ParseContract(contract, hex.EncodeToString(digest[:]))
	if err != nil {
		t.Fatal(err)
	}
	report, err := json.Marshal(Report{
		Schema: ReportSchema, ContractRevisionSHA256: parsed.RevisionSHA256, Workstream: parsed.Workstream,
		Partition: []GateTarget{}, DimensionArtifacts: []DimensionArtifactRef{{DimensionID: "dimension", Ref: ArtifactRefPrefix + artifactID, SHA256: string(repeat('b', 64))}},
		Artifacts: []ArtifactRef{{Ref: ArtifactRefPrefix + artifactID, SHA256: string(repeat('b', 64))}}, GateReceipts: []GateReceiptRef{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseReport(report, parsed); err != nil {
		t.Fatalf("unknown gates should not make an otherwise bound report malformed: %v", err)
	}
}

func TestParseContractRequiresScopedPinnedLandingDimensionRule(t *testing.T) {
	valid := &DimensionEvidenceRule{
		Schema: "research-desk.dimension-owner-rule/v1", Owner: "research-desk.landing", Version: "v1",
		Topic: "topic", Workstream: "stream", Role: "result", Path: "evidence/result.txt",
		VerifierPath: "topics/topic/work/stream/verify_landing.py", VerifierSHA256: string(repeat('d', 64)), RuleSHA256: string(repeat('e', 64)),
	}
	for _, tc := range []struct {
		name string
		edit func(*DimensionEvidenceRule)
		ok   bool
	}{{name: "valid", ok: true}, {name: "wrong owner", edit: func(r *DimensionEvidenceRule) { r.Owner = "filesystem" }},
		{name: "wrong scope", edit: func(r *DimensionEvidenceRule) { r.Workstream = "other" }},
		{name: "arbitrary verifier path", edit: func(r *DimensionEvidenceRule) { r.VerifierPath = "../../verify.py" }},
		{name: "traversing role path", edit: func(r *DimensionEvidenceRule) { r.Path = "../../etc/passwd" }},
		{name: "missing digest", edit: func(r *DimensionEvidenceRule) { r.RuleSHA256 = "bad" }}} {
		t.Run(tc.name, func(t *testing.T) {
			rule := *valid
			if tc.edit != nil {
				tc.edit(&rule)
			}
			raw, digest, _ := contractFixtureWithRule(t, &rule)
			_, err := ParseContract(raw, digest)
			if (err == nil) != tc.ok {
				t.Fatalf("ParseContract err=%v, want ok=%t", err, tc.ok)
			}
		})
	}
	legacy, digest, _ := contractFixture(t)
	if _, err := ParseContract(legacy, digest); err != nil {
		t.Fatalf("unbound legacy dimension should remain parseable and unknown: %v", err)
	}
	validRaw, _, _ := contractFixtureWithRule(t, valid)
	var content map[string]any
	if err := json.Unmarshal(validRaw, &content); err != nil {
		t.Fatal(err)
	}
	dimension := content["required_result"].(map[string]any)["dimensions"].([]any)[0].(map[string]any)
	dimension["evidence_rule"].(map[string]any)["untrusted_path"] = "/etc/passwd"
	extraRaw, err := json.Marshal(content)
	if err != nil {
		t.Fatal(err)
	}
	sha := sha256.Sum256(extraRaw)
	if _, err := ParseContract(extraRaw, hex.EncodeToString(sha[:])); err == nil || !strings.Contains(err.Error(), "unsupported field") {
		t.Fatalf("unknown nested evidence owner fields must be rejected, got %v", err)
	}
}

func TestDimensionEvidenceOutcomeRemainsSeparateFromGateAndProgress(t *testing.T) {
	rule := &DimensionEvidenceRule{
		Schema: "research-desk.dimension-owner-rule/v1", Owner: "research-desk.landing", Version: "v1",
		Topic: "topic", Workstream: "stream", Role: "result", Path: "evidence/result.txt",
		VerifierPath: "topics/topic/work/stream/verify_landing.py", VerifierSHA256: string(repeat('d', 64)), RuleSHA256: string(repeat('e', 64)),
	}
	raw, snapshotDigest, revision := contractFixtureWithRule(t, rule)
	receipt := Receipt{ContractRevisionSHA256: revision, contractBytes: raw,
		GateEvidenceState:   StateUnknown,
		SubmittedDimensions: []DimensionArtifactRef{{DimensionID: "dimension", Ref: ArtifactRefPrefix + artifactID, SHA256: string(repeat('b', 64))}}}
	verified := DimensionEvidenceVerification{DimensionID: "dimension", Ref: ArtifactRefPrefix + artifactID,
		SHA256: string(repeat('b', 64)), State: StateVerified, LandingResult: "passed"}
	if _, err := ParseContract(raw, snapshotDigest); err != nil {
		t.Fatal(err)
	}
	got := ApplyDimensionEvidenceVerifications(receipt, []DimensionEvidenceVerification{verified})
	if got.ConformanceState != StateVerified || got.GateEvidenceState != StateUnknown {
		t.Fatalf("landing dimension result should establish only required-result conformance: %+v", got)
	}
	verified.LandingResult = "failed"
	got = ApplyDimensionEvidenceVerifications(receipt, []DimensionEvidenceVerification{verified})
	if got.ConformanceState != StateFailed {
		t.Fatalf("verified failed landing should remain distinct from invalid evidence: %+v", got)
	}
	verified.State, verified.LandingResult = StateUnknown, ""
	got = ApplyDimensionEvidenceVerifications(receipt, []DimensionEvidenceVerification{verified})
	if got.ConformanceState != StateUnknown {
		t.Fatalf("unavailable owner should leave conformance unknown: %+v", got)
	}
	verified.State = StateInvalid
	got = ApplyDimensionEvidenceVerifications(receipt, []DimensionEvidenceVerification{verified})
	if got.ConformanceState != StateInvalid {
		t.Fatalf("contradictory evidence should be invalid: %+v", got)
	}
}

func TestDuplicateIdentityKeysAreRejectedAsAmbiguousJSON(t *testing.T) {
	_, _, _, _, revision := fixture(t)
	raw, _, _ := contractFixture(t)
	contract, err := ParseContract(raw, func() string { digest := sha256.Sum256(raw); return hex.EncodeToString(digest[:]) }())
	if err != nil {
		t.Fatal(err)
	}
	report, err := json.Marshal(Report{
		Schema: ReportSchema, ContractRevisionSHA256: revision, Workstream: contract.Workstream,
		Partition:          []GateTarget{{CheckID: "gate-1", Target: "target-a"}},
		DimensionArtifacts: []DimensionArtifactRef{{DimensionID: "dimension", Ref: ArtifactRefPrefix + artifactID, SHA256: string(repeat('b', 64))}},
		Artifacts:          []ArtifactRef{{Ref: ArtifactRefPrefix + artifactID, SHA256: string(repeat('b', 64))}}, GateReceipts: []GateReceiptRef{},
	})
	if err != nil {
		t.Fatal(err)
	}
	duplicateReport := strings.Replace(string(report), `"workstream":"stream"`, `"workstream":"stream","workstream":"other"`, 1)
	if _, err := ParseReport([]byte(duplicateReport), contract); err == nil || !strings.Contains(err.Error(), "duplicate object key") {
		t.Fatalf("duplicate report identity key accepted: %v", err)
	}
	duplicateContract := strings.Replace(string(raw), `"workstream":"stream"`, `"workstream":"stream","workstream":"other"`, 1)
	digest := sha256.Sum256([]byte(duplicateContract))
	if _, err := ParseContract([]byte(duplicateContract), hex.EncodeToString(digest[:])); err == nil || !strings.Contains(err.Error(), "duplicate object key") {
		t.Fatalf("duplicate contract identity key accepted: %v", err)
	}
}

func TestPartialReportSeparatesPartitionEvidenceFromPlannedCoverage(t *testing.T) {
	tree, run, _, _, revision := fixture(t, "target-b", "target-c")
	bound := InspectBinding("commission-1", tree, childID, contractID)
	r := EvaluateRun(bound, run)
	if r.ReportValid == nil || !*r.ReportValid || len(r.SubmittedPairs) != 1 {
		t.Fatalf("partial report rejected or expanded: %+v", r)
	}
	ref := r.SubmittedGateReceipts[0]
	check := GateReceiptVerification{CheckID: ref.CheckID, Target: ref.Target, Ref: ref.Ref, SHA256: ref.SHA256, ContractRevisionSHA256: revision, State: StateVerified, Result: "pass"}
	got := ApplyGateReceiptVerifications(r, []GateReceiptVerification{check})
	if got.GateEvidenceState != StateVerified || !containsReason(got.Reasons, `planned_gate_not_in_partition check_id="gate-1" target="target-b"`) || !containsReason(got.Reasons, `planned_gate_not_in_partition check_id="gate-1" target="target-c"`) {
		t.Fatalf("partial verified partition = %+v", got)
	}
	var report Report
	if err := json.Unmarshal(run.Result.Structured.Value, &report); err != nil {
		t.Fatal(err)
	}
	report.Partition = append(report.Partition, GateTarget{CheckID: "gate-1", Target: "target-b"})
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	run.Result.Structured.Value = raw
	got = ApplyGateReceiptVerifications(EvaluateRun(bound, run), []GateReceiptVerification{check})
	if got.GateEvidenceState != StateUnknown || !containsReason(got.Reasons, `gate_receipt_missing check_id="gate-1" target="target-b"`) {
		t.Fatalf("missing reference = %+v", got)
	}
}

func TestRepairCannotPresentPriorReportAsCurrent(t *testing.T) {
	tree, run, _, _, _ := fixture(t)
	bound := InspectBinding("commission-1", tree, childID, contractID)
	for _, status := range []domainv1.RunStatus{domainv1.RunStatus_RUN_STATUS_RUNNING, domainv1.RunStatus_RUN_STATUS_PARKED, domainv1.RunStatus_RUN_STATUS_UNKNOWN, domainv1.RunStatus_RUN_STATUS_UNSPECIFIED} {
		run.Status = status
		got := EvaluateRun(bound, run)
		if got.ReportValid != nil || got.ResultState != StateUnknown || len(got.SubmittedPairs) != 0 {
			t.Fatalf("%s presented a historical report: %+v", status, got)
		}
	}
	run.Status = domainv1.RunStatus_RUN_STATUS_FAILED
	got := EvaluateRun(bound, run)
	if got.ReportValid == nil || !*got.ReportValid || !strings.Contains(strings.Join(got.Reasons, " "), "child_attempt_incomplete_retained_evidence_only") {
		t.Fatalf("lost retained evidence or failure: %+v", got)
	}
}
