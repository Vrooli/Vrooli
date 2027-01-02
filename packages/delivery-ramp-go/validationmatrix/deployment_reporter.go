package validationmatrix

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	evidencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/evidence"
	"github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/evidence/evidencev1connect"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type DeploymentEvidenceClient interface {
	ReportTargetVerdict(context.Context, *connect.Request[evidencev1.ReportTargetVerdictRequest]) (*connect.Response[evidencev1.ReportTargetVerdictResponse], error)
}

// DeploymentReporter adapts a completed matrix to deployment-manager's
// existing target-verdict authority. It reports references only; deployment-
// manager remains responsible for release approval and promotion policy.
type DeploymentReporter struct {
	client   DeploymentEvidenceClient
	profile  string
	commit   string
	producer string
	ramp     string
	platform string
	os       string
}

// SupportsRunIdentity marks the reporter as able to accept deployment identity
// from an exact matrix request while leaving unrelated operator matrices
// unreported.
func (*DeploymentReporter) SupportsRunIdentity() bool { return true }

// DefaultIdentity is snapshotted by the service at creation. An immutable
// report retry remains on the same profile even after reconfiguration.
func (r *DeploymentReporter) DefaultIdentity() (string, string) {
	if r == nil {
		return "", ""
	}
	return r.profile, r.commit
}

func (r *DeploymentReporter) HasConfiguredIdentity() bool {
	return r != nil && strings.TrimSpace(r.profile) != "" && strings.TrimSpace(r.commit) != ""
}

func NewDeploymentReporter(client DeploymentEvidenceClient, profileID, gitCommit string) *DeploymentReporter {
	return &DeploymentReporter{client: client, profile: profileID, commit: gitCommit, producer: "delivery-ramp", ramp: "delivery-ramp", platform: "unknown", os: "unknown"}
}

func WithDeploymentIdentity(producer, ramp, platform, operatingSystem string) func(*DeploymentReporter) {
	return func(reporter *DeploymentReporter) {
		reporter.producer, reporter.ramp = strings.TrimSpace(producer), strings.TrimSpace(ramp)
		reporter.platform, reporter.os = strings.TrimSpace(platform), strings.TrimSpace(operatingSystem)
	}
}

func NewDeploymentReporterFromURL(baseURL, profileID, gitCommit string, httpClient *http.Client, options ...func(*DeploymentReporter)) *DeploymentReporter {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	httpClient = withDeploymentManagerServiceAuth(httpClient)
	reporter := NewDeploymentReporter(evidencev1connect.NewEvidenceServiceClient(httpClient, strings.TrimRight(baseURL, "/")), profileID, gitCommit)
	for _, option := range options {
		if option != nil {
			option(reporter)
		}
	}
	return reporter
}

type deploymentManagerServiceAuthTransport struct {
	base http.RoundTripper
}

func (t deploymentManagerServiceAuthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	token := strings.TrimSpace(os.Getenv("DEPLOYMENT_MANAGER_SERVICE_TOKEN"))
	if token == "" {
		if path := strings.TrimSpace(os.Getenv("DEPLOYMENT_MANAGER_SERVICE_TOKEN_FILE")); path != "" {
			if data, err := os.ReadFile(path); err == nil {
				token = strings.TrimSpace(string(data))
			}
		}
	}
	if token == "" {
		return base.RoundTrip(req)
	}
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+token)
	return base.RoundTrip(clone)
}

func withDeploymentManagerServiceAuth(client *http.Client) *http.Client {
	copy := *client
	copy.Transport = deploymentManagerServiceAuthTransport{base: client.Transport}
	return &copy
}

func (r *DeploymentReporter) ReportValidationGate(ctx context.Context, verdict ReleaseVerdict) error {
	if r == nil || r.client == nil {
		return fmt.Errorf("deployment-manager evidence client is unavailable")
	}
	profile, commit := r.profile, r.commit
	if strings.TrimSpace(verdict.ProfileID) != "" || strings.TrimSpace(verdict.GitCommit) != "" {
		if strings.TrimSpace(verdict.ProfileID) == "" || strings.TrimSpace(verdict.GitCommit) == "" {
			return fmt.Errorf("deployment profile and git commit must be provided together")
		}
		profile, commit = verdict.ProfileID, verdict.GitCommit
	}
	if strings.TrimSpace(profile) == "" || strings.TrimSpace(commit) == "" {
		return fmt.Errorf("deployment-manager profile and git commit are required")
	}
	record, err := r.targetVerdict(verdict)
	if err != nil {
		return err
	}
	response, err := r.client.ReportTargetVerdict(ctx, connect.NewRequest(&evidencev1.ReportTargetVerdictRequest{ProfileId: profile, GitCommitHash: commit, Verdict: record}))
	if err != nil {
		return fmt.Errorf("report matrix release verdict: %w", err)
	}
	if response == nil || response.Msg == nil || !proto.Equal(record, response.Msg.GetVerdict()) {
		return fmt.Errorf("deployment-manager did not acknowledge the exact matrix verdict")
	}
	return nil
}

