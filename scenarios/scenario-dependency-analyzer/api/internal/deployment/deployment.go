// Package deployment provides deployment analysis, fitness scoring, and bundle
// manifest generation for scenarios targeting different deployment tiers.
//
// This package is the domain owner for:
//   - Dependency DAG construction (resource + scenario trees)
//   - Tier fitness scoring (desktop, server, mobile, saas, enterprise)
//   - Bundle manifest generation (files, services, swaps, secrets)
//   - Metadata gap analysis (missing tier-feasibility blocks and tier definitions)
//
// The main entry point is BuildReport, which orchestrates the full analysis workflow.
package deployment

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	deployability "github.com/vrooli/vrooli/packages/deployability"
	"github.com/vrooli/vrooli/scenarios/scenario-dependency-analyzer/api/internal/config"

	"github.com/vrooli/api-core/storage"

	types "github.com/vrooli/vrooli/scenarios/scenario-dependency-analyzer/api/internal/types"
)

const (
	// ReportVersion tracks the schema version of deployment reports.
	ReportVersion = 2
	// Reports are derived diagnostics. Legacy path-expanded reports can be many
	// gigabytes; never deserialize them just to decide whether to recompute.
	maxReportBytes = 32 << 20
)

// BuildReport orchestrates the full deployment analysis workflow.
// It builds the dependency DAG, computes tier aggregates, generates bundle manifests,
// and identifies metadata gaps.
func BuildReport(scenarioName, scenarioPath, scenariosDir string, cfg *types.Manifest) *types.DeploymentAnalysisReport {
	return BuildReportWithOptions(scenarioName, scenarioPath, scenariosDir, cfg, DependencyBuildOptions{})
}

// BuildReportContext shares the owner expansion cache while honoring the
// server-owned operation deadline. A canceled partial report is never published.
func BuildReportContext(ctx context.Context, scenarioName, scenarioPath, scenariosDir string, cfg *types.Manifest) (*types.DeploymentAnalysisReport, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	report := BuildReportWithOptions(scenarioName, scenarioPath, scenariosDir, cfg, DependencyBuildOptions{bundleGraph: &bundleDependencyGraph{ctx: ctx, children: make(map[string][]types.DeploymentDependencyNode)}})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return report, nil
}

func BuildReportWithOptions(scenarioName, scenarioPath, scenariosDir string, cfg *types.Manifest, options DependencyBuildOptions) *types.DeploymentAnalysisReport {
	if cfg == nil {
		return nil
	}

	generatedAt := time.Now().UTC()
	if options.bundleGraph == nil {
		options.bundleGraph = &bundleDependencyGraph{ctx: context.Background(), children: make(map[string][]types.DeploymentDependencyNode)}
	}
	visited := map[string]struct{}{}
	visited[config.NormalizeName(scenarioName)] = struct{}{}
	nodes := BuildDependencyNodeListWithOptions(scenariosDir, scenarioName, cfg, visited, options)
	aggregateNodes := append([]types.DeploymentDependencyNode{}, nodes...)
	if root := buildRootScenarioNode(scenarioName, scenarioPath, cfg); root != nil {
		aggregateNodes = append(aggregateNodes, *root)
	}
	aggregates := computeTierAggregatesWithChildren(aggregateNodes, options.bundleGraph.childrenOf)
	manifest := buildBundleManifest(scenarioName, scenarioPath, generatedAt, nodes, cfg, options.bundleGraph.childrenOf)

	// Extract known tiers from aggregates
	knownTiers := make([]string, 0, len(aggregates))
	for tier := range aggregates {
		knownTiers = append(knownTiers, tier)
	}
	// Also check the config for tier definitions
	if cfg.TierFeasibility != nil && cfg.TierFeasibility.Tiers != nil {
		for tier := range cfg.TierFeasibility.Tiers {
			found := false
			for _, kt := range knownTiers {
				if kt == tier {
					found = true
					break
				}
			}
			if !found {
				knownTiers = append(knownTiers, tier)
			}
		}
	}
	// Add standard tiers if none found
	if len(knownTiers) == 0 {
		knownTiers = []string{
			string(deployability.TierLocal),
			string(deployability.TierDesktop),
			string(deployability.TierMobile),
			string(deployability.TierSaaS),
			string(deployability.TierEnterprise),
		}
	}
	sort.Strings(knownTiers)

	gaps := AnalyzeGaps(scenarioName, scenarioPath, scenariosDir, nodes, knownTiers)

	return &types.DeploymentAnalysisReport{
		Scenario:      scenarioName,
		ReportVersion: ReportVersion,
		GeneratedAt:   generatedAt,
		Provenance: types.DeploymentVerdictProvenance{
			Analyzer:        "scenario-dependency-analyzer",
			AnalyzerVersion: "2",
			ComputedAt:      generatedAt,
		},
		Dependencies:   nodes,
		Aggregates:     aggregates,
		BundleManifest: manifest,
		MetadataGaps:   gaps,
	}
}

