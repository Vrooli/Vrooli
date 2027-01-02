package policy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliutil"
	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
	"github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs/runs_v1connect"
	"test-genie/internal/orchestrator/phasepolicy"
)

const findingsArtifactKind = "findings.report"
const maxFindingsArtifactBytes = 32 << 20

type runEvidenceClient interface {
	GetRun(context.Context, *connect.Request[runspb.GetRunRequest]) (*connect.Response[runspb.GetRunResponse], error)
	ListRunArtifacts(context.Context, *connect.Request[runspb.ListRunArtifactsRequest]) (*connect.Response[runspb.ListRunArtifactsResponse], error)
	GetRunArtifact(context.Context, *connect.Request[runspb.GetRunArtifactRequest]) (*connect.Response[runspb.GetRunArtifactResponse], error)
}

var newRunEvidenceClient = func(api *cliutil.APIClient) (runEvidenceClient, error) {
	if api == nil || strings.TrimSpace(api.BaseURL()) == "" {
		return nil, errors.New("test-genie API base URL is not configured")
	}
	return runs_v1connect.NewRunsServiceClient(http.DefaultClient, strings.TrimRight(api.BaseURL(), "/")), nil
}

type artifactFetcher func(path string, w io.Writer) (int64, error)

// loadRunReceipt reads the existing run index, descriptor snapshot, artifact
// catalog, and canonical findings report. A missing or unavailable findings
// artifact remains explicit evidence and is never treated as an empty scan.
func loadRunReceipt(ctx context.Context, client runEvidenceClient, fetch artifactFetcher, target, runID string) (Receipt, error) {
	response, err := client.GetRun(ctx, connect.NewRequest(&runspb.GetRunRequest{Target: target, RunId: runID}))
	if err != nil {
		return Receipt{}, fmt.Errorf("read Test Genie run receipt: %w", err)
	}
	if response == nil || response.Msg == nil || response.Msg.GetRun() == nil {
		return Receipt{}, errors.New("Test Genie returned no run receipt")
	}
	run := response.Msg.GetRun()
	if run.GetRunId() != runID || normalizeTarget(run.GetTarget()) != normalizeTarget(target) {
		return Receipt{}, errors.New("Test Genie returned a run receipt with mismatched scenario or run identity")
	}

	receipt, err := projectRun(run)
	if err != nil {
		return Receipt{}, err
	}

	catalog, err := client.ListRunArtifacts(ctx, connect.NewRequest(&runspb.ListRunArtifactsRequest{
		Target: target, RunId: runID, Kinds: []string{findingsArtifactKind},
	}))
	if err != nil {
		receipt.FindingsArtifact = ArtifactEvidence{State: "unavailable", Kind: findingsArtifactKind, ReasonCode: "artifact_catalog_unavailable"}
		return receipt, nil
	}
	if catalog == nil || catalog.Msg == nil {
		receipt.FindingsArtifact = ArtifactEvidence{State: "unavailable", Kind: findingsArtifactKind, ReasonCode: "artifact_catalog_empty_response"}
		return receipt, nil
	}
	catalogDigest := catalog.Msg.GetDigest()
	var artifact *runspb.ArtifactRef
	for _, candidate := range catalog.Msg.GetArtifacts() {
		if candidate.GetKind() != findingsArtifactKind {
			continue
		}
		if artifact != nil {
			receipt.FindingsArtifact = ArtifactEvidence{State: "unavailable", Kind: findingsArtifactKind, ReasonCode: "artifact_catalog_ambiguous"}
			return receipt, nil
		}
		artifact = candidate
	}
	if artifact == nil {
		receipt.FindingsArtifact = ArtifactEvidence{State: "missing", Kind: findingsArtifactKind, CatalogDigest: catalogDigest, ReasonCode: "findings_artifact_not_listed"}
		return receipt, nil
	}

	evidence := ArtifactEvidence{
		State: "unavailable", Kind: artifact.GetKind(), ArtifactID: artifact.GetId(),
		CatalogDigest: catalogDigest, Provenance: artifact.GetProvenance().String(), SizeBytes: artifact.GetSizeBytes(),
	}
	metadata, err := client.GetRunArtifact(ctx, connect.NewRequest(&runspb.GetRunArtifactRequest{
		Target: target, RunId: runID, ArtifactId: artifact.GetId(),
	}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound {
			evidence.State, evidence.ReasonCode = "missing", "findings_artifact_disappeared"
		} else {
			evidence.ReasonCode = "artifact_metadata_unavailable"
		}
		receipt.FindingsArtifact = evidence
		return receipt, nil
	}
	if metadata == nil || metadata.Msg == nil || metadata.Msg.GetArtifact() == nil {
		evidence.ReasonCode = "artifact_metadata_empty_response"
		receipt.FindingsArtifact = evidence
		return receipt, nil
	}
	ref := metadata.Msg.GetArtifact()
	wantPath := findingsArtifactAccessPath(target, runID, artifact.GetId())
	if ref.GetId() != artifact.GetId() || ref.GetAccessPath() != wantPath || ref.GetAccessCapability() != runspb.ArtifactAccessCapability_ARTIFACT_ACCESS_CAPABILITY_STREAM {
		evidence.ReasonCode = "artifact_access_identity_mismatch"
		receipt.FindingsArtifact = evidence
		return receipt, nil
	}
	if ref.GetSizeBytes() < 0 || ref.GetSizeBytes() > maxFindingsArtifactBytes {
		evidence.ReasonCode = "findings_artifact_size_out_of_bounds"
		receipt.FindingsArtifact = evidence
		return receipt, nil
	}
	var payload strings.Builder
	bounded := &boundedWriter{writer: &payload, limit: maxFindingsArtifactBytes}
	written, err := fetch(wantPath, bounded)
	if err != nil {
		evidence.ReasonCode = "artifact_download_unavailable"
		receipt.FindingsArtifact = evidence
		return receipt, nil
	}
	if written != ref.GetSizeBytes() || written < 0 {
		evidence.ReasonCode = "artifact_size_mismatch"
		receipt.FindingsArtifact = evidence
		return receipt, nil
	}
	raw := []byte(payload.String())
	digest := sha256.Sum256(raw)
	evidence.SHA256 = "sha256:" + hex.EncodeToString(digest[:])
	findings, err := parseFindingsArtifact(raw, run.GetTarget(), run.GetRunId())
	if err != nil {
		evidence.ReasonCode = "findings_artifact_invalid"
		receipt.FindingsArtifact = evidence
		return receipt, nil
	}
	receipt.FindingsArtifact = evidence
	receipt.FindingsArtifact.State = "available"
	receipt.FindingsArtifact.CatalogDigest = catalog.Msg.GetDigest()
	if !applyFindings(&receipt, findings) {
		receipt.FindingsArtifact.State = "partial"
		receipt.FindingsArtifact.ReasonCode = "findings_projection_incomplete"
	}
	return receipt, nil
}

type boundedWriter struct {
	writer io.Writer
	limit  int64
	wrote  int64
}

func (w *boundedWriter) Write(data []byte) (int, error) {
	if int64(len(data)) > w.limit-w.wrote {
		return 0, errors.New("artifact exceeds policy replay read limit")
	}
	n, err := w.writer.Write(data)
	w.wrote += int64(n)
	return n, err
}

func projectRun(run *runspb.RunInfo) (Receipt, error) {
	identity := SourceIdentity{
		Scenario: run.GetTarget(), RunID: run.GetRunId(), RunStatus: run.GetStatus(),
		StartedAt: run.GetStartedAt(), CompletedAt: run.GetCompletedAt(),
		GitSHA: run.GetGitSha(), GitBranch: run.GetGitBranch(), GitDirty: run.GetGitDirty(),
		TreeDigest: run.GetTreeDigest(), SourceScope: run.GetSourceScope(),
		EvidenceTier: run.GetEvidenceTier(), SourceStable: run.GetSourceStable(),
		Preset: run.GetPreset(), CaptureProfile: run.GetCaptureProfile(), GateQuality: run.GetGateQuality(),
		PlannedPhases:  append([]string(nil), run.GetPlannedPhases()...),
		PhaseSetDigest: run.GetPhaseSetDigest(), DescriptorSnapshotVersion: run.GetDescriptorSnapshotSchemaVersion(),
		DescriptorSnapshotDigest: run.GetDescriptorSnapshotDigest(), ConfigurationFingerprint: run.GetExecutionConfigurationFingerprint(),
	}
	phaseInfo := make(map[string]*runspb.PhaseInfo, len(run.GetPhases()))
	for _, phase := range run.GetPhases() {
		if phase != nil {
			name := normalize(phase.GetName())
			if phaseInfo[name] != nil {
				return Receipt{}, invalid("duplicate retained phase result for %q", name)
			}
			phaseInfo[name] = phase
		}
	}
	descriptorByName := map[string]*runspb.RunPhaseDescriptor{}
	if snapshot := run.GetDescriptorSnapshot(); snapshot != nil {
		if snapshot.GetDigest() != "" && identity.DescriptorSnapshotDigest != "" && snapshot.GetDigest() != identity.DescriptorSnapshotDigest {
			return Receipt{}, invalid("frozen descriptor snapshot digest does not match the run receipt")
		}
		if snapshot.GetSchemaVersion() != 0 && identity.DescriptorSnapshotVersion != 0 && snapshot.GetSchemaVersion() != identity.DescriptorSnapshotVersion {
			return Receipt{}, invalid("frozen descriptor snapshot schema version does not match the run receipt")
		}
		for _, descriptor := range snapshot.GetPhases() {
			if descriptor != nil {
				name := normalize(descriptor.GetPhase())
				if descriptorByName[name] != nil {
					return Receipt{}, invalid("duplicate frozen phase descriptor for %q", name)
				}
				descriptorByName[name] = descriptor
			}
		}
	}

	planned := append([]string(nil), identity.PlannedPhases...)
	phases := make([]Phase, 0, len(planned))
	for _, name := range planned {
		key := strings.ToLower(strings.TrimSpace(name))
		phase := Phase{PhaseEvidence: PhaseEvidence{Name: name, Status: "missing"}}
		if info := phaseInfo[key]; info != nil {
			phase.Status = info.GetStatus()
			phase.DurationMS = int64(math.Round(info.GetDurationSeconds() * 1000))
		}
		if descriptor := descriptorByName[key]; descriptor != nil {
			policy := descriptor.GetPolicy()
			if policy != nil {
				phase.Policy = phasepolicy.Policy{
					Selection:         phasepolicy.SelectionPolicy(policy.GetSelection()),
					ProviderReadiness: phasepolicy.ProviderReadinessPolicy(policy.GetProviderReadiness()),
					ProviderLifecycle: phasepolicy.ProviderLifecyclePolicy(policy.GetProviderLifecycle()),
					Freshness:         phasepolicy.FreshnessPolicy(policy.GetFreshness()),
					ResultGating:      phasepolicy.ResultGatingPolicy(policy.GetResultGating()),
					Unavailable:       phasepolicy.UnavailablePolicy(policy.GetUnavailable()),
				}
				phase.PolicyKnown = phase.Policy.IsKnown()
				if phase.PolicyKnown {
					phase.Required = phase.Policy.RequiredByDefault()
					phase.Optional = !phase.Required
				}
			}
		}
		phases = append(phases, phase)
	}
	return Receipt{Identity: identity, Phases: phases, FindingsArtifact: ArtifactEvidence{State: "unavailable", Kind: findingsArtifactKind, ReasonCode: "not_loaded"}}, nil
}

type findingsDocument struct {
	Scenario string         `json:"scenario"`
	RunID    string         `json:"runId"`
	Phases   []findingPhase `json:"phases"`
}

type findingPhase struct {
	CacheHit               bool            `json:"cacheHit,omitempty"`
	CacheSourceRunID       string          `json:"cacheSourceRunId,omitempty"`
	ProviderGateFindingIDs []string        `json:"providerGateFindingIds,omitempty"`
	ProviderGateApplied    *bool           `json:"providerGateApplied,omitempty"`
	Name                   string          `json:"name"`
	Findings               []findingRecord `json:"findings"`
}

type findingRecord struct {
	Code     string            `json:"code"`
	StableID string            `json:"stable_id"`
	Severity int32             `json:"severity"`
	Evidence []findingEvidence `json:"evidence"`
}

type findingEvidence struct {
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload"`
}

func findingViewport(evidence []findingEvidence) (*FindingViewport, bool) {
	var viewport *FindingViewport
	for _, item := range evidence {
		if item.Kind != "ui_health_runtime_capture.v1" {
			continue
		}
		var payload []byte
		var candidate FindingViewport
		if len(item.Payload) > 1400 || json.Unmarshal(item.Payload, &payload) != nil ||
			json.Unmarshal(payload, &candidate) != nil || !candidate.valid() {
			return nil, false
		}
		if viewport != nil && *viewport != candidate {
			return nil, false
		}
		viewport = &candidate
	}
	return viewport, true
}

func parseFindingsArtifact(raw []byte, scenario, runID string) (findingsDocument, error) {
	var document findingsDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		return findingsDocument{}, err
	}
	if strings.TrimSpace(document.Scenario) != scenario || strings.TrimSpace(document.RunID) != runID {
		return findingsDocument{}, errors.New("findings artifact run identity does not match GetRun")
	}
	if document.Phases == nil {
		return findingsDocument{}, errors.New("findings artifact has no phase list")
	}
	return document, nil
}

