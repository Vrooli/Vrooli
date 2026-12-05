package variantcatalog

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

func TestPromoteAndRollback(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "catalog", "variants.json"))
	if err != nil {
		t.Fatal(err)
	}
	store.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	first := testVariant("variant-1", "code.local")
	if _, err := store.Promote(first); err != nil {
		t.Fatalf("promote first: %v", err)
	}
	current, ok, err := store.Current("code.local")
	if err != nil || !ok || current.ID != "variant-1" {
		t.Fatalf("current = %+v, %t, %v", current, ok, err)
	}
	second := testVariant("variant-2", "code.local")
	if _, err := store.Promote(second); err != nil {
		t.Fatalf("promote second: %v", err)
	}
	current, ok, err = store.Current("code.local")
	if err != nil || !ok || current.ID != "variant-2" || current.Previous != "variant-1" {
		t.Fatalf("second current = %+v, %t, %v", current, ok, err)
	}
	if _, err := store.Promote(second); err == nil {
		t.Fatal("duplicate promotion was accepted")
	}
	index, err := store.Rollback("code.local", "quality regression")
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if index.Roles["code.local"] != "variant-1" {
		t.Fatalf("rollback did not restore variant-1: %+v", index.Roles)
	}
	if len(index.Rollbacks) != 1 || index.Rollbacks[0].From != "variant-2" || index.Rollbacks[0].To != "variant-1" {
		t.Fatalf("rollback receipt = %+v", index.Rollbacks)
	}
	if index.Variants["variant-2"].State != "rolled_back" {
		t.Fatalf("rolled-back variant state = %s", index.Variants["variant-2"].State)
	}
	if _, err := store.Rollback("code.local", "again"); err == nil {
		t.Fatal("second rollback without a previous variant was accepted")
	}
	list, err := store.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %d, %v", len(list), err)
	}
}

func TestVariantValidationRejectsMismatchedJob(t *testing.T) {
	variant := testVariant("variant-1", "code.local")
	variant.Evaluation.JobID = "other-job"
	if err := ValidateVariant(variant); err == nil {
		t.Fatal("mismatched evaluation job was accepted")
	}
}

func TestVariantValidationRequiresRuntime(t *testing.T) {
	variant := testVariant("variant-1", "code.local")
	variant.RuntimeTargets = nil
	if err := ValidateVariant(variant); err == nil {
		t.Fatal("variant without a runtime target was accepted")
	}
}

func testVariant(id, role string) Variant {
	rights := modelvariant.RightsPin{
		Ref: "/tmp/rights.json", SHA256: strings.Repeat("a", 64), License: "Apache-2.0",
		Classification: "unrestricted", Uses: []modelvariant.RightsUse{modelvariant.UseLocalInference},
	}
	return Variant{
		ID: id, JobID: "job-" + id, PlanSHA256: strings.Repeat("b", 64),
		ExperimentID: "exp-1", ArmID: id, Role: role, Recipe: "lora-sft",
		Artifact: modelvariant.ArtifactPin{
			ModelID: "model-" + id, Source: "model-forge://exp-1/" + id, Revision: strings.Repeat("c", 64),
			Format: "safetensors",
			Files:  []modelvariant.FilePin{{Path: "/tmp/" + id + ".safetensors", SHA256: strings.Repeat("d", 64), Bytes: 1024}},
			Rights: rights,
		},
		Evaluation: modelvariant.EvaluationResult{
			Schema: modelvariant.EvaluationSchema, JobID: "job-" + id, SuiteID: "suite", SuiteRevision: strings.Repeat("e", 40),
			CaseManifestSHA: strings.Repeat("f", 64), Split: "heldout", GraderRevision: strings.Repeat("1", 40),
			BaseDigest: strings.Repeat("2", 64), CandidateDigest: strings.Repeat("3", 64),
			BaseMetrics: map[string]float64{"pass_rate": 0.5}, CandidateMetrics: map[string]float64{"pass_rate": 0.8},
			Decision: "pass", RecordedAt: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
		},
		RuntimeTargets: []modelvariant.RuntimePin{{Name: "ollama", Format: "safetensors", Serving: true}},
	}
}