func buildRootScenarioNode(scenarioName, scenarioPath string, cfg *types.Manifest) *types.DeploymentDependencyNode {
	if cfg == nil || cfg.TierFeasibility == nil {
		return nil
	}

	required := true
	enabled := true
	node := &types.DeploymentDependencyNode{
		Name:     scenarioName,
		Type:     "scenario",
		Path:     scenarioPath,
		Required: &required,
		Enabled:  &enabled,
		Source:   "root",
	}

	if len(cfg.TierFeasibility.Tiers) > 0 {
		node.TierSupport = convertTierTierMap(cfg.TierFeasibility.Tiers)
	}

	if node.Requirements == nil && len(node.TierSupport) == 0 {
		return nil
	}

	return node
}

// PersistReport saves the deployment report to canonical scenario runtime storage.
func PersistReport(scenarioPath string, report *types.DeploymentAnalysisReport) error {
	if report == nil {
		return nil
	}
	if isSyntheticReportSubject(scenarioPath, report) {
		// Dot-prefixed subjects are isolated test scenarios, not canonical
		// storage owners. Keep their report request-scoped instead of creating
		// durable per-run files in the global scenario data root. An oversized
		// legacy report for this exact subject cannot be loaded or reused, so
		// retire it only after the caller has successfully rebuilt the report.
		reportPath, err := legacyReportPathForScenario(scenarioPath)
		if err != nil {
			return err
		}
		return removeOversizedLegacyReport(reportPath)
	}
	reportPath, err := reportPathForScenario(scenarioPath)
	if err != nil {
		return err
	}
	report.Provenance.InputDigest = digestManifestInputs(scenarioPath, report)
	// Persisted reports are written only after being recomputed against the
	// current inputs. Clear a stale marker if the caller is refreshing a loaded
	// report in place.
	report.Stale = false
	reportDir := filepath.Dir(reportPath)
	if err := os.MkdirAll(reportDir, 0o750); err != nil {
		return err
	}
	if existing, err := LoadReport(scenarioPath); err == nil && existing != nil {
		if reportsEqualIgnoringGeneratedAt(existing, report) {
			report.GeneratedAt = existing.GeneratedAt
			report.BundleManifest.GeneratedAt = existing.BundleManifest.GeneratedAt
		}
	}

	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if existingData, err := readReportBytes(reportPath); err == nil && string(existingData) == string(data) {
		return retireLegacyReport(scenarioPath, reportPath)
	}
	tmpPath := reportPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, reportPath); err != nil {
		return err
	}
	return retireLegacyReport(scenarioPath, reportPath)
}

// retireLegacyReport removes the old subject-owned copy only after the
// canonical owner copy has been persisted and read back successfully.
func retireLegacyReport(scenarioPath, reportPath string) error {
	legacyPath, err := legacyReportPathForScenario(scenarioPath)
	if err != nil {
		return err
	}
	if filepath.Clean(legacyPath) == filepath.Clean(reportPath) {
		return nil
	}
	if _, err := readReportBytes(reportPath); err != nil {
		return fmt.Errorf("verify owner deployment report before retiring subject copy: %w", err)
	}
	if err := os.Remove(legacyPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("retire subject-owned deployment report copy: %w", err)
	}
	return nil
}

func isSyntheticReportSubject(scenarioPath string, report *types.DeploymentAnalysisReport) bool {
	pathSubject := filepath.Base(filepath.Clean(scenarioPath))
	reportSubject := strings.TrimSpace(report.Scenario)
	return strings.HasPrefix(pathSubject, ".") || strings.HasPrefix(reportSubject, ".")
}

func removeOversizedLegacyReport(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect oversized legacy deployment report: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() <= maxReportBytes {
		return nil
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove oversized legacy deployment report: %w", err)
	}
	return nil
}

