package validation

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"workflow-health/internal/testutil"

	"github.com/stretchr/testify/require"
)

func TestEngineFindsWorkflowMaturityGates(t *testing.T) {
	root := makeValidationFixture(t)

	report, err := NewEngine().ValidateScenario(t.Context(), "", root)
	require.NoError(t, err)
	require.Equal(t, "sample-scenario", report.Scenario)

	codes := findingCodes(report.Findings)
	require.Contains(t, codes, CodeRegistryStale)
	require.Contains(t, codes, CodeMetadataIncomplete)
	require.Contains(t, codes, CodeRequirementUnlinked)
	require.Contains(t, codes, CodeSelectorUnregistered)
	require.Contains(t, codes, CodeSubflowUnresolved)
	require.Contains(t, codes, CodeSchemaInvalid)
	require.Contains(t, codes, CodeResetLegacy)
	require.Contains(t, codes, CodeMutatingSafety)
	require.Contains(t, codes, CodeSeedMissing)
	require.NotContains(t, codes, CodeSurfaceAbsent)

	for _, f := range report.Findings {
		require.NotEmpty(t, f.Title)
		require.NotEmpty(t, f.Description)
		require.NotEmpty(t, f.Remediation)
		require.NotEmpty(t, f.Severity)
	}
}

func TestEngineAllowsSelectorsDeclaredByExperienceBindings(t *testing.T) {
	root := makeValidationFixture(t)
	profile := &readinessProfile{Pages: []readinessPage{{Regions: []readinessRegion{{}}}}}
	profile.Pages[0].Regions[0].Binding.Selector = "[data-testid='project-list']"
	engine := NewEngine()
	var requestedPath string
	engine.ReadinessFetcher = func(_ context.Context, _, scenarioPath string) (*readinessProfile, error) {
		requestedPath = scenarioPath
		return profile, nil
	}

	report, err := engine.ValidateScenario(t.Context(), "", root)
	require.NoError(t, err)
	require.NotContains(t, findingCodes(report.Findings), CodeSelectorUnregistered)
	// The profile is compiled from the validated scenario's own directory, so an
	// isolated workspace never resolves against the host repository.
	require.Equal(t, report.TargetPath, requestedPath)
}

func TestBuildMaturityAssessmentUsesWorkflowSpec(t *testing.T) {
	root := makeValidationFixture(t)
	report, err := NewEngine().ValidateScenario(t.Context(), "", root)
	require.NoError(t, err)

	spec, err := LoadSpec(filepath.Join(repoRootFromTest(t), "scenarios", "workflow-health"))
	require.NoError(t, err)
	assessment, err := BuildMaturityAssessment(report.Scenario, report.Findings, *spec)
	require.NoError(t, err)

	require.Equal(t, "workflow-health", assessment.Provider)
	require.Equal(t, "workflow", assessment.Phase)
	require.NotEmpty(t, assessment.Findings)
	require.NotEmpty(t, assessment.Local.GetCurrentLevel())
}

func TestFixRegistryPreviewsAndAppliesMechanicalWorkflowFixes(t *testing.T) {
	root := makeValidationFixture(t)
	registry := NewFixRegistry()

	candidates, err := registry.Preview(root, []string{CodeRegistryStale, CodeMetadataIncomplete, CodeExecutionModeInvalid, CodeResetLegacy})
	require.NoError(t, err)
	require.NotEmpty(t, candidates)
	require.True(t, registry.CanFix(root, CodeResetLegacy, "bas/cases/02-admin/delete-project.json"))

	byRule := map[string]int{}
	for _, candidate := range candidates {
		byRule[candidate.RuleID]++
		require.NotEmpty(t, candidate.FilePath)
		require.NotEqual(t, candidate.Before, candidate.After)
	}
	require.Positive(t, byRule[CodeRegistryStale])
	require.Positive(t, byRule[CodeMetadataIncomplete])
	require.Positive(t, byRule[CodeExecutionModeInvalid])
	require.Positive(t, byRule[CodeResetLegacy])

	applied, err := registry.Apply(root, []string{CodeResetLegacy})
	require.NoError(t, err)
	require.Len(t, applied, 1)
	require.True(t, applied[0].Applied)

	repreview, err := registry.Preview(root, []string{CodeResetLegacy})
	require.NoError(t, err)
	require.Empty(t, repreview)
}

