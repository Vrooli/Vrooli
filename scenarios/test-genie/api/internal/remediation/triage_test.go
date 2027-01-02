package remediation

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"test-genie/internal/orchestrator"
	sharedruns "test-genie/internal/shared/runs"

	architecturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/architecture/v1"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestResolveTriagePreservesBoundUnboundAndUnknown(t *testing.T) {
	owner := &TriageOwner{SkillID: "scenario-skill", MemberRef: "scenario/member", ProfileKey: "scenario/triage", RoleRef: "code.smart"}
	tests := []struct {
		name        string
		declaration *TriageDeclaration
		validation  *TriageValidation
		want        string
	}{
		{name: "legacy evidence", want: TriageStatusUnknown},
		{name: "explicit unbound", declaration: &TriageDeclaration{SchemaVersion: TriageBindingV1}, want: TriageStatusUnbound},
		{name: "declared but unchecked", declaration: &TriageDeclaration{SchemaVersion: TriageBindingV1, Owner: owner}, want: TriageStatusUnknown},
		{name: "owner validated", declaration: &TriageDeclaration{SchemaVersion: TriageBindingV1, Owner: owner}, validation: &TriageValidation{Status: TriageStatusBound, Source: "agent-manager-profile-validation"}, want: TriageStatusBound},
		{name: "owner rejected", declaration: &TriageDeclaration{SchemaVersion: TriageBindingV1, Owner: owner}, validation: &TriageValidation{Status: TriageStatusUnbound, Source: "agent-manager-profile-validation", Reason: "profile belongs to another scenario"}, want: TriageStatusUnbound},
		{name: "inconclusive owner check", declaration: &TriageDeclaration{SchemaVersion: TriageBindingV1, Owner: owner}, validation: &TriageValidation{Status: "pending", Reason: "catalog unavailable"}, want: TriageStatusUnknown},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveTriage(tc.declaration, "unit", "finding.code", tc.validation)
			if got.Status != tc.want {
				t.Fatalf("status = %q, want %q: %+v", got.Status, tc.want, got)
			}
			if tc.declaration != nil && got.SchemaVersion != tc.declaration.SchemaVersion {
				t.Fatalf("schema version = %q, want %q", got.SchemaVersion, tc.declaration.SchemaVersion)
			}
			if got.Provenance.Source == "" || got.Provenance.Phase != "unit" || got.Provenance.FindingCode != "finding.code" {
				t.Fatalf("provenance = %+v", got.Provenance)
			}
			if tc.validation != nil && tc.validation.Source != "" && got.Provenance.Validation != tc.validation.Source {
				t.Fatalf("validation provenance = %+v", got.Provenance)
			}
		})
	}
}

func TestEvidenceFromExecutionCarriesBindingProvenanceToImmutablePlan(t *testing.T) {
	result := &orchestrator.SuiteExecutionResult{
		ExecutionID: uuid.MustParse("00000000-0000-0000-0000-000000000001"), RunID: "run-1", ScenarioName: "demo", CompletedAt: time.Now().UTC(),
		Phases: []orchestrator.PhaseExecutionResult{{
			Name: "unit", Status: "failed",
			Findings: []*architecturev1.ArchitectureFinding{{StableId: "afid:bound", Code: "bound.code"}, {StableId: "afid:unbound", Code: "unbound.code"}, {StableId: "afid:legacy", Code: "legacy.code"}},
			Assessment: &commonv1.MaturityAssessment{Findings: []*commonv1.AssessmentFinding{
				{Code: "bound.code", Maturity: &commonv1.FindingMaturity{TriageBinding: &commonv1.FindingTriageBinding{SchemaVersion: TriageBindingV1, Owner: &commonv1.FindingTriageOwner{SkillId: "demo-skill", ProfileKey: "demo/triage", RoleRef: "code.smart"}}}},
				{Code: "unbound.code", Maturity: &commonv1.FindingMaturity{TriageBinding: &commonv1.FindingTriageBinding{SchemaVersion: TriageBindingV1}}},
			}},
		}},
	}
	snapshot, err := sharedruns.NewDescriptorSnapshot([]sharedruns.PhaseDescriptorSnapshot{{Phase: "unit"}})
	if err != nil {
		t.Fatal(err)
	}
	evidence := EvidenceFromExecution("execution-1", result, &snapshot, nil)
	plan := BuildPlan(evidence)
	if len(plan.Findings) != 3 {
		t.Fatalf("findings = %d, want legacy findings retained: %+v", len(plan.Findings), plan)
	}
	want := map[string]string{"afid:bound": TriageStatusUnknown, "afid:unbound": TriageStatusUnbound, "afid:legacy": TriageStatusUnknown}
	for _, finding := range plan.Findings {
		if finding.Triage.Status != want[finding.StableID] {
			t.Errorf("%s status = %q, want %q", finding.StableID, finding.Triage.Status, want[finding.StableID])
		}
		if finding.Triage.Provenance.Phase != "unit" || finding.Triage.Provenance.FindingCode != finding.Code {
			t.Errorf("%s provenance = %+v", finding.StableID, finding.Triage.Provenance)
		}
	}
	var bound Finding
	for _, finding := range plan.Findings {
		if finding.StableID == "afid:bound" {
			bound = finding
		}
	}
	if bound.Triage.Owner == nil || bound.Triage.Owner.ProfileKey != "demo/triage" || bound.Triage.Owner.RoleRef != "code.smart" {
		t.Fatalf("source owner refs not retained: %+v", bound.Triage)
	}
	changed := plan
	changed.Findings = append([]Finding(nil), plan.Findings...)
	for i := range changed.Findings {
		if changed.Findings[i].StableID == "afid:bound" {
			changed.Findings[i].Triage.Status = TriageStatusBound
			changed.Findings[i].Triage.Provenance.Validation = "agent-manager-profile-validation"
		}
	}
	if sourceHash(plan) == sourceHash(changed) {
		t.Fatal("source hash did not include triage resolution/provenance")
	}
}

