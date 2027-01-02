package generation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeLicenseScenario(t *testing.T, root, name, service, uiPackage string, license *string) string {
	t.Helper()
	scenario := filepath.Join(root, "scenarios", name)
	if err := os.MkdirAll(filepath.Join(scenario, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scenario, ".vrooli", "service.json"), []byte(service), 0o600); err != nil {
		t.Fatal(err)
	}
	if uiPackage != "" {
		if err := os.MkdirAll(filepath.Join(scenario, "ui"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(scenario, "ui", "package.json"), []byte(uiPackage), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if license != nil {
		if err := os.WriteFile(filepath.Join(scenario, "LICENSE"), []byte(*license), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return scenario
}

func TestScenarioLicenseProvenanceReportsMissingWithoutAssumingMIT(t *testing.T) {
	root := t.TempDir()
	writeLicenseScenario(t, root, "absent", `{"service":{"name":"absent"}}`, `{"name":"absent-ui"}`, nil)
	metadata, err := NewAnalyzer(root).AnalyzeScenario("absent")
	if err != nil {
		t.Fatal(err)
	}
	if metadata.License != "" {
		t.Fatalf("absent declaration was assigned %q", metadata.License)
	}
	if metadata.LicenseProvenance == nil || metadata.LicenseProvenance.Status != LicenseProvenanceMissing || metadata.LicenseProvenance.Notice != nil {
		t.Fatalf("provenance = %#v", metadata.LicenseProvenance)
	}
	metadata.HasUI = true
	cfg, err := NewAnalyzer(root).CreateDesktopConfigFromMetadata(metadata, "basic")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.License != "" || cfg.LicenseText != "" || cfg.LicenseProvenance == nil || cfg.LicenseProvenance.Status != LicenseProvenanceMissing {
		t.Fatalf("config invented license terms: %#v", cfg)
	}
}

func TestScenarioLicenseProvenanceMatchedAmbiguousChangedAndPlaceholder(t *testing.T) {
	notice := "Example publisher\nExample terms for the synthetic desktop test.\n"
	root := t.TempDir()
	writeLicenseScenario(t, root, "matched", `{"service":{"name":"matched","license":"TEST"}}`, `{"name":"matched-ui","license":"TEST"}`, &notice)
	metadata, err := NewAnalyzer(root).AnalyzeScenario("matched")
	if err != nil {
		t.Fatal(err)
	}
	provenance := metadata.LicenseProvenance
	sum := sha256.Sum256([]byte(notice))
	wantSHA := "sha256:" + hex.EncodeToString(sum[:])
	if metadata.License != "TEST" || provenance == nil || provenance.Status != LicenseProvenanceMatched ||
		provenance.Notice == nil || provenance.Notice.SHA256 != wantSHA || provenance.Notice.Origin != "scenarios/matched/LICENSE" || len(provenance.Declarations) != 2 {
		t.Fatalf("matched provenance = %#v", provenance)
	}
	metadata.HasUI = true
	cfg, err := NewAnalyzer(root).CreateDesktopConfigFromMetadata(metadata, "basic")
	if err != nil || cfg.License != "TEST" || cfg.LicenseText != notice || !cfg.LicenseProvenance.Matched() {
		t.Fatalf("matched config = %#v err %v", cfg, err)
	}

	changed := "Replacement publisher\nReplacement terms for the synthetic desktop test.\n"
	if err := os.WriteFile(filepath.Join(root, "scenarios", "matched", "LICENSE"), []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = NewAnalyzer(root).CreateDesktopConfigFromMetadata(metadata, "basic")
	if err != nil || cfg.LicenseText != "" || cfg.LicenseProvenance.Status != LicenseProvenanceInvalid || cfg.LicenseProvenance.Notice == nil || cfg.LicenseProvenance.Notice.SHA256 == wantSHA || !strings.Contains(cfg.LicenseProvenance.Reason, "changed") {
		t.Fatalf("changed notice was not rejected: %#v err %v", cfg.LicenseProvenance, err)
	}

	writeLicenseScenario(t, root, "ambiguous", `{"service":{"name":"ambiguous","license":"MIT"}}`, `{"name":"ambiguous-ui","license":"Apache-2.0"}`, &notice)
	metadata, err = NewAnalyzer(root).AnalyzeScenario("ambiguous")
	if err != nil {
		t.Fatal(err)
	}
	if metadata.License != "" || metadata.LicenseProvenance == nil || metadata.LicenseProvenance.Status != LicenseProvenanceAmbiguous {
		t.Fatalf("conflicting declarations = %#v", metadata)
	}
	metadata.HasUI = true
	cfg, err = NewAnalyzer(root).CreateDesktopConfigFromMetadata(metadata, "basic")
	if err != nil || cfg.License != "" || cfg.LicenseText != "" || cfg.LicenseProvenance.Status != LicenseProvenanceAmbiguous {
		t.Fatalf("ambiguous config = %#v err %v", cfg, err)
	}

	placeholder := "MIT\n"
	writeLicenseScenario(t, root, "placeholder", `{"service":{"name":"placeholder","license":"MIT"}}`, "", &placeholder)
	metadata, err = NewAnalyzer(root).AnalyzeScenario("placeholder")
	if err != nil {
		t.Fatal(err)
	}
	if metadata.LicenseProvenance.Status != LicenseProvenanceInvalid {
		t.Fatalf("placeholder status = %#v", metadata.LicenseProvenance)
	}
	metadata.HasUI = true
	cfg, err = NewAnalyzer(root).CreateDesktopConfigFromMetadata(metadata, "basic")
	if err != nil || cfg.LicenseText != "" {
		t.Fatalf("placeholder terms were presented: %#v err %v", cfg, err)
	}
}

func TestScenarioLicenseProvenanceRejectsLinksAndBorrowingRootLicense(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside-LICENSE")
	if err := os.WriteFile(outside, []byte("Outside terms for the synthetic test.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	scenario := writeLicenseScenario(t, root, "linked", `{"service":{"name":"linked","license":"TEST"}}`, "", nil)
	if err := os.Symlink(outside, filepath.Join(scenario, "LICENSE")); err != nil {
		t.Fatal(err)
	}
	metadata, err := NewAnalyzer(root).AnalyzeScenario("linked")
	if err != nil || metadata.LicenseProvenance.Status != LicenseProvenanceInvalid || metadata.LicenseProvenance.Notice != nil {
		t.Fatalf("linked LICENSE = %#v err %v", metadata.LicenseProvenance, err)
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	actual, err := NewAnalyzer(repoRoot).AnalyzeScenario("vrooli-onboarding")
	if err != nil {
		t.Fatal(err)
	}
	if actual.License != "MIT" || actual.LicenseProvenance == nil || actual.LicenseProvenance.Status != LicenseProvenanceMissing || actual.LicenseProvenance.Notice != nil {
		t.Fatalf("actual onboarding provenance = %#v", actual.LicenseProvenance)
	}
	rootLicense, err := os.ReadFile(filepath.Join(repoRoot, "LICENSE"))
	if err != nil || !strings.Contains(string(rootLicense), "GNU AFFERO GENERAL PUBLIC LICENSE") {
		t.Fatalf("unexpected repository root LICENSE fixture: %v", err)
	}
	actual.HasUI = true
	cfg, err := NewAnalyzer(repoRoot).CreateDesktopConfigFromMetadata(actual, "basic")
	if err != nil || cfg.LicenseText != "" || cfg.LicenseProvenance.Status != LicenseProvenanceMissing {
		t.Fatalf("actual onboarding config borrowed root terms: %#v err %v", cfg, err)
	}
}

func TestPreviewReportsMissingLicenseProvenanceWithoutBlockingPrivatePreview(t *testing.T) {
	root := t.TempDir()
	writeLicenseScenario(t, root, "demo", `{"service":{"name":"demo","displayName":"Demo Studio"}}`, "", nil)
	rec := previewRequest(previewTestRouter(root), "/api/v1/desktop/preview?scenario=demo")
	if rec.Code != http.StatusOK {
		t.Fatalf("missing-license preview status = %d %s", rec.Code, rec.Body.String())
	}
	var preview desktopPreviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.License != "" || preview.LicenseProvenance == nil || preview.LicenseProvenance.Status != LicenseProvenanceMissing {
		t.Fatalf("preview hid missing provenance: %#v", preview)
	}
}