func TestFixRegistryRebuildsRegistryFromCatalogedCases(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sample-scenario")
	testutil.WriteJSONFixture(t, filepath.Join(root, "bas", "registry.json"), map[string]any{
		"scenario":     "sample-scenario",
		"generated_at": "2026-07-02T12:00:00Z",
		"metadata":     map[string]any{"execution_mode": "observer"},
		"playbooks":    []map[string]any{},
	})
	testutil.WriteJSONFixture(t, filepath.Join(root, "bas", "cases", "smoke.json"), map[string]any{
		"metadata": map[string]any{
			"name":           "Smoke",
			"description":    "Smoke case.",
			"execution_mode": "observer",
			"labels":         map[string]any{"reset": "none"},
		},
		"nodes": []map[string]any{},
	})
	testutil.WriteJSONFixture(t, filepath.Join(root, "requirements", "index.json"), map[string]any{
		"imports": []string{"module.json"},
	})
	testutil.WriteJSONFixture(t, filepath.Join(root, "requirements", "module.json"), map[string]any{
		"requirements": []map[string]any{
			{
				"id":         "REQ-SMOKE",
				"validation": []map[string]any{{"ref": "bas/cases/smoke.json"}},
			},
		},
	})

	applied, err := NewFixRegistry().Apply(root, []string{CodeRegistryStale})
	require.NoError(t, err)
	require.Len(t, applied, 1)

	data, err := os.ReadFile(filepath.Join(root, "bas", "registry.json"))
	require.NoError(t, err)
	var registry struct {
		GeneratedAt string `json:"generated_at"`
		Metadata    struct {
			ExecutionMode string `json:"execution_mode"`
		} `json:"metadata"`
		Playbooks []struct {
			File         string   `json:"file"`
			Requirements []string `json:"requirements"`
			Fixtures     []string `json:"fixtures"`
		} `json:"playbooks"`
	}
	require.NoError(t, json.Unmarshal(data, &registry))
	_, err = time.Parse(time.RFC3339, registry.GeneratedAt)
	require.NoError(t, err)
	require.Equal(t, "observer", registry.Metadata.ExecutionMode)
	require.Len(t, registry.Playbooks, 1)
	require.Equal(t, "bas/cases/smoke.json", registry.Playbooks[0].File)
	require.Equal(t, []string{"REQ-SMOKE"}, registry.Playbooks[0].Requirements)
	require.NotNil(t, registry.Playbooks[0].Fixtures)
}

func TestEngineReportsSurfaceAbsentForEmptyScenario(t *testing.T) {
	root := filepath.Join(t.TempDir(), "empty")
	require.NoError(t, os.MkdirAll(root, 0o755))

	report, err := NewEngine().ValidateScenario(t.Context(), "", root)
	require.NoError(t, err)
	require.Equal(t, []string{CodeSurfaceAbsent}, findingCodes(report.Findings))
}

func TestEngineReportsPresentRegistryThatOmitsCatalogedCase(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sample-scenario")
	testutil.WriteJSONFixture(t, filepath.Join(root, "bas", "registry.json"), map[string]any{
		"scenario":     "sample-scenario",
		"generated_at": "2026-07-02T12:00:00Z",
		"metadata":     map[string]any{"execution_mode": "observer"},
		"playbooks":    []map[string]any{},
	})
	testutil.WriteJSONFixture(t, filepath.Join(root, "bas", "cases", "smoke.json"), map[string]any{
		"metadata": map[string]any{
			"name":           "Smoke",
			"description":    "Smoke case.",
			"execution_mode": "observer",
			"labels":         map[string]any{"reset": "none"},
		},
		"nodes": []map[string]any{},
	})
	testutil.WriteJSONFixture(t, filepath.Join(root, "requirements", "index.json"), map[string]any{
		"imports": []string{"module.json"},
	})
	testutil.WriteJSONFixture(t, filepath.Join(root, "requirements", "module.json"), map[string]any{
		"requirements": []map[string]any{
			{
				"id":         "REQ-SMOKE",
				"validation": []map[string]any{{"ref": "bas/cases/smoke.json"}},
			},
		},
	})

	report, err := NewEngine().ValidateScenario(t.Context(), "", root)
	require.NoError(t, err)
	requireFinding(t, report.Findings, CodeRegistryStale, "bas/cases/smoke.json")
}

