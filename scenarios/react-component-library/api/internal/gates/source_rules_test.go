package gates

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"react-component-library/internal/librarywalk"
)

func sourceRulesRepoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	return root
}

func TestSourceTextRulesMatchRegistryCalibrationPairs(t *testing.T) {
	root := sourceRulesRepoRoot(t)
	require.Len(t, sourceTextRules, 9)
	for _, rule := range sourceTextRules {
		t.Run(rule.ID, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(root, "packages", "design-floors", "catalog", "calibration", rule.Calibration))
			require.NoError(t, err)
			var calibration struct {
				Rule   string `json:"rule"`
				Broken struct {
					Input struct {
						SourceText string `json:"sourceText"`
					} `json:"input"`
					Expected string `json:"expected"`
				} `json:"broken"`
				Clean struct {
					Input struct {
						SourceText string `json:"sourceText"`
					} `json:"input"`
					Expected string `json:"expected"`
				} `json:"clean"`
			}
			require.NoError(t, json.Unmarshal(data, &calibration))
			require.Equal(t, rule.ID, calibration.Rule)
			require.NotEmpty(t, calibration.Broken.Input.SourceText)
			require.NotEmpty(t, calibration.Clean.Input.SourceText)
			threshold, err := decodeSourceTextThreshold(rule)
			require.NoError(t, err)
			extension := threshold.Extensions[0]
			broken, err := sourceRuleMatches(rule, threshold, []byte(calibration.Broken.Input.SourceText), extension)
			require.NoError(t, err)
			clean, err := sourceRuleMatches(rule, threshold, []byte(calibration.Clean.Input.SourceText), extension)
			require.NoError(t, err)
			require.NotEmpty(t, broken, "broken fixture must trigger %s on %s", rule.ID, extension)
			require.Empty(t, clean, "clean fixture must pass %s on %s", rule.ID, extension)
			require.Equal(t, "warn", calibration.Broken.Expected)
			require.Equal(t, "pass", calibration.Clean.Expected)
			severity, blocking := sourceRuleSeverity(rule.Severity)
			if blocking {
				require.Equal(t, "fail", calibration.Broken.Expected)
			} else if severity == FindingSeverityWarning {
				require.Equal(t, "warn", calibration.Broken.Expected)
			} else {
				t.Fatalf("calibration has no declared verdict for severity %q", rule.Severity)
			}
		})
	}
}

func TestValidateSourceRulesRunsGeneratedRuleAgainstScopedAsset(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "Button", "component.json")
	source := filepath.Join(filepath.Dir(manifest), "versions", "1.0.0", "Button.css")
	require.NoError(t, os.MkdirAll(filepath.Dir(source), 0o755))
	require.NoError(t, os.WriteFile(manifest, []byte(`{"catalogId":"components.button"}`), 0o644))
	require.NoError(t, os.WriteFile(source, []byte(".button {\n  transition: all 180ms ease;\n}\n"), 0o644))
	result, err := ValidateSourceTextRules(Scope{Root: root, Assets: []string{"components.button"}, Set: librarywalk.Set{Files: []string{source}}})
	require.NoError(t, err)
	require.Equal(t, 1, result.Inspected)
	require.Len(t, result.Findings, 1)
	require.Equal(t, "catalog.source_rule.transition-all", result.Findings[0].Code)
	require.Equal(t, "components.button", result.Findings[0].AssetID)
	require.Equal(t, 2, result.Findings[0].Line)
	require.Equal(t, FindingSeverityWarning, result.Findings[0].Severity)
	require.False(t, result.Findings[0].Blocking)
}

func TestGenericCopyIgnoresCommentsAndFindsVisibleCTAStrings(t *testing.T) {
	phraseRule := SourceTextRule{ID: "generic-cta-copy", Severity: "warning"}
	threshold := sourceTextThreshold{Operation: "generic-copy", Phrases: []string{"Get started"}}
	clean, err := sourceRuleMatches(phraseRule, threshold, []byte("// <button>Get started</button>\nconst label = \"Choose a plan\";"), ".tsx")
	require.NoError(t, err)
	require.Empty(t, clean, "comments do not create user-facing copy findings")
	broken, err := sourceRuleMatches(phraseRule, threshold, []byte("<button>Get started</button>"), ".tsx")
	require.NoError(t, err)
	require.Len(t, broken, 1)
}

func TestSourceTextRulesPublishPerAssetCountsForActiveLibrarySources(t *testing.T) {
	root := sourceRulesRepoRoot(t)
	result, err := ValidateSourceTextRules(Scope{Root: root})
	require.NoError(t, err)
	require.Greater(t, result.Inspected, 0)
	counts := make(map[string]map[string]int)
	for _, finding := range result.Findings {
		assetCounts := counts[finding.AssetID]
		if assetCounts == nil {
			assetCounts = make(map[string]int, len(sourceTextRules))
			for _, rule := range sourceTextRules {
				assetCounts[rule.ID] = 0
			}
			counts[finding.AssetID] = assetCounts
		}
		ruleID := strings.TrimPrefix(finding.Code, "catalog.source_rule.")
		require.Contains(t, assetCounts, ruleID)
		assetCounts[ruleID]++
	}
	encoded, err := json.Marshal(struct {
		ScannedFiles       int                       `json:"scannedFiles"`
		ScannedAssets      int                       `json:"scannedAssets"`
		ZeroFindingAssets  int                       `json:"zeroFindingAssets"`
		AssetsWithFindings map[string]map[string]int `json:"assetsWithFindings"`
	}{ScannedFiles: result.Inspected, ScannedAssets: len(result.InspectedAssets), ZeroFindingAssets: len(result.InspectedAssets) - len(counts), AssetsWithFindings: counts})
	require.NoError(t, err)
	t.Logf("source-rule per-asset occurrence counts (omitted assets have zero for all eight rules): %s", encoded)
}
