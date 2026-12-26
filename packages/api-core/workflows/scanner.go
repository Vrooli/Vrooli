// Package workflows reads scenario-owned browser workflows for Device Control and Workflow Health.
// It never executes actions or grants authority.
package workflows

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/api-core/internal/jsondocument"
	workflowv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
)

const registryFileName = "registry.json"

// ScanScenario scans a scenario-owned bas/ tree into a deterministic catalog.
func ScanScenario(scenarioDir string) (*ScenarioWorkflowCatalog, error) {
	scanner := scanner{scenarioDir: filepath.Clean(scenarioDir), scenario: filepath.Base(filepath.Clean(scenarioDir))}
	return scanner.scan()
}

// RequirementReferences returns only the structured workflow references from
// a scenario’s requirement modules. Registry generation uses the same bounded
// reader as validation and does not depend on an existing registry.
func RequirementReferences(scenarioDir string) (map[string][]string, error) {
	source, err := openCatalogSource(filepath.Clean(scenarioDir))
	if err != nil {
		return nil, err
	}
	defer source.root.Close()
	return (scanner{source: source}).collectRequirementValidations()
}

// AuthoredChecks records validation-only facts before catalog normalization.
// Confirmation and isolation require explicit strings on the authored document.
type AuthoredChecks struct {
	SchemaError                                        error
	LegacyReset, ExplicitConfirmation, RoutedIsolation bool
}

// ScanForValidation reads checks and catalog metadata from the same documents.
func ScanForValidation(dir string) (*ScenarioWorkflowCatalog, map[string]AuthoredChecks, error) {
	dir = filepath.Clean(dir)
	s := scanner{scenarioDir: dir, scenario: filepath.Base(dir), checks: make(map[string]AuthoredChecks)}
	catalog, err := s.scan()
	return catalog, s.checks, err
}

type scanner struct {
	source      *catalogSource
	checks      map[string]AuthoredChecks
	scenarioDir string
	scenario    string
}

func (s scanner) scan() (*ScenarioWorkflowCatalog, error) {
	source, err := openCatalogSource(s.scenarioDir)
	if err != nil {
		return nil, err
	}
	defer source.root.Close()
	s.source = source
	registry, err := s.scanRegistry()
	if err != nil {
		return nil, err
	}

	requirements, err := s.collectRequirementValidations()
	if err != nil {
		return nil, err
	}

	catalog := &ScenarioWorkflowCatalog{
		Scenario:    s.scenario,
		ScenarioDir: s.scenarioDir,
		Registry:    registry,
	}

	registryByPath := make(map[string]RegistryEntry, len(registry.Entries))
	for _, entry := range registry.Entries {
		registryByPath[entry.File] = entry
	}

	for _, family := range []struct {
		dir  string
		typ  AssetType
		role AssetRole
	}{
		{dir: "cases", typ: AssetTypeCase, role: AssetRoleValidationCase},
		{dir: "flows", typ: AssetTypeFlow, role: AssetRoleAgentFlow},
		{dir: "actions", typ: AssetTypeAction, role: AssetRoleFragment},
	} {
		files, err := s.source.filesIn("bas/"+family.dir, false)
		if err != nil {
			return nil, err
		}
		for _, relPath := range files {
			data, err := s.source.read(relPath)
			if err != nil {
				return nil, err
			}
			asset := s.scanWorkflowAsset(relPath, data, family.typ, family.role, requirements, registryByPath)
			catalog.Assets = append(catalog.Assets, asset)
			switch family.typ {
			case AssetTypeCase:
				catalog.Cases = append(catalog.Cases, WorkflowCase{WorkflowAsset: asset})
			case AssetTypeFlow:
				catalog.Flows = append(catalog.Flows, WorkflowFlow{WorkflowAsset: asset})
			case AssetTypeAction:
				catalog.Actions = append(catalog.Actions, WorkflowAction{WorkflowAsset: asset})
			}
			catalog.DependencyEdges = append(catalog.DependencyEdges, asset.Dependencies...)
			delete(registryByPath, asset.Path)
		}
	}

	seeds, err := s.scanSeeds()
	if err != nil {
		return nil, err
	}
	catalog.Seeds = seeds
	for _, seed := range seeds {
		catalog.Assets = append(catalog.Assets, WorkflowAsset{
			ID:       seed.ID,
			Scenario: seed.Scenario,
			Path:     seed.Path,
			Type:     AssetTypeSeed,
			Role:     AssetRoleSeed,
			Name:     seed.Name,
		})
	}

	for path := range registryByPath {
		catalog.RegistryOnlyPaths = append(catalog.RegistryOnlyPaths, path)
		catalog.Assets = append(catalog.Assets, WorkflowAsset{
			ID:       assetID(s.scenario, path),
			Scenario: s.scenario,
			Path:     path,
			Type:     AssetTypeRegistryOnly,
			Role:     AssetRoleRegistryOnly,
		})
	}

	sort.Strings(catalog.RegistryOnlyPaths)
	sortAssets(catalog.Assets)
	sortWorkflowCases(catalog.Cases)
	sortWorkflowFlows(catalog.Flows)
	sortWorkflowActions(catalog.Actions)
	sortSeeds(catalog.Seeds)
	sortDependencyEdges(catalog.DependencyEdges)

	return catalog, nil
}

