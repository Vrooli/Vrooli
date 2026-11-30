package search

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"workflow-health/internal/workflows"
)

const (
	maxSetupCandidates        = 10
	maxSetupEvidence          = 300
	maxSetupEvidenceFileBytes = 1 << 20
	maxSetupEvidenceBytes     = 8 << 20
)

type SetupEvidence struct {
	Path         string `json:"path"`
	SHA256       string `json:"sha256"`
	Role         string `json:"role"`
	Relationship string `json:"relationship"`
	Basis        string `json:"basis"`
}

type SetupInventoryStatus struct {
	Category string `json:"category"`
	Status   string `json:"status"`
	Count    int    `json:"count"`
}

type TestSetupResult struct {
	ID                string          `json:"id"`
	Scenario          string          `json:"scenario"`
	Title             string          `json:"title"`
	Summary           string          `json:"summary"`
	Path              string          `json:"path"`
	Order             string          `json:"order,omitempty"`
	Phase             string          `json:"phase"`
	ExecutionMode     string          `json:"execution_mode,omitempty"`
	Reset             string          `json:"reset,omitempty"`
	FixtureRefs       []string        `json:"fixture_refs"`
	SetupDependencies []string        `json:"setup_dependencies"`
	Evidence          []SetupEvidence `json:"evidence"`
	Score             float64         `json:"score"`
	Attestation       string          `json:"attestation"`
	TestHealth        string          `json:"test_health"`
	RuntimeObserved   string          `json:"runtime_observed"`
	MockFakeStatus    string          `json:"mock_fake_status"`
}

type SetupDegradation struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
type TestSetupResponse struct {
	Scenario        string                 `json:"scenario"`
	Query           string                 `json:"query"`
	Scope           string                 `json:"scope"`
	Results         []TestSetupResult      `json:"results"`
	Inventory       []SetupEvidence        `json:"inventory"`
	InventoryStatus []SetupInventoryStatus `json:"inventory_status"`
	Degradations    []SetupDegradation     `json:"degradations"`
}

type setupRanked struct {
	result   TestSetupResult
	haystack string
}

