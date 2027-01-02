package releases

import (
	"deployment-manager/cli/internal/documents"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	"google.golang.org/protobuf/encoding/protojson"
)

func (c *Commands) registerCandidate(in input) (*pb.RegisterCandidateResponse, error) {
	data, err := documents.Read(strings.TrimSpace(in.Flag("file")))
	if err != nil {
		return nil, fmt.Errorf("read candidate file: %w", err)
	}
	candidate := new(pb.Candidate)
	if err := protojson.Unmarshal(data, candidate); err != nil {
		return nil, fmt.Errorf("decode candidate: %w", err)
	}
	r, err := call(c.operationClient.RegisterCandidate, &pb.RegisterCandidateRequest{Candidate: candidate})
	if err == nil && r.Candidate == nil {
		return nil, errors.New("missing registered candidate")
	}
	return r, err
}
func renderCandidate(r *pb.RegisterCandidateResponse) error {
	fmt.Printf("Candidate: %s\nArtifact manifest digest: %s\n", r.Candidate.CandidateId, r.Candidate.ArtifactManifestDigest)
	return nil
}
func (c *Commands) registerDestination(in input) (*pb.RegisterDestinationRevisionResponse, error) {
	data, err := documents.Read(strings.TrimSpace(in.Flag("file")))
	if err != nil {
		return nil, fmt.Errorf("read destination file: %w", err)
	}
	revision := new(pb.DestinationRevision)
	if err := protojson.Unmarshal(data, revision); err != nil {
		return nil, fmt.Errorf("decode destination: %w", err)
	}
	r, err := call(c.operationClient.RegisterDestinationRevision, &pb.RegisterDestinationRevisionRequest{Revision: revision})
	if err == nil && r.Destination == nil {
		return nil, errors.New("missing registered destination")
	}
	return r, err
}
func renderDestination(r *pb.RegisterDestinationRevisionResponse) error {
	fmt.Printf("Destination revision: %s\n", r.Destination.DestinationRevisionId)
	return nil
}
func (c *Commands) start(in input) (*pb.StartReleaseResponse, error) {
	epoch, err := strconv.ParseUint(in.Flag("authorization-epoch"), 10, 64)
	if err != nil || epoch == 0 {
		return nil, errors.New("--authorization-epoch must be greater than zero")
	}
	var platforms []string
	if csv := in.Flag("platforms"); csv != "" {
		for _, p := range strings.Split(csv, ",") {
			platforms = append(platforms, strings.TrimSpace(p))
		}
	}
	return call(c.operationClient.Start, &pb.StartReleaseRequest{
		ProfileId: in.Positional("profile_id"), Channel: in.Flag("channel"), GitCommitHash: in.Flag("commit"),
		ArtifactDigest: in.Flag("artifact-digest"), CandidateId: in.Flag("candidate-id"), DestinationRevisionId: in.Flag("destination-revision-id"), AuthorizationEpoch: epoch, IdempotencyKey: in.Flag("idempotency-key"),
		ReadinessReviewKey: in.Flag("readiness-review-key"), ReleaseVersion: in.Flag("version"), ReleaseNotes: in.Flag("notes"), Platforms: platforms,
	})
}
func (c *Commands) verify(in input) (*pb.ReverifyReleaseResponse, error) {
	r, err := call(c.operationClient.Reverify, &pb.ReverifyReleaseRequest{ReleaseId: in.Positional("release_id"), Deep: in.BoolFlag("deep")})
	if err == nil && r.Release == nil {
		return nil, errors.New("missing verified release")
	}
	return r, err
}
func (c *Commands) reconcile(in input) (*pb.ReconcileReleaseResponse, error) {
	r, err := call(c.operationClient.Reconcile, &pb.ReconcileReleaseRequest{ReleaseId: in.Positional("release_id"), Deep: in.BoolFlag("deep")})
	if err == nil && r.Release == nil {
		return nil, errors.New("missing reconciled release")
	}
	return r, err
}

// A cloud reconciliation confirms the running bundle without changing
// publication or recording download evidence. Keep desktop results separate.
func renderReconciledRelease(response *pb.ReconcileReleaseResponse) error {
	release := response.GetRelease()
	kind := release.GetDestinationRevision().GetKind()
	if (kind != "cloud" && kind != "cloud-provision") || release.GetDeploymentId() == "" || release.GetOperationId() == "" ||
		len(release.GetVerificationEvidence()) > 0 || len(release.GetClientUpdateReceipts()) > 0 {
		return display(release, renderReleaseDetail)
	}
	return cliapp.RenderListReport(os.Stdout, cliapp.ListReport{
		Summary: []string{
			fmt.Sprintf("Service check passed on %s. The running bundle matches this release.", release.DeploymentId),
			fmt.Sprintf("Release %s remains %s on %s.", release.ReleaseId, release.Status, release.Channel),
		},
		RetrievalHints: []string{"For a fresh observation with bundle details, run deployment-manager releases observe-cloud-health " + release.OperationId},
	})
}

// renderStartResult prints either the durable operation or the completed
// release envelope returned by start.
func renderStartResult(body []byte) error {
	var env struct {
		OperationID string                   `json:"operation_id"`
		ReleaseID   string                   `json:"release_id"`
		Release     map[string]interface{}   `json:"release"`
		Steps       []map[string]interface{} `json:"steps"`
		Status      string                   `json:"status"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		fmt.Println(string(body))
		return nil
	}
	if env.OperationID != "" {
		return renderOperationResult(body)
	}
	if env.Release == nil {
		fmt.Println(string(body))
		return nil
	}
	report := cliapp.MutationReport{
		Result: []string{
			fmt.Sprintf("Release %s status: %s", str(env.Release["id"]), str(env.Release["status"])),
		},
		Changes: []string{
			fmt.Sprintf("Channel: %s", str(env.Release["channel"])),
			fmt.Sprintf("Commit: %s", truncate(str(env.Release["git_commit_hash"]), 12)),
			fmt.Sprintf("Version: %s", str(env.Release["release_version"])),
		},
		NextCommand: []string{
			fmt.Sprintf("deployment-manager releases get %s", str(env.Release["id"])),
			fmt.Sprintf("deployment-manager releases verify %s", str(env.Release["id"])),
		},
	}
	if len(env.Steps) > 0 {
		report.Changes = append(report.Changes, fmt.Sprintf("Steps: %d", len(env.Steps)))
	}
	return cliapp.RenderMutationReport(os.Stdout, report)
}

func (c *Commands) prepareCloudDestination(in input) (*pb.PrepareCloudDestinationResponse, error) {
	version, err := strconv.ParseUint(in.Flag("expected-profile-version"), 10, 32)
	if err != nil || version == 0 {
		return nil, errors.New("expected-profile-version must be greater than zero")
	}
	resp, err := call(c.operationClient.PrepareCloudDestination, &pb.PrepareCloudDestinationRequest{ProfileId: in.Positional("profile_id"), ExpectedProfileVersion: uint32(version), Environment: in.Flag("environment"), DeploymentId: in.Flag("deployment-id"), TargetId: in.Flag("target-id"), AcquireRegion: in.Flag("acquire-region")})
	if err == nil && resp.GetDestination().GetDestinationRevisionId() == "" {
		return nil, errors.New("missing cloud destination revision")
	}
	return resp, err
}