func (s scanner) scanWorkflowAsset(relPath string, data []byte, typ AssetType, role AssetRole, requirementsByPath map[string][]string, registryByPath map[string]RegistryEntry) WorkflowAsset {
	asset := WorkflowAsset{
		ID:       assetID(s.scenario, relPath),
		Scenario: s.scenario,
		Path:     relPath,
		Type:     typ,
		Role:     role,
		Labels:   map[string]string{},
	}

	doc, err := jsondocument.ParseObject(data, maxCatalogBytes)
	if err != nil {
		asset.ParseError = err.Error()
	} else {
		asset.sourceDigest = sha256.Sum256(data)
		catalogDoc, definition := doc, doc
		resolved, resolveErr := ResolveDocument(doc)
		if resolveErr == nil {
			catalogDoc = resolved.Catalog
			definition = resolved.Definition
			asset.inspectActions(definition)
			asset.EnvelopeUnknownFields = resolved.UnknownEnvelopeFields
		}
		asset.Name = firstNonEmpty(getString(catalogDoc, "metadata", "name"), strings.TrimSuffix(filepath.Base(relPath), filepath.Ext(relPath)))
		asset.Description = getString(catalogDoc, "metadata", "description")
		asset.Version = getString(catalogDoc, "metadata", "version")
		asset.ExecutionMode = normalizeMode(firstNonEmpty(
			getString(catalogDoc, "metadata", "execution_mode"),
			getString(catalogDoc, "metadata", "executionMode"),
			getString(catalogDoc, "execution_mode"),
		))
		asset.Labels = labelsMap(catalogDoc)
		asset.Reset = normalizeReset(firstNonEmpty(asset.Labels["reset"], getString(catalogDoc, "metadata", "reset")))
		asset.NodeCount = nodeCount(definition)
		candidate := asset.ExecutionMode == "observer" && asset.NodeCount > 0 && len(asset.unsafeNodes) == 0 && len(asset.EnvelopeUnknownFields) == 0
		if s.checks != nil || candidate {
			err := resolveErr
			if err == nil {
				var decoded *workflowv1.WorkflowDefinitionV2
				decoded, err = decodeGraph(definition)
				if candidate && err == nil && len(decoded.GetNodes()) == asset.NodeCount && decoded.GetMetadata().GetExecutionMode() == workflowv1.ExecutionMode_EXECUTION_MODE_OBSERVER {
					if typ == AssetTypeFlow && asset.Labels["intent"] == "performance" {
						asset.checkedObserver = CheckPerformanceInteraction(decoded, s.scenario) == nil
					} else {
						asset.checkedObserver = CheckObserverDefinition(decoded) == nil
					}
				}
			}
			if s.checks != nil {
				s.checks[relPath] = AuthoredChecks{
					SchemaError:          err,
					LegacyReset:          strings.EqualFold(getString(catalogDoc, "metadata", "labels", "reset"), "database") || strings.EqualFold(getString(catalogDoc, "metadata", "reset"), "database"),
					ExplicitConfirmation: labelBool(getString(catalogDoc, "metadata", "labels", "requires_confirmation"), "true", "yes"),
					RoutedIsolation:      labelBool(getString(catalogDoc, "metadata", "labels", "routed_isolation"), "true", "yes", "routed"),
				}
			}
		}
		asset.Requirements = s.requirementLinks(catalogDoc, relPath, requirementsByPath)
		asset.Selectors = extractSelectorRefs(definition)
		asset.Routes = extractRouteRefs(definition)
		asset.Dependencies = s.extractDependencyEdges(asset.ID, relPath, definition)
	}

	if entry, ok := registryByPath[relPath]; ok {
		asset.Order = entry.Order
		if asset.Description == "" {
			asset.Description = entry.Description
		}
		if len(asset.Requirements) == 0 {
			asset.Requirements = requirementLinksFromIDs(entry.Requirements, "registry")
		}
		if asset.Reset == "" {
			asset.Reset = normalizeReset(entry.Reset)
		}
		for _, fixture := range s.fixtureEdges(asset.ID, relPath, entry.Fixtures, "registry.fixtures") {
			if !hasDependencyEdge(asset.Dependencies, fixture) {
				asset.Dependencies = append(asset.Dependencies, fixture)
			}
		}
	}

	asset.Safety = safetyProfile(asset.ExecutionMode, asset.Reset, asset.Labels)
	if asset.Labels != nil && len(asset.Labels) == 0 {
		asset.Labels = nil
	}
	sortRequirementLinks(asset.Requirements)
	sortSelectorRefs(asset.Selectors)
	sortRouteRefs(asset.Routes)
	sortDependencyEdges(asset.Dependencies)

	return asset
}

