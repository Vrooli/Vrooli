package validate

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	repocontract "github.com/vrooli/repo-contract-go"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
)

const fleetExemptionsPath = "scenarios/ui-health/tv-fleet-exemptions.json"

var fleetMainEntries = []string{"main.tsx", "main.ts", "main.jsx", "main.js", "index.tsx", "index.ts"}

const fleetValidationWorkers = 4

type fleetExemptionFile struct {
	SchemaVersion int              `json:"schema_version"`
	Exemptions    []fleetExemption `json:"exemptions"`
}

type fleetExemption struct {
	Scenario          string `json:"scenario"`
	Reason            string `json:"reason"`
	ApprovalReference string `json:"approval_reference"`
	ApprovedBy        string `json:"approved_by"`
	ExpiresAt         string `json:"expires_at"`
}

type fleetResult struct {
	Scenario string
	State    string
	Detail   string
}

func (h *handlers) validateFleet(ctx cliapp.RunContext) error {
	root, err := repocontract.ResolveRepoRoot()
	if err != nil {
		return fmt.Errorf("resolve repository root: %w", err)
	}
	scenarios, err := discoverUIScenarios(filepath.Join(root, "scenarios"))
	if err != nil {
		return err
	}
	exemptions, err := loadFleetExemptions(filepath.Join(root, filepath.FromSlash(fleetExemptionsPath)), scenarios, time.Now())
	if err != nil {
		return err
	}
	requestContext, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	results, failed := evaluateFleet(requestContext, scenarios, root, exemptions, func(ctx context.Context, scenario string) (*scenariovalidationv1.ValidateScenarioResponse, error) {
		requestCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		response, callErr := h.client.ValidateScenario(requestCtx, connect.NewRequest(&scenariovalidationv1.ValidateScenarioRequest{
			Scenario: scenario, IncludeExecution: false,
		}))
		if callErr != nil || response == nil {
			return nil, callErr
		}
		return response.Msg, nil
	})
	lines := make([]string, 0, len(results))
	for _, result := range results {
		lines = append(lines, fmt.Sprintf("%s — %s — %s", result.Scenario, result.State, result.Detail))
	}
	if err := ctx.RenderList(cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Static UI fleet gate: %d scenarios, %d failed; no runtime, browser, BAS, service start, or device traversal was requested.", len(results), failed)},
		ResultsHeading: "Scenario coverage",
		Results:        lines,
	}); err != nil {
		return err
	}
	if failed != 0 {
		return fmt.Errorf("static UI fleet gate failed for %d of %d scenarios", failed, len(results))
	}
	return nil
}

type fleetScenarioValidator func(context.Context, string) (*scenariovalidationv1.ValidateScenarioResponse, error)

func evaluateFleet(ctx context.Context, scenarios []string, repoRoot string, exemptions map[string]fleetExemption, validate fleetScenarioValidator) ([]fleetResult, int) {
	results := make([]fleetResult, len(scenarios))
	jobs := make(chan int)
	workers := fleetValidationWorkers
	if workers > len(scenarios) {
		workers = len(scenarios)
	}
	var group sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for index := range jobs {
				scenario := scenarios[index]
				if err := ctx.Err(); err != nil {
					results[index] = fleetResult{scenario, "error", "static validation cancelled: " + err.Error()}
					continue
				}
				optedOut := isSpatialNavDisabled(filepath.Join(repoRoot, "scenarios", scenario))
				response, callErr := validate(ctx, scenario)
				if callErr != nil {
					results[index] = fleetResult{scenario, "error", "static validation request failed: " + callErr.Error()}
					continue
				}
				if response == nil {
					results[index] = fleetResult{scenario, "error", "static validation returned no result"}
					continue
				}
				assessment := response.GetAssessment()
				if assessment == nil {
					results[index] = fleetResult{scenario, "error", "static validation returned no assessment"}
					continue
				}
				errors := countSeverity(assessment, "ERROR")
				spatialFailures := uniqueStrings(fleetSpatialFindings(assessment))
				status := response.GetStatus()
				statusUnrecognized := !knownValidationStatus(status)
				statusRejected := status != scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_PASSED && status != scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_NOT_EVALUATED
				if errors != 0 || len(spatialFailures) != 0 || statusRejected {
					detail := fmt.Sprintf("static report status=%s errors=%d", statusLabel(response.GetStatus()), errors)
					if statusUnrecognized {
						detail += " unexpected_status=true"
					}
					if errorCodes := fleetErrorFindingCodes(assessment); len(errorCodes) > 0 {
						detail += " error_codes=" + strings.Join(errorCodes, ",")
					}
					if len(spatialFailures) > 0 {
						detail += " spatial=" + strings.Join(spatialFailures, ",")
					}
					results[index] = fleetResult{scenario, "failed", detail}
					continue
				}
				if optedOut {
					if approval, ok := exemptions[scenario]; ok {
						results[index] = fleetResult{scenario, "approved-exempt", "spatial navigation opt-out approved through " + approval.ExpiresAt}
					} else {
						results[index] = fleetResult{scenario, "unapproved-opt-out", "spatial-nav: disabled has no current operator approval"}
					}
					continue
				}
				results[index] = fleetResult{scenario, "checked", fmt.Sprintf("static status=%s errors=0", statusLabel(response.GetStatus()))}
			}
		}()
	}
	for index := range scenarios {
		jobs <- index
	}
	close(jobs)
	group.Wait()
	failed := 0
	for _, result := range results {
		if result.State == "error" || result.State == "failed" || result.State == "unapproved-opt-out" {
			failed++
		}
	}
	return results, failed
}

