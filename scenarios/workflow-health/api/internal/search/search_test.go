package search

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/vrooli/api-core/workflows"
)

func TestSearchCatalogPrefersObserverFlowsForRunIntent(t *testing.T) {
	catalog := fixtureCatalog()

	results := SearchCatalog(catalog, Options{Query: "run create project workflow"})

	require.NotEmpty(t, results)
	require.Equal(t, LeafTypeFlow, results[0].LeafType)
	require.Equal(t, "sample:bas/flows/create-project.json", results[0].ID)
	require.False(t, results[0].Runnable, "a label alone cannot establish observer safety")
}

func TestSearchCatalogPrefersRequirementCasesForValidateIntent(t *testing.T) {
	catalog := fixtureCatalog()

	results := SearchCatalog(catalog, Options{Query: "prove REQ-ROUTED database isolation"})

	require.NotEmpty(t, results)
	require.Equal(t, LeafTypeTest, results[0].LeafType)
	require.Equal(t, "sample:bas/cases/routed-database/proves-test-pool-routing.json", results[0].ID)
	require.Contains(t, results[0].RequirementIDs, "REQ-ROUTED")
}

func TestSearchCatalogHidesFragmentsUnlessRequested(t *testing.T) {
	catalog := fixtureCatalog()

	defaultResults := SearchCatalog(catalog, Options{Query: "open project action"})
	for _, result := range defaultResults {
		require.NotEqual(t, LeafTypeFragment, result.LeafType)
	}

	mixed := SearchCatalog(catalog, Options{Query: "open project action", IncludeFragments: true})
	require.Len(t, mixed, len(defaultResults)+1)
	fragmentResults := SearchCatalog(catalog, Options{Query: "open project action", Types: []string{LeafTypeFragment}})
	require.NotEmpty(t, fragmentResults)
	require.Equal(t, LeafTypeFragment, fragmentResults[0].LeafType)
}

func TestSearchCatalogMutatingResultsCarryGuardrails(t *testing.T) {
	catalog := fixtureCatalog()

	results := SearchCatalog(catalog, Options{Query: "delete project workflow", Types: []string{LeafTypeFlow}})

	require.NotEmpty(t, results)
	require.True(t, results[0].Mutating)
	require.False(t, results[0].Runnable)
	require.Contains(t, results[0].Guardrails, "requires explicit mutating confirmation")
	require.Contains(t, results[0].Guardrails, "requires routed isolation proof")
}

func fixtureCatalog() *workflows.ScenarioWorkflowCatalog {
	return &workflows.ScenarioWorkflowCatalog{
		Scenario: "sample",
		Assets: []workflows.WorkflowAsset{
			{
				ID:            "sample:bas/flows/create-project.json",
				Scenario:      "sample",
				Path:          "bas/flows/create-project.json",
				Type:          workflows.AssetTypeFlow,
				Role:          workflows.AssetRoleAgentFlow,
				Name:          "Create project",
				Description:   "Create a project through the UI.",
				ExecutionMode: "observer",
				Labels:        map[string]string{"intent": "create project"},
				Safety:        workflows.SafetyProfile{ExecutionMode: "observer"},
			},
			{
				ID:            "sample:bas/flows/delete-project.json",
				Scenario:      "sample",
				Path:          "bas/flows/delete-project.json",
				Type:          workflows.AssetTypeFlow,
				Role:          workflows.AssetRoleAgentFlow,
				Name:          "Delete project",
				Description:   "Delete a project after confirmation.",
				ExecutionMode: "mutating",
				Labels:        map[string]string{"intent": "delete project"},
				Safety: workflows.SafetyProfile{
					ExecutionMode:        "mutating",
					Mutating:             true,
					RequiresConfirmation: true,
					RequiresIsolation:    true,
				},
			},
			{
				ID:            "sample:bas/cases/routed-database/proves-test-pool-routing.json",
				Scenario:      "sample",
				Path:          "bas/cases/routed-database/proves-test-pool-routing.json",
				Type:          workflows.AssetTypeCase,
				Role:          workflows.AssetRoleValidationCase,
				Name:          "Proves test pool routing",
				Description:   "Validates routed database isolation.",
				ExecutionMode: "observer",
				Requirements:  []workflows.RequirementLink{{ID: "REQ-ROUTED", Source: "requirements.validation.ref"}},
				Safety:        workflows.SafetyProfile{ExecutionMode: "observer"},
			},
			{
				ID:            "sample:bas/actions/open-project.json",
				Scenario:      "sample",
				Path:          "bas/actions/open-project.json",
				Type:          workflows.AssetTypeAction,
				Role:          workflows.AssetRoleFragment,
				Name:          "Open project",
				Description:   "Open a project detail route.",
				ExecutionMode: "observer",
				Safety:        workflows.SafetyProfile{ExecutionMode: "observer"},
			},
		},
	}
}

func TestIntentAndCatalogDirectoryAreNotEvidence(t *testing.T) {
	for _, q := range []string{"xylophone nebula", "bas remediation evidence journey", "quasar"} {
		require.Empty(t, SearchCatalog(fixtureCatalog(), Options{Query: q}), q)
	}
	require.NotEmpty(t, SearchCatalog(fixtureCatalog(), Options{}), "empty query still lists assets")
}

func TestObserverConstraintRequiresScannedEvidence(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "bas", "flows")
	require.NoError(t, os.MkdirAll(dir, 0755))
	const valid = `{"metadata":{"name":"Profile scroll","execution_mode":"observer"},"nodes":[{"id":"pause","action":{"type":"ACTION_TYPE_WAIT","wait":{}}}]}`
	for name, body := range map[string]string{
		"valid":        valid,
		"unknown":      strings.Replace(valid, `,"execution_mode":"observer"`, "", 1),
		"write":        strings.Replace(valid, "observer", "mutating", 1),
		"mislabeled":   strings.Replace(valid, "ACTION_TYPE_WAIT", "ACTION_TYPE_CLICK", 1),
		"seeded":       strings.Replace(valid, `"metadata":{`, `"metadata":{"labels":{"seed":"example"},`, 1),
		"confirmation": strings.Replace(valid, `"metadata":{`, `"metadata":{"labels":{"requires_confirmation":"true"},`, 1),
		"invalid":      strings.Replace(valid, `"wait":{}`, `"wait":{"invalid":1}`, 1),
		"empty":        `{"metadata":{"name":"Profile scroll","execution_mode":"observer"},"nodes":[]}`,
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name+".json"), []byte(body), 0600))
	}
	catalog, err := workflows.ScanScenario(root)
	require.NoError(t, err)
	for _, query := range []string{"safe observer flow for scroll", "observer-only scroll", "non-mutating scroll", "read only scroll", "scroll without changing data"} {
		rows := SearchCatalog(catalog, Options{Query: query})
		require.Len(t, rows, 1, query)
		require.Equal(t, "bas/flows/valid.json", rows[0].Asset.Path)
		require.True(t, rows[0].Runnable)
	}
	rows := SearchCatalog(catalog, Options{Query: "compare observer and mutating flows for scroll"})
	require.Len(t, rows, 8)
	for _, row := range rows {
		if row.Asset.Path == "bas/flows/valid.json" {
			continue
		}
		require.False(t, row.Runnable, row.ID)
		require.True(t, strings.HasPrefix(row.Snippet, row.SafetySummary))
	}
}