func TestEngineReportsBrowserSchemaViolationBeforeExecution(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sample-scenario")
	testutil.WriteJSONFixture(t, filepath.Join(root, "bas", "cases", "schema-invalid.json"), map[string]any{
		"metadata": map[string]any{
			"name":           "Schema invalid",
			"description":    "Has a non-Device Control metadata field.",
			"execution_mode": "observer",
			"requirements":   []string{"REQ-SCHEMA"},
		},
		"nodes": []map[string]any{},
	})

	report, err := NewEngine().ValidateScenario(t.Context(), "", root)
	require.NoError(t, err)
	finding := requireFinding(t, report.Findings, CodeSchemaInvalid, "bas/cases/schema-invalid.json")
	require.Contains(t, finding.Description, "unknown field \"requirements\"")
	require.Contains(t, finding.Remediation, "WorkflowDefinitionV2")
}

func TestEngineRejectsObserverWorkflowWithMutatingActionIncludingSubflow(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sample-scenario")
	testutil.WriteJSONFixture(t, filepath.Join(root, "bas", "cases", "observer.json"), map[string]any{
		"metadata": map[string]any{"name": "Observer", "description": "Observer case.", "execution_mode": "observer"},
		"nodes": []map[string]any{{
			"id": "call-write", "action": map[string]any{"type": "ACTION_TYPE_SUBFLOW", "subflow": map[string]any{"workflow_path": "actions/write.json"}},
		}},
	})
	testutil.WriteJSONFixture(t, filepath.Join(root, "bas", "actions", "write.json"), map[string]any{
		"metadata": map[string]any{"name": "Write", "description": "Writes state.", "execution_mode": "observer"},
		"nodes":    []map[string]any{{"id": "write-button", "action": map[string]any{"type": "ACTION_TYPE_CLICK"}}},
	})

	report, err := NewEngine().ValidateScenario(t.Context(), "", root)
	require.NoError(t, err)
	finding := requireFinding(t, report.Findings, CodeObserverContentUnsafe, "bas/cases/observer.json")
	require.Contains(t, finding.Description, "call-write (ACTION_TYPE_SUBFLOW)")
	require.Contains(t, finding.Description, "write-button (ACTION_TYPE_CLICK)")

	candidates, err := NewFixRegistry().Preview(root, []string{CodeObserverContentUnsafe})
	require.NoError(t, err)
	require.Len(t, candidates, 2)
	for _, candidate := range candidates {
		require.Contains(t, candidate.After, "\"execution_mode\": \"mutating\"")
	}
}

func TestEngineAllowsReadOnlyObserverActions(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sample-scenario")
	testutil.WriteJSONFixture(t, filepath.Join(root, "bas", "cases", "observer.json"), map[string]any{
		"metadata": map[string]any{"name": "Observer", "description": "Observer case.", "execution_mode": "observer"},
		"nodes": []map[string]any{
			{"id": "navigate", "action": map[string]any{"type": "ACTION_TYPE_NAVIGATE", "navigate": map[string]any{}}},
			{"id": "assert", "action": map[string]any{"type": "ACTION_TYPE_ASSERT", "assert": map[string]any{}}},
			{"id": "wait", "action": map[string]any{"type": "ACTION_TYPE_WAIT", "wait": map[string]any{}}},
		},
	})

	report, err := NewEngine().ValidateScenario(t.Context(), "", root)
	require.NoError(t, err)
	require.NotContains(t, findingCodes(report.Findings), CodeObserverContentUnsafe)
}

