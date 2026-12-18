package main

// This adapter reads source-ramp evidence and verified artifact bytes. GCT's
// separately owned source mirror service controls local destination writes.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	sourcev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-repository/v1/source"
	sourceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-repository/v1/source/source_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type SourceDistribution struct {
	DistributionID            string `json:"distribution_id"`
	Scenario                  string `json:"scenario"`
	TargetKind                string `json:"target_kind"`
	TargetID                  string `json:"target_id"`
	LayoutProfile             string `json:"layout_profile"`
	SourceDigest              string `json:"source_digest"`
	ClosureDigest             string `json:"closure_digest"`
	RecipeDigest              string `json:"recipe_digest"`
	PolicyDigest              string `json:"policy_digest"`
	ArtifactID                string `json:"artifact_id"`
	ArtifactDigest            string `json:"artifact_digest"`
	VerificationStatus        string `json:"verification_status"`
	VerificationReceipt       string `json:"verification_receipt"`
	DeploymentManagerDecision string `json:"deployment_manager_decision"`
	PublicationStatus         string `json:"publication_status"`
	Destination               string `json:"destination"`
	DestinationRevision       string `json:"destination_revision"`
	ReadbackReceipt           string `json:"readback_receipt"`
	DriftState                string `json:"drift_state"`
	SourceOfTruth             string `json:"source_of_truth"`
	SourceTimestamp           string `json:"source_timestamp"`
	Freshness                 string `json:"freshness"`
	UpdatedAt                 string `json:"updated_at"`
	WorkflowURL               string `json:"workflow_url"`
}

type PublicationHandoff struct {
	Status            string   `json:"status"`
	ArtifactID        string   `json:"artifact_id"`
	ArtifactDigest    string   `json:"artifact_digest"`
	Destination       string   `json:"destination"`
	HumanAction       string   `json:"human_action"`
	ReadbackOracle    string   `json:"readback_oracle"`
	Preconditions     []string `json:"preconditions"`
	ApprovalReference string   `json:"approval_reference"`
	SourceOfTruth     string   `json:"source_of_truth"`
	Freshness         string   `json:"freshness"`
}
type DistributionDrift struct {
	State                  string   `json:"state"`
	SourceChanged          bool     `json:"source_changed"`
	DestinationChanged     bool     `json:"destination_changed"`
	CurrentSourceDigest    string   `json:"current_source_digest"`
	RecordedSourceDigest   string   `json:"recorded_source_digest"`
	CurrentArtifactDigest  string   `json:"current_artifact_digest"`
	RecordedArtifactDigest string   `json:"recorded_artifact_digest"`
	Actions                []string `json:"actions"`
	SourceOfTruth          string   `json:"source_of_truth"`
	Freshness              string   `json:"freshness"`
}

type SourceDistributionReader interface {
	List(context.Context, string, string, int) ([]*sourcev1.Distribution, string, string, error)
	Get(context.Context, string) (*sourcev1.Distribution, error)
	Contents(context.Context, string) (*sourcev1.DistributionContentsResponse, error)
	Handoff(context.Context, string) (*sourcev1.PublicationHandoffResponse, error)
	Drift(context.Context, string) (*sourcev1.DistributionDriftResponse, error)
	Download(context.Context, string, string) (VerifiedExportStream, error)
}

type VerifiedExportStream interface {
	Receive() bool
	Msg() *sourcev1.ExportChunk
	Err() error
}

const (
	maxVerifiedExportBytes = 600 << 20
	maxVerifiedExportChunk = 256 << 10
)

type sourceRampReader struct {
	baseURL string
	client  *http.Client
}

func NewSourceRampReader(baseURL string) SourceDistributionReader {
	return &sourceRampReader{baseURL: strings.TrimRight(baseURL, "/"), client: &http.Client{Timeout: 15 * time.Second}}
}
func (r *sourceRampReader) rpc(ctx context.Context) (sourceconnect.SourceRepositoryServiceClient, error) {
	base, err := r.resolveBaseURL(ctx)
	if err != nil {
		return nil, err
	}
	return sourceconnect.NewSourceRepositoryServiceClient(r.client, base), nil
}