func hasDependencyEdge(edges []DependencyEdge, candidate DependencyEdge) bool {
	for _, edge := range edges {
		if edge.FromAssetID == candidate.FromAssetID && edge.FromPath == candidate.FromPath && edge.ToPath == candidate.ToPath && edge.Kind == candidate.Kind && edge.Source == candidate.Source {
			return true
		}
	}
	return false
}

func (s scanner) scanRegistry() (RegistrySnapshot, error) {
	snapshot := RegistrySnapshot{Path: filepath.ToSlash(filepath.Join("bas", registryFileName))}
	data, err := s.source.read(snapshot.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return snapshot, nil
		}
		return snapshot, fmt.Errorf("read bas registry: %w", err)
	}
	snapshot.Exists = true

	var raw struct {
		Scenario    string          `json:"scenario"`
		GeneratedAt json.RawMessage `json:"generated_at"`
		Playbooks   []RegistryEntry `json:"playbooks"`
		Metadata    struct {
			ExecutionMode string `json:"execution_mode"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return snapshot, fmt.Errorf("parse bas registry: %w", err)
	}

	snapshot.Scenario = raw.Scenario
	snapshot.GeneratedAt = rawString(raw.GeneratedAt)
	snapshot.ExecutionMode = normalizeMode(raw.Metadata.ExecutionMode)
	snapshot.Entries = append(snapshot.Entries, raw.Playbooks...)
	sort.Slice(snapshot.Entries, func(i, j int) bool {
		return snapshot.Entries[i].File < snapshot.Entries[j].File
	})
	return snapshot, nil
}

func (s scanner) scanSeeds() ([]SeedContract, error) {
	files, err := s.source.filesIn("bas/seeds", true)
	if err != nil {
		return nil, fmt.Errorf("scan bas/seeds: %w", err)
	}
	seeds := make([]SeedContract, 0, len(files))
	for _, name := range files {
		seeds = append(seeds, SeedContract{ID: assetID(s.scenario, name), Scenario: s.scenario, Path: name, Name: strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))})
	}
	sortSeeds(seeds)
	return seeds, nil
}

func (s scanner) collectRequirementValidations() (map[string][]string, error) {
	result := make(map[string][]string)
	indexData, err := s.source.read("requirements/index.json")
	if err != nil {
		if os.IsNotExist(err) {
			return result, nil
		}
		return nil, fmt.Errorf("read requirements index: %w", err)
	}

	var index struct {
		Imports []string `json:"imports"`
	}
	if err := json.Unmarshal(indexData, &index); err != nil {
		return nil, fmt.Errorf("parse requirements index: %w", err)
	}

	for _, relModule := range index.Imports {
		if !fs.ValidPath(relModule) || !strings.HasSuffix(relModule, ".json") {
			return nil, fmt.Errorf("invalid requirement module path %q", relModule)
		}
		moduleData, err := s.source.read("requirements/" + relModule)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("read requirements module %s: %w", relModule, err)
		}
		var module struct {
			Requirements []struct {
				ID         string            `json:"id"`
				Validation []json.RawMessage `json:"validation"`
			} `json:"requirements"`
		}
		if err := json.Unmarshal(moduleData, &module); err != nil {
			return nil, fmt.Errorf("parse requirements module %s: %w", relModule, err)
		}
		for _, req := range module.Requirements {
			for _, raw := range req.Validation {
				// Some requirements also carry free-form validation notes. Only
				// structured references can link an asset to a requirement.
				if len(raw) > 0 && raw[0] == '"' {
					continue
				}
				var validation struct {
					Ref string `json:"ref"`
				}
				if err := json.Unmarshal(raw, &validation); err != nil {
					return nil, fmt.Errorf("parse validation ref in %s: %w", relModule, err)
				}
				ref := strings.TrimSpace(validation.Ref)
				if strings.HasPrefix(ref, "bas/") && strings.TrimSpace(req.ID) != "" {
					result[ref] = append(result[ref], strings.TrimSpace(req.ID))
				}
			}
		}
	}

	for ref := range result {
		result[ref] = normalizeStrings(result[ref])
	}
	return result, nil
}

func (s scanner) requirementLinks(doc map[string]any, relPath string, requirementsByPath map[string][]string) []RequirementLink {
	if ids := requirementsByPath[relPath]; len(ids) > 0 {
		return requirementLinksFromIDs(ids, "requirements.validation.ref")
	}

	var ids []string
	if requirement := strings.TrimSpace(getString(doc, "metadata", "requirement")); requirement != "" {
		ids = append(ids, requirement)
	}
	if raw := strings.TrimSpace(getString(doc, "metadata", "labels", "requirements_json")); raw != "" {
		var values []string
		if err := json.Unmarshal([]byte(raw), &values); err == nil {
			ids = append(ids, values...)
		}
	}
	return requirementLinksFromIDs(ids, "workflow.metadata")
}

func (s scanner) extractDependencyEdges(assetIDValue, relPath string, doc map[string]any) []DependencyEdge {
	var edges []DependencyEdge
	nodes, _ := doc["nodes"].([]any)
	for _, nodeAny := range nodes {
		node, ok := nodeAny.(map[string]any)
		if !ok {
			continue
		}
		nodeID := getStringFromMap(node, "id")
		for _, ref := range []struct {
			path   string
			source string
		}{
			{path: getString(node, "action", "subflow", "workflow_path"), source: nodeID + ".action.subflow.workflow_path"},
			{path: getString(node, "action", "subflow", "workflowPath"), source: nodeID + ".action.subflow.workflowPath"},
			{path: getString(node, "data", "workflowPath"), source: nodeID + ".data.workflowPath"},
		} {
			if strings.TrimSpace(ref.path) == "" {
				continue
			}
			edges = append(edges, s.edgeForPath(assetIDValue, relPath, ref.path, "subflow", ref.source))
		}
		if fixtureID := strings.TrimSpace(getString(node, "data", "workflowId")); strings.HasPrefix(fixtureID, "@fixture/") {
			slug := strings.TrimPrefix(fixtureID, "@fixture/")
			if idx := strings.Index(slug, "("); idx >= 0 {
				slug = slug[:idx]
			}
			slug = strings.TrimSpace(slug)
			if slug != "" {
				edges = append(edges, s.edgeForPath(assetIDValue, relPath, "actions/"+slug+".json", "fixture", nodeID+".data.workflowId"))
			}
		}
	}
	return dedupeEdges(edges)
}

func (s scanner) fixtureEdges(assetIDValue, relPath string, fixtures []string, source string) []DependencyEdge {
	edges := make([]DependencyEdge, 0, len(fixtures))
	for _, fixture := range fixtures {
		fixture = strings.TrimSpace(fixture)
		if fixture == "" {
			continue
		}
		edges = append(edges, s.edgeForPath(assetIDValue, relPath, "actions/"+fixture+".json", "fixture", source))
	}
	return dedupeEdges(edges)
}

func (s scanner) edgeForPath(assetIDValue, fromPath, targetPath, kind, source string) DependencyEdge {
	targetPath = normalizeWorkflowTargetPath(targetPath)
	edge := DependencyEdge{
		FromAssetID: assetIDValue,
		FromPath:    fromPath,
		ToPath:      targetPath,
		Kind:        kind,
		Source:      strings.Trim(source, "."),
	}
	if targetPath != "" {
		edge.ToAssetID = assetID(s.scenario, "bas/"+targetPath)
	}
	return edge
}

// MatchesSource binds execution to the exact bytes examined by validation.
func (a WorkflowAsset) MatchesSource(data []byte) bool { return sha256.Sum256(data) == a.sourceDigest }

func assetID(scenario, path string) string {
	return scenario + ":" + filepath.ToSlash(path)
}