// digestManifestInputs hashes the service manifest and every declared resource
// or child scenario manifest reachable from the report. Missing inputs are
// included as explicit markers, so a missing file cannot silently look current.
func digestManifestInputs(scenarioPath string, report *types.DeploymentAnalysisReport) string {
	paths := map[string]struct{}{}
	add := func(path string) {
		if strings.TrimSpace(path) != "" {
			paths[filepath.Clean(path)] = struct{}{}
		}
	}
	add(filepath.Join(scenarioPath, ".vrooli", "service.json"))
	root := filepath.Dir(filepath.Dir(scenarioPath))
	var walk func([]types.DeploymentDependencyNode)
	walk = func(nodes []types.DeploymentDependencyNode) {
		for _, node := range nodes {
			switch node.Type {
			case "resource":
				add(filepath.Join(root, "resources", node.Name, "resource.json"))
			case "scenario":
				if node.Path != "" {
					add(filepath.Join(node.Path, ".vrooli", "service.json"))
				}
			}
			walk(node.Children)
		}
	}
	if report != nil {
		walk(report.Dependencies)
	}

	pathsList := make([]string, 0, len(paths))
	for path := range paths {
		pathsList = append(pathsList, path)
	}
	sort.Strings(pathsList)
	h := sha256.New()
	for _, path := range pathsList {
		_, _ = h.Write([]byte(path))
		data, readErr := os.ReadFile(path) // #nosec G304 -- paths are derived from the scenario workspace and manifest names.
		if readErr != nil {
			_, _ = h.Write([]byte("\x00missing\x00"))
			continue
		}
		_, _ = h.Write([]byte("\x00"))
		_, _ = h.Write(data)
		_, _ = h.Write([]byte("\x00"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func reportsEqualIgnoringGeneratedAt(a, b *types.DeploymentAnalysisReport) bool {
	if a == nil || b == nil {
		return a == b
	}

	cloneA, err := cloneReport(a)
	if err != nil {
		return false
	}
	cloneB, err := cloneReport(b)
	if err != nil {
		return false
	}

	cloneA.GeneratedAt = time.Time{}
	cloneA.BundleManifest.GeneratedAt = time.Time{}
	cloneB.GeneratedAt = time.Time{}
	cloneB.BundleManifest.GeneratedAt = time.Time{}

	return reflect.DeepEqual(cloneA, cloneB)
}

func cloneReport(report *types.DeploymentAnalysisReport) (*types.DeploymentAnalysisReport, error) {
	data, err := json.Marshal(report)
	if err != nil {
		return nil, err
	}
	var cloned types.DeploymentAnalysisReport
	if err := json.Unmarshal(data, &cloned); err != nil {
		return nil, err
	}
	return &cloned, nil
}

// LoadReport loads a previously saved deployment report.
func LoadReport(scenarioPath string) (*types.DeploymentAnalysisReport, error) {
	reportPath, err := reportPathForScenario(scenarioPath)
	if err != nil {
		return nil, err
	}
	data, err := readReportBytes(reportPath)
	legacy := false
	if os.IsNotExist(err) {
		legacyPath, pathErr := legacyReportPathForScenario(scenarioPath)
		if pathErr != nil {
			return nil, pathErr
		}
		data, err = readReportBytes(legacyPath)
		legacy = err == nil
	}
	if err != nil {
		return nil, err
	}
	var report types.DeploymentAnalysisReport
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, err
	}
	currentDigest := digestManifestInputs(scenarioPath, &report)
	// An absent digest is also stale: it represents a legacy or manually
	// authored report whose inputs were never proven. Keep the report available
	// for diagnostics, but make the stale state explicit to every consumer.
	report.Stale = report.ReportVersion != ReportVersion || strings.TrimSpace(report.Provenance.InputDigest) == "" || report.Provenance.InputDigest != currentDigest
	if legacy && !isSyntheticReportSubject(scenarioPath, &report) {
		legacyPath, pathErr := legacyReportPathForScenario(scenarioPath)
		if pathErr != nil {
			return nil, pathErr
		}
		if err := moveLegacyReport(reportPath, legacyPath, data); err != nil {
			return nil, fmt.Errorf("move scenario dependency report into its owner storage: %w", err)
		}
	}
	return &report, nil
}

func moveLegacyReport(destination, source string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(destination), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(destination), ".deployment-report-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, destination); err != nil {
		return err
	}
	verified, err := readReportBytes(destination)
	if err != nil {
		return err
	}
	if !bytes.Equal(verified, data) {
		return fmt.Errorf("migrated report verification failed")
	}
	return os.Remove(source)
}

func readReportBytes(path string) ([]byte, error) {
	f, err := os.Open(path) // #nosec G304 -- path is resolved from canonical scenario storage.
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > maxReportBytes {
		return nil, fmt.Errorf("deployment report exceeds %d bytes; rebuild it from current declarations", maxReportBytes)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxReportBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxReportBytes {
		return nil, fmt.Errorf("deployment report exceeds %d bytes; rebuild it from current declarations", maxReportBytes)
	}
	return data, nil
}

func reportPathForScenario(scenarioPath string) (string, error) {
	scenarioName := filepath.Base(filepath.Clean(scenarioPath))
	if scenarioName == "." || scenarioName == string(filepath.Separator) || scenarioName == "" {
		return "", fmt.Errorf("resolve scenario report path: invalid scenario path %q", scenarioPath)
	}
	resolver, err := storage.NewResolver(storage.ResolverConfig{
		AppID:   "vrooli",
		Profile: storage.ProfileAuto,
	})
	if err != nil {
		return "", fmt.Errorf("create storage resolver: %w", err)
	}
	return resolver.Path(
		storage.Options{ScenarioID: "scenario-dependency-analyzer"},
		storage.ClassData,
		filepath.Join("deployment-reports", scenarioName, "deployment-report.json"),
	)
}

func legacyReportPathForScenario(scenarioPath string) (string, error) {
	scenarioName := filepath.Base(filepath.Clean(scenarioPath))
	if scenarioName == "." || scenarioName == string(filepath.Separator) || scenarioName == "" {
		return "", fmt.Errorf("resolve legacy scenario report path: invalid scenario path %q", scenarioPath)
	}
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		return "", fmt.Errorf("create storage resolver: %w", err)
	}
	return resolver.Path(storage.Options{ScenarioID: scenarioName}, storage.ClassData, filepath.Join("deployment", "deployment-report.json"))
}
