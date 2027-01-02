package pipeline

import (
	"path/filepath"
	"strings"
	"testing"

	"scenario-to-desktop-api/generation"
)

func TestActualOnboardingLicenseProvenanceBlocksPublicButAllowsPrivatePreviewReport(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	stage := NewPreflightStage(WithBundleabilityChecker(generation.NewAnalyzer(repoRoot)))
	public := &PipelineConfig{ScenarioName: "vrooli-onboarding", Publish: true}
	result := stage.Execute(t.Context(), &StageInput{Config: public})
	if result.Status != StatusFailed || result.Error == "" || !strings.Contains(result.Error, "license provenance") {
		t.Fatalf("public release accepted missing/conflicting terms: %#v", result)
	}
	if !strings.Contains(result.Error, "missing") || !strings.Contains(result.Error, "LICENSE") {
		t.Fatalf("public failure did not report truthful provenance evidence: %q", result.Error)
	}

	private := &PipelineConfig{ScenarioName: "vrooli-onboarding", LocationMode: "staging", ArtifactTrustMode: "development-local"}
	privateResult := newStageResult(StagePreflight, NewRealTimeProvider())
	if failed := stage.checkLicenseProvenance(&StageInput{Config: private}, privateResult); failed {
		t.Fatal("private unsigned preview was blocked by missing license provenance")
	}
	joined := strings.Join(privateResult.Logs, "\n")
	if !strings.Contains(joined, "Private unsigned preview license provenance is missing") {
		t.Fatalf("private preview did not report provenance: %s", joined)
	}
}

type licenseAnalyzer struct {
	provenance *generation.LicenseProvenance
}

func (a licenseAnalyzer) AnalyzeScenario(string) (*generation.ScenarioMetadata, error) {
	return &generation.ScenarioMetadata{Name: "demo", HasUI: true, LicenseProvenance: a.provenance}, nil
}
func (licenseAnalyzer) ValidateScenarioForDesktop(string) error { return nil }
func (licenseAnalyzer) CreateDesktopConfigFromMetadata(*generation.ScenarioMetadata, string) (*generation.DesktopConfig, error) {
	return &generation.DesktopConfig{}, nil
}

func TestGenerateStageGuardsPublicTermsAndReportsPrivatePreview(t *testing.T) {
	ambiguous := &generation.LicenseProvenance{Status: generation.LicenseProvenanceAmbiguous, Reason: "conflicting explicit publisher license declarations: MIT, Apache-2.0"}
	stage := NewGenerateStage(WithScenarioAnalyzer(licenseAnalyzer{provenance: ambiguous}))
	publicResult := newStageResult(StageGenerate, NewRealTimeProvider())
	if _, err := stage.analyzeScenario(&StageInput{Config: &PipelineConfig{ScenarioName: "demo", Sign: boolPtr(true)}}, publicResult); err == nil || !strings.Contains(publicResult.Error, "ambiguous") {
		t.Fatalf("public generation accepted conflicting terms: %#v", publicResult)
	}
	privateResult := newStageResult(StageGenerate, NewRealTimeProvider())
	if _, err := stage.analyzeScenario(&StageInput{Config: &PipelineConfig{ScenarioName: "demo", LocationMode: "staging", ArtifactTrustMode: "development-local"}}, privateResult); err != nil {
		t.Fatalf("private unsigned preview blocked: %v", err)
	}
	if !strings.Contains(strings.Join(privateResult.Logs, "\n"), "Private unsigned preview license provenance is ambiguous") {
		t.Fatalf("private preview did not report ambiguity: %v", privateResult.Logs)
	}
}