func makeValidationFixture(t *testing.T) string {
	t.Helper()

	root := filepath.Join(t.TempDir(), "sample-scenario")
	testutil.WriteJSONFixture(t, filepath.Join(root, "bas", "registry.json"), map[string]any{
		"scenario":     "sample-scenario",
		"generated_at": "2026-07-02T12:00:00Z",
		"metadata":     map[string]any{"execution_mode": "observer"},
		"playbooks": []map[string]any{
			{
				"file":         "bas/cases/01-foundation/create-project.json",
				"description":  "registry description",
				"order":        "01.01",
				"requirements": []string{"REQ-CREATE"},
				"fixtures":     []string{},
				"reset":        "none",
			},
			{
				"file":         "bas/cases/stale/missing.json",
				"description":  "stale",
				"order":        "99.01",
				"requirements": []string{"REQ-STALE"},
				"fixtures":     []string{},
				"reset":        "none",
			},
		},
	})
	testutil.WriteJSONFixture(t, filepath.Join(root, "requirements", "index.json"), map[string]any{
		"imports": []string{"module.json"},
	})
	testutil.WriteJSONFixture(t, filepath.Join(root, "requirements", "module.json"), map[string]any{
		"requirements": []map[string]any{
			{
				"id": "REQ-CREATE",
				"validation": []map[string]any{
					{"ref": "bas/cases/01-foundation/create-project.json"},
				},
			},
		},
	})
	testutil.WriteJSONFixture(t, filepath.Join(root, "bas", "cases", "01-foundation", "create-project.json"), map[string]any{
		"metadata": map[string]any{
			"name":           "Create project",
			"description":    "Creates a project through the UI.",
			"execution_mode": "observer",
			"labels":         map[string]any{"reset": "none"},
		},
		"nodes": []map[string]any{
			{
				"id": "direct-selector",
				"action": map[string]any{
					"assert": map[string]any{"selector": "[data-testid='project-list']"},
				},
			},
		},
	})
	testutil.WriteJSONFixture(t, filepath.Join(root, "bas", "cases", "02-admin", "delete-project.json"), map[string]any{
		"metadata": map[string]any{
			"name":           "Delete project",
			"execution_mode": "mutating",
			"labels":         map[string]any{"reset": "database"},
		},
		"nodes": []map[string]any{
			{
				"id": "missing-subflow",
				"action": map[string]any{
					"subflow": map[string]any{"workflow_path": "actions/missing-seed.json"},
				},
			},
		},
	})
	testutil.WriteJSONFixture(t, filepath.Join(root, "bas", "flows", "01-user", "broken-mode.json"), map[string]any{
		"metadata": map[string]any{
			"execution_mode": "danger",
			"labels":         map[string]any{"intent": "broken mode"},
		},
		"nodes": []map[string]any{},
	})
	testutil.WriteJSONFixture(t, filepath.Join(root, "bas", "actions", "open-demo-project.json"), map[string]any{
		"metadata": map[string]any{"name": "Open demo project", "description": "Open demo project.", "execution_mode": "observer"},
		"nodes":    []map[string]any{},
	})
	return root
}

func findingCodes(findings []Finding) []string {
	out := make([]string, 0, len(findings))
	for _, finding := range findings {
		out = append(out, finding.Code)
	}
	return out
}

func requireFinding(t *testing.T, findings []Finding, code, path string) Finding {
	t.Helper()
	for _, finding := range findings {
		if finding.Code == code && finding.FilePath == path {
			return finding
		}
	}
	require.Failf(t, "finding not found", "code %s path %s in %+v", code, path, findings)
	return Finding{}
}

func repoRootFromTest(t *testing.T) string {
	t.Helper()

	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			parent := filepath.Dir(filepath.Dir(filepath.Dir(dir)))
			if _, err := os.Stat(filepath.Join(parent, "scenarios", "workflow-health")); err == nil {
				return parent
			}
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, dir, parent, "repo root not found")
		dir = parent
	}
}