func knownValidationStatus(status scenariovalidationv1.ValidationStatus) bool {
	switch status {
	case scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_PASSED,
		scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_FAILED,
		scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_DEGRADED,
		scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_ERROR,
		scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_SKIPPED,
		scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_NOT_EVALUATED:
		return true
	default:
		return false
	}
}

func uniqueStrings(values []string) []string {
	if len(values) < 2 {
		return values
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if len(result) == 0 || result[len(result)-1] != value {
			result = append(result, value)
		}
	}
	return result
}

func discoverUIScenarios(scenariosRoot string) ([]string, error) {
	entries, err := os.ReadDir(scenariosRoot)
	if err != nil {
		return nil, fmt.Errorf("read scenarios directory: %w", err)
	}
	var scenarios []string
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		uiRoot := filepath.Join(scenariosRoot, entry.Name(), "ui")
		if info, statErr := os.Stat(uiRoot); statErr != nil || !info.IsDir() {
			continue
		}
		if uiDirectoryHasSurface(uiRoot) {
			scenarios = append(scenarios, entry.Name())
		}
	}
	sort.Strings(scenarios)
	return scenarios, nil
}

func uiDirectoryHasSurface(uiRoot string) bool {
	for _, name := range []string{"manifest.json", "package.json", "index.html"} {
		if info, err := os.Stat(filepath.Join(uiRoot, name)); err == nil && !info.IsDir() {
			return true
		}
	}
	info, err := os.Stat(filepath.Join(uiRoot, "src"))
	return err == nil && info.IsDir()
}

func isSpatialNavDisabled(scenarioRoot string) bool {
	for _, name := range fleetMainEntries {
		content, err := os.ReadFile(filepath.Join(scenarioRoot, "ui", "src", name))
		if err == nil {
			return strings.Contains(string(content), "spatial-nav: disabled")
		}
	}
	return false
}

func loadFleetExemptions(path string, scenarios []string, now time.Time) (map[string]fleetExemption, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read governed fleet exemptions %s: %w", path, err)
	}
	var file fleetExemptionFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("decode governed fleet exemptions: %w", err)
	}
	if file.SchemaVersion != 1 {
		return nil, fmt.Errorf("fleet exemption schema_version must be 1")
	}
	known := make(map[string]bool, len(scenarios))
	for _, scenario := range scenarios {
		known[scenario] = true
	}
	result := make(map[string]fleetExemption, len(file.Exemptions))
	for _, exemption := range file.Exemptions {
		exemption.Scenario = strings.TrimSpace(exemption.Scenario)
		if exemption.Scenario == "" || !known[exemption.Scenario] {
			return nil, fmt.Errorf("fleet exemption references unknown scenario %q", exemption.Scenario)
		}
		if _, exists := result[exemption.Scenario]; exists {
			return nil, fmt.Errorf("duplicate fleet exemption for %q", exemption.Scenario)
		}
		if strings.TrimSpace(exemption.Reason) == "" || strings.TrimSpace(exemption.ApprovalReference) == "" || strings.TrimSpace(exemption.ApprovedBy) == "" {
			return nil, fmt.Errorf("fleet exemption for %q requires reason, approval_reference, and approved_by", exemption.Scenario)
		}
		expires, parseErr := time.Parse(time.RFC3339, exemption.ExpiresAt)
		if parseErr != nil || !expires.After(now) {
			return nil, fmt.Errorf("fleet exemption for %q must have a future RFC3339 expires_at", exemption.Scenario)
		}
		result[exemption.Scenario] = exemption
	}
	return result, nil
}

func fleetSpatialFindings(assessment *commonv1.MaturityAssessment) []string {
	if assessment == nil {
		return nil
	}
	var codes []string
	for _, finding := range assessment.GetFindings() {
		if finding == nil {
			continue
		}
		code := finding.GetCode()
		if code == "interop_spatial_nav_init" || code == "interop_focus_visible_styles" {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	return codes
}

func fleetErrorFindingCodes(assessment *commonv1.MaturityAssessment) []string {
	if assessment == nil {
		return nil
	}
	var codes []string
	for _, finding := range assessment.GetFindings() {
		if finding == nil || severityLabel(finding.GetSeverity()) != "ERROR" {
			continue
		}
		if code := strings.TrimSpace(finding.GetCode()); code != "" {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	return uniqueStrings(codes)
}