func (r *DeploymentReporter) targetVerdict(verdict ReleaseVerdict) (*commonv1.TargetVerdict, error) {
	if len(verdict.Targets) != 1 || verdict.Targets[0].Descriptor.GetTargetId() == "" {
		return nil, fmt.Errorf("deployment evidence requires one exact target per validation run")
	}
	if verdict.RunID == "" || verdict.MatrixID == "" || verdict.Gate.GetMatrixId() != verdict.MatrixID || verdict.CompletedAt.IsZero() {
		return nil, fmt.Errorf("matrix release observation is incomplete")
	}
	if verdict.Gate.GetPassed() && (verdict.Gate.GetRequiredCellCount() == 0 ||
		verdict.Gate.GetPassingCellCount() != verdict.Gate.GetRequiredCellCount() ||
		verdict.Gate.GetDisposition() != domainv1.ValidationDisposition_VALIDATION_DISPOSITION_PASS ||
		len(verdict.Gate.GetMissingCellIds()) != 0 || len(verdict.Gate.GetFailedCellIds()) != 0) {
		return nil, fmt.Errorf("matrix release gate does not have complete coverage")
	}
	target, class, artifactKind, err := r.reportTarget(verdict)
	if err != nil {
		return nil, err
	}
	disposition := commonv1.Disposition_DISPOSITION_FAILED
	if verdict.Gate != nil && verdict.Gate.GetPassed() {
		disposition = commonv1.Disposition_DISPOSITION_PASSED
	}
	detailData := struct {
		Producer       string           `json:"producer"`
		MatrixID       string           `json:"matrix_id"`
		ScenarioName   string           `json:"scenario_name"`
		ArtifactDigest string           `json:"artifact_digest"`
		ArtifactRef    string           `json:"artifact_ref,omitempty"`
		TargetID       string           `json:"target_id,omitempty"`
		Gate           *ReleaseGateView `json:"gate"`
	}{
		Producer:       r.producer,
		MatrixID:       verdict.MatrixID,
		ScenarioName:   verdict.ScenarioName,
		ArtifactDigest: verdict.ArtifactDigest,
		ArtifactRef:    verdict.ArtifactRef,
		Gate:           releaseGateView(verdict.Gate),
	}
	if len(verdict.Targets) == 1 && verdict.Targets[0].Descriptor != nil {
		detailData.TargetID = verdict.Targets[0].Descriptor.GetTargetId()
	}
	detail, err := json.Marshal(detailData)
	if err != nil {
		return nil, fmt.Errorf("encode matrix release detail: %w", err)
	}
	completed := timestamppb.New(verdict.CompletedAt.UTC())
	if err := completed.CheckValid(); err != nil {
		return nil, fmt.Errorf("invalid observation time: %w", err)
	}
	record := &commonv1.TargetVerdict{Target: target, Disposition: disposition, RunId: verdict.RunID, Detail: string(detail), EvidenceClass: class, CompletedAt: completed}
	for _, evidence := range verdict.Evidence {
		if evidence.GetEvidenceId() == "" || !evidence.GetRedacted() || !validSHA256(evidence.GetSha256()) {
			// Failed observations are still reportable. Never forward raw or
			// malformed evidence just because the cell failed.
			if verdict.Gate.GetPassed() {
				return nil, fmt.Errorf("invalid or unredacted evidence in passing matrix")
			}
			continue
		}
		record.Refs = append(record.Refs, &commonv1.EvidenceRef{Producer: r.producer, ArtifactId: evidence.GetEvidenceId(), Kind: evidence.GetKind().String(), Checksum: evidence.GetSha256(), CreatedAt: completed})
	}
	if verdict.Gate.GetPassed() && len(record.Refs) == 0 {
		return nil, fmt.Errorf("passing matrix has no verified evidence")
	}
	if verdict.ArtifactRef != "" {
		if isLocalEvidenceURI(verdict.ArtifactRef) || !validSHA256(verdict.ArtifactDigest) {
			return nil, fmt.Errorf("invalid immutable artifact reference or digest")
		}
		ref := &commonv1.EvidenceRef{Producer: r.producer, ArtifactId: verdict.ArtifactRef, Kind: artifactKind, Checksum: verdict.ArtifactDigest, CreatedAt: completed}
		if candidate := verdict.DesktopCandidate; candidate != nil {
			ref.SizeBytes = candidate.SizeBytes
			record.CandidateId = candidate.CandidateID
			record.ArtifactManifestDigest = candidate.ArtifactManifestDigest
		}
		record.Refs = append(record.Refs, ref)
	}
	if verdict.Gate.GetPassed() {
		_, ref, err := windowsDelivery(verdict)
		if err != nil {
			return nil, err
		}
		if ref != nil {
			record.Refs = append(record.Refs, ref)
		}
	}
	return record, nil
}

