package wiring

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"agent-manager/internal/adapters/database"
	"agent-manager/internal/findings"
	"agent-manager/internal/orchestration"
	"agent-manager/internal/pricing"
	"agent-manager/internal/toolfriction"
	"agent-manager/internal/usageattribution"

	"github.com/vrooli/api-core/memoryclient"
	corestorage "github.com/vrooli/api-core/storage"
)

type observationWriter interface {
	Remember(context.Context, memoryclient.Observation) (string, error)
}

type frictionBugFiler struct {
	client observationWriter
}

func (f frictionBugFiler) FileFrictionBug(ctx context.Context, bug usageattribution.FrictionBug) (string, error) {
	evidence, err := json.Marshal(map[string]any{
		"source": "agent-manager", "fingerprint": bug.Fingerprint, "owner": bug.Owner,
		"reproduction": bug.Repro, "context": bug.Context,
		"evidence_refs":       frictionEvidenceRefs(bug.RunIDs),
		"source_verification": frictionSourceVerification(bug.RunIDs),
		"caveats":             []string{"speculative cause", "reproduction not attempted"},
	})
	if err != nil {
		return "", fmt.Errorf("encode friction evidence: %w", err)
	}
	body := bug.Title + "\n\n" + bug.Actual + "\n\n" + bug.Description
	return f.client.Remember(ctx, memoryclient.Observation{
		Text: body, Evidence: string(evidence), RoutingHint: "defect",
		RequestKey: "agent-manager/friction/" + bug.Fingerprint,
	})
}

type frictionEvidenceRef struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

type frictionSourceCheck struct {
	RunID   string `json:"run_id"`
	Command string `json:"command"`
}

// frictionEvidenceRefs keeps the IDs from the source finding in a shape the
// receiving owner can consume without parsing the prose description.
func frictionEvidenceRefs(runIDs []string) []frictionEvidenceRef {
	refs := make([]frictionEvidenceRef, 0, len(runIDs))
	for _, runID := range runIDs {
		refs = append(refs, frictionEvidenceRef{Kind: "agent-manager-run", ID: runID})
	}
	return refs
}

// frictionSourceVerification names the supported owner read for each cited
// run. It is a way to independently reopen the evidence, not a claim that the
// report's suggested reproduction was already attempted.
func frictionSourceVerification(runIDs []string) []frictionSourceCheck {
	checks := make([]frictionSourceCheck, 0, len(runIDs))
	for _, runID := range runIDs {
		checks = append(checks, frictionSourceCheck{
			RunID: runID, Command: fmt.Sprintf("agent-manager run report %s --facts", runID),
		})
	}
	return checks
}

// toolCallMemoTTL is how long one load of a tool window serves the usage
// surfaces: they refetch every minute and read the friction list, the
// recommendations and the opportunities together.
const toolCallMemoTTL = time.Minute

// usageStores holds the one usage and tool-friction store per database.
var usageStores sync.Map

// usageAttributionStore is the usage and tool-friction store of db, told
// which transcript parser version is current so its coverage can name the
// runs an older parser read, and sharing tool-window loads (WithToolCallMemo).
// There is one per database: supervision, the will-exhaust alert, the
// friction board and the measures read through the same store and memo.
func usageAttributionStore(db *database.DB, orch *orchestration.Orchestrator) *database.UsageAttributionRepository {
	if store, ok := usageStores.Load(db); ok {
		return store.(*database.UsageAttributionRepository)
	}
	store := database.NewUsageAttributionRepository(db).WithToolCallMemo(toolCallMemoTTL)
	if orch != nil {
		store.WithTranscriptParserVersions(orch.TranscriptParserVersion)
	}
	shared, _ := usageStores.LoadOrStore(db, store)
	return shared.(*database.UsageAttributionRepository)
}

// newFrictionService builds the usage service that lists, reports and
// dismisses friction problems over store, or reports false when its inputs
// are absent.
func newFrictionService(deps RouteDependencies, store *database.UsageAttributionRepository) (usageattribution.Service, bool) {
	readings, ok := deps.PricingRepository.(pricing.QuotaReadingSource)
	if !ok || deps.DB == nil {
		return usageattribution.Service{}, false
	}
	return usageattribution.Service{
		Store:    store,
		Readings: readings,
		Pricer:   usageattribution.NewPriceBook(deps.PricingService),
		Statuses: findings.NewFrictionStatusStore(deps.DB),
		Bugs:     frictionBugFiler{client: memoryclient.New(nil, nil)},
		Tools:    store,
	}, true
}

// portRegistryTTL bounds how stale the port-to-scenario map may be: ports are
// assigned when a scenario starts.
const portRegistryTTL = time.Minute

// apiPortKey is the registry key of a scenario's API port.
const apiPortKey = "API_PORT"

// processPortOwners names the scenario whose API serves a local port, from the
// control plane's process registry
// ($VROOLI_HOME/processes/scenarios/<scenario>/*.json). A UI port (port_key
// UI_PORT) names no one: a request to a scenario's UI is a smoke check, not a
// reach into its internals. An unreadable registry names no owner.
func processPortOwners() toolfriction.PortOwners {
	var mu sync.Mutex
	var owners map[int]string
	var loaded time.Time
	return func(port int) string {
		mu.Lock()
		defer mu.Unlock()
		if owners == nil || time.Since(loaded) > portRegistryTTL {
			owners, loaded = readPortRegistry(), time.Now()
		}
		return owners[port]
	}
}

func readPortRegistry() map[int]string {
	owners := map[int]string{}
	roots, err := corestorage.HostGovernedRootInputs("")
	if err != nil {
		return owners
	}
	paths, _ := filepath.Glob(filepath.Join(roots.RuntimeHome, "processes", "scenarios", "*", "*.json"))
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var record struct {
			Scenario string `json:"scenario"`
			Port     int    `json:"port"`
			PortKey  string `json:"port_key"`
		}
		if json.Unmarshal(raw, &record) == nil && record.Port > 0 && record.Scenario != "" && record.PortKey == apiPortKey {
			owners[record.Port] = record.Scenario
		}
	}
	return owners
}
