package main

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/vrooli/api-core/discovery"

	"git-control-tower/internal/baseline"

	"github.com/vrooli/cli-core/cliutil"
	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
	"github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs/runs_v1connect"
)

// baselineRunsClient wraps test-genie's RunsService Connect-RPC for pin/unpin/
// compare. The URL is resolved through service discovery on every call so the
// client survives test-genie restarts.
type baselineRunsClient struct {
	httpClient *http.Client
	resolveURL func(ctx context.Context) (string, error)
}

func newBaselineRunsClient(timeout time.Duration) baselineRunsClient {
	return baselineRunsClient{
		httpClient: &http.Client{Timeout: timeout},
		resolveURL: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "test-genie")
		},
	}
}

func (c baselineRunsClient) client(ctx context.Context) (runs_v1connect.RunsServiceClient, error) {
	return testGenieRunsService(ctx, c.httpClient, c.resolveURL)
}

func (c baselineRunsClient) PinRun(ctx context.Context, scenario, runID, pinnedBy, reason string) error {
	cl, err := c.client(ctx)
	if err != nil {
		return err
	}
	_, err = cl.PinRun(ctx, connect.NewRequest(&runspb.PinRunRequest{
		Target: scenario, RunId: runID, PinnedBy: pinnedBy, Reason: reason,
	}))
	return err
}

func (c baselineRunsClient) UnpinRun(ctx context.Context, scenario, runID, pinnedBy string) error {
	cl, err := c.client(ctx)
	if err != nil {
		return err
	}
	_, err = cl.UnpinRun(ctx, connect.NewRequest(&runspb.UnpinRunRequest{
		Target: scenario, RunId: runID, PinnedBy: pinnedBy,
	}))
	return err
}

func (c baselineRunsClient) CompareRuns(ctx context.Context, scenario, runIDA, runIDB, phase string) (baseline.CompareResult, error) {
	cl, err := c.client(ctx)
	if err != nil {
		return baseline.CompareResult{}, err
	}
	resp, err := cl.CompareRuns(ctx, connect.NewRequest(&runspb.CompareRunsRequest{
		Target: scenario, RunIdA: runIDA, RunIdB: runIDB, Phase: phase,
	}))
	if err != nil {
		return baseline.CompareResult{}, err
	}
	out := baseline.CompareResult{Comparison: resp.Msg, Verdict: resp.Msg.GetVerdict(), Phases: append([]*runspb.PhaseDiff(nil), resp.Msg.GetPhases()...)}
	return out, nil
}

// ListRunArtifacts consumes Test Genie's typed, path-free evidence catalog.
func (c baselineRunsClient) ListRunArtifacts(ctx context.Context, scenario, runID string) (baseline.ArtifactCatalog, error) {
	cl, err := c.client(ctx)
	if err != nil {
		return baseline.ArtifactCatalog{}, err
	}
	resp, err := cl.ListRunArtifacts(ctx, connect.NewRequest(&runspb.ListRunArtifactsRequest{
		Target: scenario, RunId: runID,
	}))
	if err != nil {
		return baseline.ArtifactCatalog{}, err
	}
	return baseline.ArtifactCatalog{
		RunID:            runID,
		SchemaVersion:    int(resp.Msg.GetSchemaVersion()),
		Digest:           resp.Msg.GetDigest(),
		Artifacts:        resp.Msg.GetArtifacts(),
		LegacyDiscovered: resp.Msg.GetLegacyDiscovered(),
		DegradedReasons:  resp.Msg.GetDegradedReasons(),
	}, nil
}

// CompareRunVisuals asks test-genie (the owner of the visual analyzer) to
// compare two runs' captures and returns the neutral per-page deltas GCT renders
// as the advisory "changed" tier.
func (c baselineRunsClient) CompareRunVisuals(ctx context.Context, scenario, baseRunID, curRunID string) ([]baseline.VisualDelta, error) {
	cl, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := cl.CompareRunVisuals(ctx, connect.NewRequest(&runspb.CompareRunVisualsRequest{
		Target: scenario, BaseRunId: baseRunID, CurrentRunId: curRunID,
	}))
	if err != nil {
		return nil, err
	}
	out := make([]baseline.VisualDelta, 0, len(resp.Msg.GetDeltas()))
	for _, d := range resp.Msg.GetDeltas() {
		out = append(out, baseline.VisualDelta{
			Page:            d.GetPage(),
			Label:           d.GetLabel(),
			Status:          d.GetStatus(),
			ChangedFraction: d.GetChangedFraction(),
		})
	}
	return out, nil
}

// CaptureMissingEvidence runs only the visual-producing phase with baseline
// capture depth. It is deliberately separate from baselineExecutor.StartRun:
// a missing-evidence repair must never re-run the comprehensive suite.
func (c baselineRunsClient) CaptureMissingEvidence(ctx context.Context, scenario, _ string, kinds []string) (string, error) {
	request, err := missingEvidenceStartRequest(scenario, kinds)
	if err != nil {
		return "", err
	}
	cl, err := c.client(ctx)
	if err != nil {
		return "", err
	}
	started, err := startBaselineRunWithRetry(ctx, func() (*connect.Response[runspb.StartRunResponse], error) {
		return cl.StartRun(ctx, request)
	})
	if err != nil {
		return "", err
	}
	runID := started.Msg.GetRunId()
	if strings.TrimSpace(runID) == "" {
		return "", fmt.Errorf("test-genie returned no missing-evidence run id")
	}
	waited, err := waitForBaselineTerminal(ctx, func() (*connect.Response[runspb.WaitRunResponse], error) {
		return cl.WaitRun(ctx, connect.NewRequest(&runspb.WaitRunRequest{Target: scenario, RunId: runID, TimeoutSeconds: baselineWaitSliceSeconds}))
	})
	if err != nil {
		return "", err
	}
	terminal := waited.Msg.GetTerminalRun()
	if terminal == nil || waited.Msg.GetTerminalSnapshotSchemaVersion() == 0 {
		return "", fmt.Errorf("missing-evidence run %s has no canonical terminal snapshot", runID)
	}
	if terminal.GetStatus() != "passed" {
		return "", fmt.Errorf("missing-evidence run %s ended with status %s", runID, terminal.GetStatus())
	}
	return runID, nil
}

func missingEvidenceStartRequest(scenario string, kinds []string) (*connect.Request[runspb.StartRunRequest], error) {
	if !slices.Contains(kinds, "visual") {
		return nil, fmt.Errorf("unsupported missing evidence kinds: %s", strings.Join(kinds, ", "))
	}
	request := connect.NewRequest(&runspb.StartRunRequest{
		Target:         scenario,
		Phases:         []string{"experience"},
		CaptureProfile: "baseline",
	})
	request.Header().Set(cliutil.HeaderCaller, baselineAdmissionCaller+":missing-evidence")
	return request, nil
}