func (r *DeploymentReporter) reportTarget(verdict ReleaseVerdict) (*commonv1.EvidenceTarget, string, string, error) {
	selected := verdict.Targets[0]
	descriptor := selected.Descriptor
	target := &commonv1.EvidenceTarget{Ramp: r.ramp, Platform: r.platform, Os: r.os, DeviceKind: commonv1.DeviceKind_DEVICE_KIND_HOST}
	class, kind := "release-grade", r.platform+"-artifact"
	if verdict.DesktopCandidate != nil && r.platform != "desktop" {
		return nil, "", "", fmt.Errorf("desktop candidate cannot be reported on another ramp")
	}
	switch r.platform {
	case "android":
		target.Os = "android"
		kind = "android-apk"
		target.DeviceKind = commonv1.DeviceKind_DEVICE_KIND_PHYSICAL
		if strings.HasPrefix(descriptor.GetTargetId(), "android:emulator:") {
			target.DeviceKind = commonv1.DeviceKind_DEVICE_KIND_EMULATOR
		}
	case "desktop":
		target.Os, target.Architecture = descriptor.GetOs(), descriptor.GetArchitecture()
		if target.Os == "" || target.Architecture == "" {
			return nil, "", "", fmt.Errorf("desktop evidence requires the observed OS and architecture")
		}
		matrix := verdict.Matrix
		if matrix.GetRunId() != verdict.RunID || matrix.GetMatrixId() != verdict.MatrixID || matrix.GetScenarioName() != verdict.ScenarioName ||
			matrix.GetArtifactDigest() != verdict.ArtifactDigest || len(matrix.GetTargets()) != 1 || !proto.Equal(matrix.GetTargets()[0], descriptor) {
			return nil, "", "", fmt.Errorf("desktop verdict does not match the selected matrix and target")
		}
		if verdict.Gate.GetPassed() && !proto.Equal(verdict.Gate, EvaluateReleaseGate(matrix)) {
			return nil, "", "", fmt.Errorf("desktop evidence no longer satisfies the reported gate")
		}
		class = "platform-smoke"
		for _, journey := range matrix.GetJourneys() {
			if journey.GetRequired() && requiresWorkflow(journey.GetExecutionMode()) {
				class = "private-workflow"
			}
		}
		if c := verdict.DesktopCandidate; c != nil {
			if class != "private-workflow" || verdict.ArtifactRef == "" || verdict.ArtifactRef != c.ImmutableRef || c.SizeBytes <= 0 {
				return nil, "", "", fmt.Errorf("desktop release evidence requires the exact immutable bytes and a required workflow")
			}
			target.DeliveryTargetId = c.DeliveryTargetID
			target.Format = c.Format
			target.InstallationScope = c.InstallationScope
			class, kind = "release-grade", c.Format
		}
		if selected.Kind == TargetBridge {
			// A verdict can cover several jobs on one node. Publish the job
			// coordinate only when it identifies the entire observation.
			var node, job string
			multiple := false
			for _, execution := range verdict.Executions {
				if execution.NodeID == "" || execution.JobID == "" {
					if verdict.Gate.GetPassed() {
						return nil, "", "", fmt.Errorf("bridge execution lacks node or job identity")
					}
					continue
				}
				if node != "" && node != execution.NodeID {
					return nil, "", "", fmt.Errorf("bridge verdict mixes nodes")
				}
				if job != "" && job != execution.JobID {
					multiple = true
				}
				node, job = execution.NodeID, execution.JobID
			}
			if node != "" {
				target.BridgeNodeId = &node
				if !multiple {
					target.BridgeJobId = &job
				}
			} else if verdict.Gate.GetPassed() {
				return nil, "", "", fmt.Errorf("bridge execution identity is missing")
			}
		}
	}
	return target, class, kind, nil
}

type ReleaseGateView struct {
	MatrixID          string   `json:"matrix_id,omitempty"`
	Passed            bool     `json:"passed"`
	Disposition       string   `json:"disposition,omitempty"`
	RequiredCellCount int32    `json:"required_cell_count"`
	PassingCellCount  int32    `json:"passing_cell_count"`
	MissingCellIDs    []string `json:"missing_cell_ids,omitempty"`
	FailedCellIDs     []string `json:"failed_cell_ids,omitempty"`
	Reason            string   `json:"reason,omitempty"`
}

func releaseGateView(gate interface{ GetMatrixId() string }) *ReleaseGateView {
	if gate == nil {
		return nil
	}
	value, ok := gate.(*domainv1.ReleaseGate)
	if !ok || value == nil {
		return nil
	}
	return &ReleaseGateView{MatrixID: value.GetMatrixId(), Passed: value.GetPassed(), Disposition: value.GetDisposition().String(), RequiredCellCount: value.GetRequiredCellCount(), PassingCellCount: value.GetPassingCellCount(), MissingCellIDs: append([]string(nil), value.GetMissingCellIds()...), FailedCellIDs: append([]string(nil), value.GetFailedCellIds()...), Reason: value.GetReason()}
}