func TestFilterPlanByTriageStatusQueriesFindingsWithoutLosingUnknowns(t *testing.T) {
	plan := BuildPlan(Evidence{SourceExecutionID: "e", SourceRunID: "r", Scenario: "demo", CompletedAt: time.Now(), Phases: []Phase{{Name: "unit"}}, Findings: []Finding{
		{StableID: "bound", Phase: "unit", Triage: TriageResolution{Status: TriageStatusBound}},
		{StableID: "unbound", Phase: "unit", Triage: TriageResolution{Status: TriageStatusUnbound}},
		{StableID: "unknown", Phase: "unit", Triage: TriageResolution{Status: TriageStatusUnknown}},
	}})
	filtered, err := FilterPlanByTriageStatus(plan, TriageStatusUnknown)
	if err != nil || len(filtered.Findings) != 1 || filtered.Findings[0].StableID != "unknown" {
		t.Fatalf("unknown query = %+v, %v", filtered, err)
	}
	if len(plan.Findings) != 3 {
		t.Fatalf("query mutated source plan: %+v", plan.Findings)
	}
	if _, err := FilterPlanByTriageStatus(plan, "invalid"); err == nil {
		t.Fatal("invalid status query accepted")
	}
}

func TestBuildPlanMakesConflictingDuplicateOwnershipUnknown(t *testing.T) {
	plan := BuildPlan(Evidence{SourceExecutionID: "e", SourceRunID: "r", Scenario: "demo", CompletedAt: time.Now(), Phases: []Phase{{Name: "unit"}}, Findings: []Finding{
		{StableID: "same", Phase: "unit", Triage: TriageResolution{Status: TriageStatusBound, Owner: &TriageOwner{RoleRef: "code.default"}}},
		{StableID: "same", Phase: "unit", Triage: TriageResolution{Status: TriageStatusUnknown, Reason: "legacy occurrence"}},
	}})
	if len(plan.Findings) != 1 || plan.Findings[0].Triage.Status != TriageStatusUnknown {
		t.Fatalf("conflicting duplicate triage was overstated: %+v", plan.Findings)
	}
}

func TestMergeTriageTreatsSchemaVersionConflictAsUnknown(t *testing.T) {
	merged := mergeTriage(
		TriageResolution{Status: TriageStatusUnknown, SchemaVersion: TriageBindingV1, Reason: "unchecked"},
		TriageResolution{Status: TriageStatusUnknown, SchemaVersion: "finding-triage/v2", Reason: "unchecked"},
	)
	if merged.Status != TriageStatusUnknown || merged.Reason != "duplicate stable finding has conflicting triage evidence" {
		t.Fatalf("merge = %+v, want conflicting evidence retained as unknown", merged)
	}
}
