package evidence

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/desktopupdate"
	"github.com/vrooli/api-core/targetmodel"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	evidencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/evidence"
	"github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/evidence/evidencev1connect"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	releasesv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases/releasesv1connect"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"scenario-to-desktop-api/captures"
	"scenario-to-desktop-api/smoketest"
)

type EvidenceClient interface {
	ReportTargetVerdict(context.Context, *connect.Request[evidencev1.ReportTargetVerdictRequest]) (*connect.Response[evidencev1.ReportTargetVerdictResponse], error)
}

type ClientUpdateReceiptClient interface {
	RecordClientUpdateReceipt(context.Context, *connect.Request[releasesv1.RecordClientUpdateReceiptRequest]) (*connect.Response[releasesv1.RecordClientUpdateReceiptResponse], error)
}

// ClientUpdateReceiptInput is the owner-produced, finalized update result.
// The caller must supply the exact successor digest and installed version;
// this package never infers them from a downloaded or verified candidate.
type ClientUpdateReceiptInput struct {
	Windows         *releasesv1.WindowsClientReadback
	ReleaseID       string
	CandidateID     string
	PredecessorRef  string
	SuccessorDigest string
	TargetID        string
	VerifiedVersion string
	ExternalReceipt string
	ObservedAt      time.Time
}

// ConnectReporter reports reference-only evidence to deployment-manager.
type ConnectReporter struct {
	client   EvidenceClient
	releases ClientUpdateReceiptClient
}

func NewConnectReporter(client EvidenceClient) *ConnectReporter {
	return &ConnectReporter{client: client}
}

func NewConnectReporterFromURL(baseURL string, httpClient *http.Client) *ConnectReporter {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	baseURL = strings.TrimRight(baseURL, "/")
	return &ConnectReporter{
		client:   evidencev1connect.NewEvidenceServiceClient(httpClient, baseURL),
		releases: releasesv1connect.NewReleasesServiceClient(httpClient, baseURL),
	}
}

// ReportClientUpdateReceipt routes a finalized owner receipt to the durable
// release identity ledger. Incomplete receipts fail before transport.
func (r *ConnectReporter) ReportClientUpdateReceipt(ctx context.Context, input ClientUpdateReceiptInput) error {
	if r == nil || r.releases == nil {
		return fmt.Errorf("deployment-manager release client is unavailable")
	}
	input.ReleaseID = strings.TrimSpace(input.ReleaseID)
	input.CandidateID = strings.TrimSpace(input.CandidateID)
	input.PredecessorRef = strings.TrimSpace(input.PredecessorRef)
	input.SuccessorDigest = strings.TrimSpace(input.SuccessorDigest)
	input.TargetID = strings.TrimSpace(input.TargetID)
	input.VerifiedVersion = strings.TrimSpace(input.VerifiedVersion)
	input.ExternalReceipt = strings.TrimSpace(input.ExternalReceipt)
	if input.ReleaseID == "" || input.CandidateID == "" || input.PredecessorRef == "" || input.SuccessorDigest == "" || input.TargetID == "" || input.VerifiedVersion == "" || input.ExternalReceipt == "" || input.ObservedAt.IsZero() {
		return fmt.Errorf("complete client update receipt identity is required")
	}
	platform, _, _ := targetmodel.ProjectDesktopPlatform(input.TargetID)
	if platform == "windows" || input.Windows != nil {
		w := input.Windows
		if platform != "windows" || w == nil || w.FromVersion == "" || w.FromVersion == input.VerifiedVersion ||
			!sha256ID.MatchString(input.PredecessorRef) || w.Installer != input.SuccessorDigest || w.Bytes <= 0 || w.Files <= 0 || w.InstallerBytes <= 0 ||
			w.ReopenedTask != w.SavedTask {
			return fmt.Errorf("Windows client receipt requires an installed update with the original task reopened")
		}
		download, err := desktopupdate.ElectronSHA512(w.Download)
		if err != nil || w.Download != "sha512:"+download {
			return fmt.Errorf("Windows update requires an exact Electron download digest")
		}
		for _, hash := range []string{w.Installer, w.Executable, w.Uninstaller, w.Payload, w.SavedTask} {
			if !sha256ID.MatchString(hash) {
				return fmt.Errorf("expected opaque SHA-256 witnesses in the Windows client receipt")
			}
		}
	}
	response, err := r.releases.RecordClientUpdateReceipt(ctx, connect.NewRequest(&releasesv1.RecordClientUpdateReceiptRequest{
		ReleaseId: input.ReleaseID,
		Receipt: &releasesv1.ClientUpdateReceipt{
			Windows:     input.Windows,
			CandidateId: input.CandidateID, PredecessorRef: input.PredecessorRef, SuccessorDigest: input.SuccessorDigest,
			TargetId: input.TargetID, VerifiedVersion: input.VerifiedVersion,
			Outcome: releasesv1.ReceiptOutcome_RECEIPT_OUTCOME_VERIFIED, Producer: "scenario-to-desktop",
			ExternalReceipt: input.ExternalReceipt, ObservedAt: timestamppb.New(input.ObservedAt),
		},
	}))
	if err != nil {
		return fmt.Errorf("record client update receipt: %w", err)
	}
	if response == nil || !response.Msg.GetAccepted() || response.Msg.GetReleaseId() != input.ReleaseID {
		return fmt.Errorf("client update receipt was not acknowledged for this release")
	}
	return nil
}

