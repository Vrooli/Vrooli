package requirements

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/vrooli/freshness-go/treedigest"
	"github.com/vrooli/vrooli/packages/artifactpaths"

	"test-genie/internal/orchestrator/phases"
	"test-genie/internal/requirements/discovery"
	"test-genie/internal/requirements/evidence"
	"test-genie/internal/requirements/snapshot"
	"test-genie/internal/requirements/types"
	sharedartifacts "test-genie/internal/shared/artifacts"
	sharedruns "test-genie/internal/shared/runs"
)

// PublishRunSnapshot rebuilds the evidence view from a recorded run. Only
// explicitly recorded observations can contribute. This path never updates
// the checked-in requirements, validation declarations, or PRD checkboxes.
func (s *Service) PublishRunSnapshot(ctx context.Context, scenarioDir, runID string) (*snapshot.Snapshot, error) {
	if !sharedruns.ValidRunID(runID) {
		return nil, fmt.Errorf("invalid suite run ID %q", runID)
	}
	artifactRoot, err := s.artifactRoot(scenarioDir)
	if err != nil {
		return nil, fmt.Errorf("resolve requirement artifact root: %w", err)
	}
	retained, err := sharedruns.NewIndex(artifactRoot).ReadTerminalSnapshot(runID)
	if err != nil {
		return nil, fmt.Errorf("read terminal suite %s: %w", runID, err)
	}
	run := retained.Run
	if run.Scenario != filepath.Base(filepath.Clean(scenarioDir)) || run.CompletedAt.IsZero() ||
		run.Status == sharedruns.StatusAborted || run.TreeDigest == "" || len(run.Phases) == 0 {
		return nil, fmt.Errorf("suite %s has no completed scenario evidence for %s", runID, scenarioDir)
	}
	var result struct {
		SourceStable bool                     `json:"sourceStable"`
		Phases       []phases.ExecutionResult `json:"phases"`
	}
	if err := json.Unmarshal(retained.Result, &result); err != nil {
		return nil, fmt.Errorf("decode terminal suite %s: %w", runID, err)
	}
	if !result.SourceStable || len(result.Phases) == 0 {
		return nil, fmt.Errorf("suite %s has no stable phase evidence", runID)
	}

	files, err := discovery.NewStrict(s.reader).Discover(ctx, scenarioDir)
	if err != nil {
		return nil, fmt.Errorf("registry discovery: %w", err)
	}
	index, err := s.parser.ParseAll(ctx, files)
	if err != nil {
		return nil, fmt.Errorf("registry parsing: %w", err)
	}
	if index.HasErrors() {
		return nil, fmt.Errorf("registry incomplete: %v", index.Errors)
	}

	bundle := types.NewEvidenceBundle()
	bundle.PhaseResults = convertPhaseResults(result.Phases)
	records, err := evidence.LoadRunPhaseResults(ctx, s.reader, artifactRoot, runID)
	if err != nil {
		return nil, fmt.Errorf("read phase observations for %s: %w", runID, err)
	}
	bundle.PhaseResults.Merge(records)
	if err := s.enricher.Enrich(ctx, index, bundle); err != nil {
		return nil, fmt.Errorf("enrich requirement snapshot: %w", err)
	}

	snap, err := s.snapshotBuilder.Build(ctx, index, s.enricher.ComputeSummary(index.Modules))
	if err != nil {
		return nil, fmt.Errorf("build requirement snapshot: %w", err)
	}
	snap.ScenarioName = run.Scenario
	snap.Suite = &snapshot.SuiteEvidence{
		RunID: runID, CompletedAt: run.CompletedAt, TreeDigest: run.TreeDigest,
	}
	for _, phase := range run.Phases {
		snap.Suite.Phases = append(snap.Suite.Phases, snapshot.SuitePhase{Name: phase.Name, Status: phase.Status})
	}

	digest, err := treedigest.Compute(scenarioDir)
	if err != nil {
		return nil, fmt.Errorf("compute current source fingerprint: %w", err)
	}
	if digest != run.TreeDigest {
		return nil, fmt.Errorf("suite %s does not match the current scenario source", runID)
	}
	latest, err := sharedartifacts.LatestRunID(artifactRoot)
	if err != nil {
		return nil, err
	}
	if latest != runID {
		return nil, fmt.Errorf("suite %s is not the latest recorded suite (%s)", runID, latest)
	}

	if err := s.writeSnapshot(artifactRoot, snap); err != nil {
		return nil, err
	}
	return snap, nil
}

func (s *Service) writeSnapshot(artifactRoot string, snap *snapshot.Snapshot) error {
	path := artifactpaths.RequirementsSnapshotPath(artifactRoot)
	if err := s.writer.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create requirements snapshot directory: %w", err)
	}
	if err := snapshot.WriteSnapshot(s.writer, path, snap); err != nil {
		return fmt.Errorf("write requirements snapshot: %w", err)
	}
	return nil
}