func applyFindings(receipt *Receipt, document findingsDocument) bool {
	phaseByName := make(map[string]*Phase, len(receipt.Phases))
	for index := range receipt.Phases {
		phaseByName[normalize(receipt.Phases[index].Name)] = &receipt.Phases[index]
	}
	covered := make(map[string]bool, len(document.Phases))
	complete := true
	for _, source := range document.Phases {
		name := normalize(source.Name)
		phase := phaseByName[name]
		if phase == nil {
			complete = false
			continue
		}
		if covered[name] {
			complete = false
		}
		covered[name] = true
		phase.ProviderGateApplied = source.ProviderGateApplied
		phase.CacheHit = source.CacheHit
		phase.CacheSourceRunID = strings.TrimSpace(source.CacheSourceRunID)
		gateIDs, valid := verifiedProviderGateFindingIDs(source)
		if !valid {
			complete = false
		}
		phase.ProviderGateFindingIDs = sortedKeys(gateIDs)
		for _, finding := range source.Findings {
			code := strings.TrimSpace(finding.Code)
			if code == "" || finding.Severity < 1 || finding.Severity > 4 {
				complete = false
				continue
			}
			var viewport *FindingViewport
			if name == "experience" {
				captured, valid := findingViewport(finding.Evidence)
				viewport = captured
				complete = complete && valid
			}
			phase.Findings = append(phase.Findings, Finding{
				RuleID: code, StableID: strings.TrimSpace(finding.StableID),
				Severity: severityLabel(finding.Severity), Viewport: viewport,
				Gating: gateIDs[finding.StableID] || finding.Severity >= 3 && phase.Policy.ResultGating == "gating", Critical: finding.Severity == 4,
			})
		}
	}
	for _, phase := range receipt.Phases {
		if (phase.Status == "passed" || phase.Status == "failed") && !covered[normalize(phase.Name)] {
			complete = false
		}
	}
	return complete
}