func (r *sourceRampReader) resolveBaseURL(ctx context.Context) (string, error) {
	base := r.baseURL
	if base == "" {
		var err error
		base, err = discovery.ResolveScenarioURLDefault(ctx, "scenario-to-repository")
		if err != nil {
			return "", err
		}
	}
	return base, nil
}

func (r *sourceRampReader) Download(ctx context.Context, artifactID, expectedDigest string) (VerifiedExportStream, error) {
	base, err := r.resolveBaseURL(ctx)
	if err != nil {
		return nil, err
	}
	// http.Client.Timeout covers the entire response body. Keep streamed
	// artifact reads bounded by the caller's context instead of a fixed 15s.
	streamClient := *r.client
	streamClient.Timeout = 0
	client := sourceconnect.NewSourceRepositoryServiceClient(&streamClient, base)
	return client.DownloadVerifiedExport(ctx, connect.NewRequest(&sourcev1.DownloadVerifiedExportRequest{ArtifactId: artifactID, ExpectedArchiveDigest: expectedDigest}))
}
func (r *sourceRampReader) List(ctx context.Context, scenario, repositoryContext string, limit int) ([]*sourcev1.Distribution, string, string, error) {
	c, err := r.rpc(ctx)
	if err != nil {
		return nil, "scenario-to-repository", "unavailable", err
	}
	resp, err := c.ListDistributions(ctx, connect.NewRequest(&sourcev1.ListDistributionsRequest{Scenario: scenario, RepositoryContext: repositoryContext, Limit: int32(limit)}))
	if err != nil {
		return nil, "scenario-to-repository", "unavailable", err
	}
	return resp.Msg.Distributions, resp.Msg.SourceOfTruth, resp.Msg.Freshness, nil
}
func (r *sourceRampReader) Get(ctx context.Context, id string) (*sourcev1.Distribution, error) {
	c, err := r.rpc(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := c.GetDistribution(ctx, connect.NewRequest(&sourcev1.GetDistributionRequest{DistributionId: id}))
	if err != nil {
		return nil, err
	}
	return resp.Msg.Distribution, nil
}
func (r *sourceRampReader) Contents(ctx context.Context, id string) (*sourcev1.DistributionContentsResponse, error) {
	c, err := r.rpc(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := c.GetDistributionContents(ctx, connect.NewRequest(&sourcev1.GetDistributionContentsRequest{DistributionId: id}))
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}
func (r *sourceRampReader) Handoff(ctx context.Context, id string) (*sourcev1.PublicationHandoffResponse, error) {
	c, err := r.rpc(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := c.GetPublicationHandoff(ctx, connect.NewRequest(&sourcev1.GetPublicationHandoffRequest{DistributionId: id}))
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}
func (r *sourceRampReader) Drift(ctx context.Context, id string) (*sourcev1.DistributionDriftResponse, error) {
	c, err := r.rpc(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := c.GetDistributionDrift(ctx, connect.NewRequest(&sourcev1.GetDistributionDriftRequest{DistributionId: id}))
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

// CopyVerifiedExport validates every frame and the final archive digest while
// writing the bounded response to a caller-owned private sink. It never opens
// an archive path supplied by the source owner.
func CopyVerifiedExport(stream VerifiedExportStream, expectedDigest string, destination io.Writer) (int64, error) {
	if stream == nil || destination == nil || strings.TrimSpace(expectedDigest) == "" {
		return 0, fmt.Errorf("verified export stream, digest, and destination are required")
	}
	h := sha256.New()
	var total int64
	var complete bool
	var terminalDigest string
	for stream.Receive() {
		chunk := stream.Msg()
		if chunk == nil {
			return total, fmt.Errorf("source stream returned an empty frame")
		}
		if complete {
			return total, fmt.Errorf("source stream returned data after its terminal frame")
		}
		if chunk.GetOffset() != uint64(total) {
			return total, fmt.Errorf("source stream offset mismatch at byte %d", total)
		}
		if chunk.GetComplete() {
			if len(chunk.GetData()) != 0 {
				return total, fmt.Errorf("source terminal frame contains data")
			}
			complete = true
			terminalDigest = strings.TrimSpace(chunk.GetArchiveDigest())
			continue
		}
		data := chunk.GetData()
		if len(data) == 0 || len(data) > maxVerifiedExportChunk {
			return total, fmt.Errorf("source chunk size is outside the supported bound")
		}
		if total+int64(len(data)) > maxVerifiedExportBytes {
			return total, fmt.Errorf("source archive exceeds the download size limit")
		}
		n, err := io.Copy(io.MultiWriter(destination, h), bytes.NewReader(data))
		total += n
		if err != nil {
			return total, fmt.Errorf("write verified export chunk: %w", err)
		}
		if n != int64(len(data)) {
			return total, io.ErrShortWrite
		}
	}
	if err := stream.Err(); err != nil {
		return total, fmt.Errorf("source artifact stream failed: %w", err)
	}
	if !complete {
		return total, fmt.Errorf("source artifact stream ended without a terminal frame")
	}
	actualDigest := "sha256:" + hex.EncodeToString(h.Sum(nil))
	if terminalDigest != expectedDigest || actualDigest != expectedDigest {
		return total, fmt.Errorf("source artifact digest does not match the requested identity")
	}
	return total, nil
}

func mapDistribution(d *sourcev1.Distribution, owner, freshness string) SourceDistribution {
	if d == nil {
		return SourceDistribution{}
	}
	return SourceDistribution{DistributionID: d.DistributionId, Scenario: d.Scenario, TargetKind: d.TargetKind, TargetID: d.TargetId, LayoutProfile: d.LayoutProfile, SourceDigest: d.SourceDigest, ClosureDigest: d.ClosureDigest, RecipeDigest: d.RecipeDigest, PolicyDigest: d.PolicyDigest, ArtifactID: d.ArtifactId, ArtifactDigest: d.ArtifactDigest, VerificationStatus: d.VerificationStatus, VerificationReceipt: d.VerificationReceipt, DeploymentManagerDecision: d.DeploymentManagerDecision, PublicationStatus: d.PublicationStatus, Destination: d.DestinationReference, DestinationRevision: d.DestinationRevision, ReadbackReceipt: d.ReadbackReceipt, DriftState: d.DriftState, SourceOfTruth: firstNonEmpty(d.SourceOfTruth, owner, "scenario-to-repository"), SourceTimestamp: protoTime(d.SourceTimestamp), Freshness: firstNonEmpty(d.Freshness, freshness, "unknown"), UpdatedAt: protoTime(d.UpdatedAt), WorkflowURL: d.WorkflowUrl}
}
func protoTime(t *timestamppb.Timestamp) string {
	if t == nil {
		return ""
	}
	return t.AsTime().UTC().Format(time.RFC3339Nano)
}
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
func mapHandoff(h *sourcev1.PublicationHandoffResponse) *PublicationHandoff {
	if h == nil {
		return nil
	}
	return &PublicationHandoff{Status: h.Status, ArtifactID: h.ArtifactId, ArtifactDigest: h.ArtifactDigest, Destination: h.Destination, HumanAction: h.HumanAction, ReadbackOracle: h.ReadbackOracle, Preconditions: h.Preconditions, ApprovalReference: h.ApprovalReference, SourceOfTruth: h.SourceOfTruth, Freshness: h.Freshness}
}
func mapDrift(d *sourcev1.DistributionDriftResponse) *DistributionDrift {
	if d == nil {
		return nil
	}
	return &DistributionDrift{State: d.State, SourceChanged: d.SourceChanged, DestinationChanged: d.DestinationChanged, CurrentSourceDigest: d.CurrentSourceDigest, RecordedSourceDigest: d.RecordedSourceDigest, CurrentArtifactDigest: d.CurrentArtifactDigest, RecordedArtifactDigest: d.RecordedArtifactDigest, Actions: d.Actions, SourceOfTruth: d.SourceOfTruth, Freshness: d.Freshness}
}
func safeSourceError(err error) string {
	if err == nil {
		return ""
	}
	return strings.ReplaceAll(strings.TrimSpace(err.Error()), "\n", " ")
}