// SearchTestSetup summarizes authored BAS setup declarations and their source
// files. It does not run tests or claim that setup data is used successfully.
func SearchTestSetup(catalog *workflows.ScenarioWorkflowCatalog, query string, limit int) TestSetupResponse {
	query = strings.TrimSpace(query)
	resp := TestSetupResponse{Query: query, Results: []TestSetupResult{}, Inventory: []SetupEvidence{}, InventoryStatus: []SetupInventoryStatus{}, Degradations: []SetupDegradation{}}
	if catalog == nil {
		resp.Degradations = append(resp.Degradations, SetupDegradation{"catalog_unavailable", "Scenario BAS catalog is unavailable."})
		return resp
	}
	resp.Scenario = catalog.Scenario
	resp.Scope = fmt.Sprintf("scenario:%s BAS declarations; one scenario; source preflight capped at 500 BAS files/32 MiB and setup evidence at %d files/%d MiB; static setup evidence only", catalog.Scenario, maxSetupEvidence, maxSetupEvidenceBytes>>20)
	if query == "" {
		resp.Degradations = append(resp.Degradations, SetupDegradation{"query_required", "A setup-anatomy query is required."})
		return resp
	}
	if limit <= 0 || limit > maxSetupCandidates {
		limit = maxSetupCandidates
	}
	registryByPath := map[string]workflows.RegistryEntry{}
	for _, entry := range catalog.Registry.Entries {
		registryByPath[filepath.ToSlash(entry.File)] = entry
	}
	registryEvidence, registryOK := evidenceForSetupFile(catalog, "bas/registry.json", "registry_declaration", "catalog.registry")
	allInventory, inventoryStatus, degrade := scanSetupInventory(catalog)
	resp.Inventory = allInventory
	resp.InventoryStatus = inventoryStatus
	resp.Degradations = append(resp.Degradations, degrade...)
	if !registryOK && catalog.Registry.Exists {
		resp.Degradations = append(resp.Degradations, SetupDegradation{"registry_evidence_unavailable", "Registry is present in the catalog but its bounded source fingerprint could not be read."})
	} else if !catalog.Registry.Exists {
		resp.Degradations = append(resp.Degradations, SetupDegradation{"registry_not_declared", "No BAS registry was present; case setup evidence may be incomplete."})
	}
	terms := setupTokens(query)
	var ranked []setupRanked
	for _, asset := range catalog.Cases {
		entry, hasEntry := registryByPath[filepath.ToSlash(asset.Path)]
		fixtures := append([]string(nil), entry.Fixtures...)
		sort.Strings(fixtures)
		deps := make([]string, 0, len(asset.Dependencies))
		evidence := []SetupEvidence{}
		if file, ok := evidenceForSetupFile(catalog, asset.Path, "test_definition", "catalog.case_path"); ok {
			evidence = append(evidence, file)
		}
		if hasEntry && catalog.Registry.Exists && registryOK {
			evidence = append(evidence, registryEvidence)
		}
		for _, edge := range asset.Dependencies {
			if edge.Kind != "fixture" && edge.Kind != "subflow" {
				continue
			}
			deps = append(deps, edge.ToPath)
			if file, ok := evidenceForSetupFile(catalog, edge.ToPath, "setup_dependency", edge.Source); ok {
				evidence = append(evidence, file)
			}
		}
		for _, fixture := range fixtures {
			path := filepath.ToSlash(filepath.Join("bas", "actions", fixture+".json"))
			if !containsString(deps, path) {
				deps = append(deps, path)
			}
			if !hasEvidencePath(evidence, path) {
				if file, ok := evidenceForSetupFile(catalog, path, "fixture_action", "registry.fixtures"); ok {
					evidence = append(evidence, file)
				}
			}
		}
		sort.Strings(deps)
		evidence = dedupeSetupEvidence(evidence)
		phase := strings.TrimSpace(asset.Labels["phase"])
		if phase == "" {
			phase = "UNKNOWN"
		}
		mockStatus := "UNKNOWN"
		for _, status := range inventoryStatus {
			if (status.Category == "mock" || status.Category == "fake") && status.Count > 0 {
				mockStatus = "UNLINKED_INVENTORY_PRESENT"
			}
		}
		summary := setupSummary(asset, entry, hasEntry, fixtures, deps, phase, mockStatus, inventoryStatus)
		score := scoreSetup(terms, strings.Join([]string{asset.Name, asset.Description, asset.Path, asset.ExecutionMode, asset.Reset, asset.Order, phase, strings.Join(fixtures, " "), strings.Join(deps, " "), strings.Join(setupLabelPairs(asset.Labels), " ")}, " "))
		if score <= 0 {
			continue
		}
		attestation := "PARTIAL"
		if hasEntry || len(asset.Labels) > 0 || len(asset.Dependencies) > 0 {
			attestation = "DECLARED"
		}
		ranked = append(ranked, setupRanked{result: TestSetupResult{ID: asset.ID, Scenario: asset.Scenario, Title: asset.Name, Summary: summary, Path: asset.Path, Order: asset.Order, Phase: phase, ExecutionMode: asset.ExecutionMode, Reset: asset.Reset, FixtureRefs: fixtures, SetupDependencies: deps, Evidence: evidence, Score: score, Attestation: attestation, TestHealth: "UNKNOWN", RuntimeObserved: "NOT_OBSERVED", MockFakeStatus: mockStatus}, haystack: summary})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].result.Score != ranked[j].result.Score {
			return ranked[i].result.Score > ranked[j].result.Score
		}
		return ranked[i].result.Path < ranked[j].result.Path
	})
	for _, item := range ranked {
		if len(resp.Results) >= limit {
			break
		}
		resp.Results = append(resp.Results, item.result)
	}
	if len(resp.Results) == 0 {
		resp.Degradations = append(resp.Degradations, SetupDegradation{"no_setup_match", "No test case matched the query in the bounded static BAS scope."})
	}
	if len(resp.Inventory) == 0 {
		resp.Degradations = append(resp.Degradations, SetupDegradation{"setup_inventory_empty", "No fixture, seed, testdata, mock or fake files were found in the scanned BAS directories; this does not rule out setup elsewhere."})
	}
	return resp
}

func setupSummary(asset workflows.WorkflowAsset, entry workflows.RegistryEntry, hasEntry bool, fixtures, deps []string, phaseStatus, mockStatus string, inventory []SetupInventoryStatus) string {
	parts := []string{"BAS test-case setup declaration"}
	if hasEntry && entry.Order != "" {
		parts = append(parts, "registry order "+entry.Order)
	}
	if asset.ExecutionMode != "" {
		parts = append(parts, "execution mode "+asset.ExecutionMode)
	}
	if asset.Reset != "" {
		parts = append(parts, "reset "+asset.Reset)
	}
	if len(fixtures) > 0 {
		parts = append(parts, "declared fixtures "+strings.Join(fixtures, ", "))
	} else {
		parts = append(parts, "fixture declaration UNKNOWN")
	}
	if len(deps) > 0 {
		parts = append(parts, "setup dependencies "+strings.Join(deps, ", "))
	}
	var inventorySummary []string
	for _, status := range inventory {
		inventorySummary = append(inventorySummary, fmt.Sprintf("%s inventory %s (%d)", status.Category, status.Status, status.Count))
	}
	parts = append(parts, "phase "+phaseStatus, "mock/fake "+mockStatus, "setup inventory "+strings.Join(inventorySummary, ", "), "test health UNKNOWN; execution NOT_OBSERVED")
	return strings.Join(parts, " | ")
}