func verifiedProviderGateFindingIDs(phase findingPhase) (map[string]bool, bool) {
	if len(phase.ProviderGateFindingIDs) == 0 {
		return nil, true
	}
	if phase.ProviderGateApplied == nil || !*phase.ProviderGateApplied {
		return nil, false
	}
	occurrences := make(map[string]int, len(phase.Findings))
	gateable := make(map[string]bool, len(phase.ProviderGateFindingIDs))
	for _, finding := range phase.Findings {
		occurrences[finding.StableID]++
		gateable[finding.StableID] = finding.Severity == 3 || finding.Severity == 4
	}
	ids := make(map[string]bool, len(phase.ProviderGateFindingIDs))
	for _, id := range phase.ProviderGateFindingIDs {
		if id == "" || ids[id] || occurrences[id] != 1 || !gateable[id] {
			return nil, false
		}
		ids[id] = true
	}
	return ids, true
}

func severityLabel(value int32) string {
	switch value {
	case 4:
		return "blocker"
	case 3:
		return "error"
	case 2:
		return "warning"
	case 1:
		return "info"
	default:
		return "unspecified"
	}
}

func findingsArtifactAccessPath(target, runID, artifactID string) string {
	return "/api/v1/scenarios/" + url.PathEscape(target) + "/runs/" + url.PathEscape(runID) + "/artifacts/" + url.PathEscape(artifactID)
}

func normalizeTarget(value string) string { return strings.TrimSpace(value) }

func fetchArtifact(api *cliutil.APIClient) artifactFetcher {
	return func(path string, w io.Writer) (int64, error) {
		written, err := api.WithoutTimeout().WithoutRedirects().DownloadTo(context.Background(), path, w)
		if err != nil {
			return written, err
		}
		return written, nil
	}
}

func unavailableReason(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("%T", err)
}