var _ smoketest.EvidenceReporter = (*ConnectReporter)(nil)

// CaptureToEvidenceRef maps the producer-owned capture metadata without
// reading or recomputing the artifact bytes. The consumer receives identity,
// checksum, and size only.
func CaptureToEvidenceRef(value captures.Capture) *commonv1.EvidenceRef {
	return &commonv1.EvidenceRef{
		Producer:   "scenario-to-desktop",
		ArtifactId: value.ID,
		Kind:       string(value.Type),
		Checksum:   value.Checksum,
		SizeBytes:  value.FileSizeBytes,
		CreatedAt:  timestamppb.New(value.CreatedAt),
	}
}

// TargetToEvidenceTarget maps the scenario target to the shared contract.
func TargetToEvidenceTarget(target *domainv1.EvidenceTarget, platform string) *commonv1.EvidenceTarget {
	osName, arch, err := targetmodel.ProjectDesktopPlatform(platform)
	if err != nil {
		return nil
	}
	result := &commonv1.EvidenceTarget{Ramp: "scenario-to-desktop", Platform: "desktop", Os: osName, Architecture: arch, DeviceKind: commonv1.DeviceKind_DEVICE_KIND_HOST}
	if target == nil {
		return result
	}
	if target.BridgeNodeId != nil {
		result.BridgeNodeId = target.BridgeNodeId
	}
	if target.BridgeJobId != nil {
		result.BridgeJobId = target.BridgeJobId
	}
	if target.Kind == domainv1.EvidenceTarget_KIND_BRIDGE_NODE {
		result.DeviceKind = commonv1.DeviceKind_DEVICE_KIND_PHYSICAL
	}
	return result
}

func disposition(value string) commonv1.Disposition {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "pass", "passed":
		return commonv1.Disposition_DISPOSITION_PASSED
	case "degraded", "failed", "failure":
		return commonv1.Disposition_DISPOSITION_FAILED
	default:
		return commonv1.Disposition_DISPOSITION_FAILED
	}
}

var sha256ID = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
var captureID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

// ReportJourney records a private observation. Only a candidate-bound matrix
// and the qualification producer can establish delivery readiness. The ledger
// receives no recording URLs, local paths or free-form journey payloads.
func (r *ConnectReporter) ReportJourney(ctx context.Context, input smoketest.EvidenceReportInput) error {
	if r == nil || r.client == nil {
		return fmt.Errorf("deployment-manager evidence client is unavailable")
	}
	if strings.TrimSpace(input.ProfileID) == "" || strings.TrimSpace(input.GitCommit) == "" {
		return fmt.Errorf("profile ID and git commit are required for evidence reporting")
	}
	if strings.TrimSpace(input.RunID) == "" || len(input.Captures) != 2 || len(capturesForRun(input.Captures, input.RunID)) != 2 ||
		input.Captures[0].Type == input.Captures[1].Type || input.Captures[0].ID == input.Captures[1].ID {
		return fmt.Errorf("exactly one journey and recording from this run are required")
	}

	target := TargetToEvidenceTarget(input.Target, input.Platform)
	if target == nil || input.ScenarioName == "" || !captureID.MatchString(input.RunID) || !sha256ID.MatchString(input.ArtifactDigest) {
		return fmt.Errorf("a known desktop platform, scenario, run and artifact digest are required")
	}
	refs := make([]*commonv1.EvidenceRef, 0, len(input.Captures))
	var completed time.Time
	for _, item := range input.Captures {
		if item.ScenarioName != input.ScenarioName || item.VoidedAt != nil || item.SupersededBy != "" || !captureID.MatchString(item.ID) || !sha256ID.MatchString(item.Checksum) || item.FileSizeBytes <= 0 || item.CreatedAt.IsZero() || !timestamppb.New(item.CreatedAt).IsValid() {
			return fmt.Errorf("journey and recording require current, measured capture references for this scenario")
		}
		refs = append(refs, CaptureToEvidenceRef(item))
		if item.CreatedAt.After(completed) {
			completed = item.CreatedAt
		}
	}
	verdict := &commonv1.TargetVerdict{
		Target: target, Disposition: disposition(input.Disposition), EvidenceClass: "desktop-journey", Refs: refs,
		RunId: input.RunID, CompletedAt: timestamppb.New(completed),
		Detail: "Packaged journey for " + input.ArtifactDigest,
	}
	response, err := r.client.ReportTargetVerdict(ctx, connect.NewRequest(&evidencev1.ReportTargetVerdictRequest{ProfileId: input.ProfileID, GitCommitHash: input.GitCommit, Verdict: verdict}))
	if err != nil {
		return fmt.Errorf("report evidence verdict: %w", err)
	}
	if response == nil || !proto.Equal(response.Msg.GetVerdict(), verdict) {
		return fmt.Errorf("journey evidence was not acknowledged for this run")
	}
	return nil
}