func scanSetupInventory(catalog *workflows.ScenarioWorkflowCatalog) ([]SetupEvidence, []SetupInventoryStatus, []SetupDegradation) {
	categories := []string{"fixtures", "testdata", "mocks", "fakes", "seeds"}
	counts := map[string]int{}
	symlinksSkipped := map[string]bool{}
	var evidence []SetupEvidence
	var degradations []SetupDegradation
	root := filepath.Join(catalog.ScenarioDir, "bas")
	total := int64(0)
	seen := 0
	for _, category := range categories {
		dir := filepath.Join(root, category)
		walkErr := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				if os.IsNotExist(walkErr) {
					return nil
				}
				degradations = append(degradations, SetupDegradation{"inventory_read_degraded", "A bounded BAS setup directory could not be read."})
				return filepath.SkipAll
			}
			if entry.IsDir() {
				if entry.Name() == ".git" || strings.HasPrefix(entry.Name(), "__") {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.Type()&os.ModeSymlink != 0 {
				symlinksSkipped[category] = true
				return nil
			}
			seen++
			if seen > maxSetupEvidence {
				degradations = append(degradations, SetupDegradation{"setup_inventory_bounded", "Setup inventory reached its file cap; counts may be incomplete."})
				return filepath.SkipAll
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if info.Size() > maxSetupEvidenceFileBytes || total+info.Size() > maxSetupEvidenceBytes {
				degradations = append(degradations, SetupDegradation{"setup_inventory_bounded", "Setup inventory reached its byte cap; some source hashes are unavailable."})
				return nil
			}
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			total += int64(len(content))
			digest := sha256.Sum256(content)
			rel, err := filepath.Rel(catalog.ScenarioDir, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			counts[category]++
			role := strings.TrimSuffix(category, "s")
			evidence = append(evidence, SetupEvidence{Path: rel, SHA256: hex.EncodeToString(digest[:]), Role: role + "_inventory", Relationship: "scenario-level inventory; not joined to a case unless a declaration references it", Basis: "bounded_bas_path_scan"})
			return nil
		})
		if walkErr != nil && !os.IsNotExist(walkErr) {
			degradations = append(degradations, SetupDegradation{"inventory_read_degraded", "A bounded BAS setup directory could not be completely inventoried."})
		}
	}
	statuses := make([]SetupInventoryStatus, 0, len(categories))
	for _, category := range categories {
		status := "UNKNOWN_IN_BOUNDED_SCOPE"
		if counts[category] > 0 {
			status = "OBSERVED"
		}
		if symlinksSkipped[category] {
			status = "PARTIAL_SYMLINKS_SKIPPED"
			degradations = append(degradations, SetupDegradation{"setup_symlinks_skipped", "Symlinked setup entries were excluded from the bounded inventory; category counts may be incomplete."})
		}
		statuses = append(statuses, SetupInventoryStatus{Category: strings.TrimSuffix(category, "s"), Status: status, Count: counts[category]})
	}
	degradations = dedupeSetupDegradations(degradations)
	sort.Slice(evidence, func(i, j int) bool { return evidence[i].Path < evidence[j].Path })
	return evidence, statuses, degradations
}

func dedupeSetupDegradations(in []SetupDegradation) []SetupDegradation {
	seen := map[string]bool{}
	out := make([]SetupDegradation, 0, len(in))
	for _, item := range in {
		if seen[item.Code] {
			continue
		}
		seen[item.Code] = true
		out = append(out, item)
	}
	return out
}

func evidenceForSetupFile(catalog *workflows.ScenarioWorkflowCatalog, relative, role, basis string) (SetupEvidence, bool) {
	clean := filepath.Clean(filepath.FromSlash(strings.TrimSpace(relative)))
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return SetupEvidence{}, false
	}
	root, err := filepath.EvalSymlinks(catalog.ScenarioDir)
	if err != nil {
		return SetupEvidence{}, false
	}
	path, err := filepath.EvalSymlinks(filepath.Join(root, clean))
	if err != nil {
		return SetupEvidence{}, false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return SetupEvidence{}, false
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxSetupEvidenceFileBytes {
		return SetupEvidence{}, false
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return SetupEvidence{}, false
	}
	digest := sha256.Sum256(content)
	return SetupEvidence{Path: filepath.ToSlash(rel), SHA256: hex.EncodeToString(digest[:]), Role: role, Relationship: basis, Basis: "source_file_sha256"}, true
}

func scoreSetup(terms []string, value string) float64 {
	if len(terms) == 0 {
		return 0
	}
	haystack := strings.ToLower(value)
	matched := 0
	for _, term := range terms {
		if strings.Contains(haystack, term) {
			matched++
		}
	}
	return float64(matched) / float64(len(terms))
}
func setupTokens(query string) []string {
	fields := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	seen := map[string]bool{}
	var out []string
	for _, field := range fields {
		if len(field) < 2 || seen[field] {
			continue
		}
		seen[field] = true
		out = append(out, field)
	}
	sort.Strings(out)
	return out
}
func setupLabelPairs(labels map[string]string) []string {
	out := make([]string, 0, len(labels))
	for key, value := range labels {
		out = append(out, key+"="+value)
	}
	sort.Strings(out)
	return out
}
func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
func hasEvidencePath(values []SetupEvidence, want string) bool {
	for _, value := range values {
		if value.Path == want {
			return true
		}
	}
	return false
}
func dedupeSetupEvidence(values []SetupEvidence) []SetupEvidence {
	seen := map[string]bool{}
	out := make([]SetupEvidence, 0, len(values))
	for _, item := range values {
		key := item.Path + "\x00" + item.Role
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Role < out[j].Role
	})
	return out
}
