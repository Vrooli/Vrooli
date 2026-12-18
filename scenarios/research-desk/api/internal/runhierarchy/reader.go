// Package runhierarchy reads Agent Manager's source-owned run tree through its
// generated Connect API. It resolves native roots only through the exact
// persisted Web Console session and runner thread association.
package runhierarchy

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"research-desk/internal/childresult"
	"research-desk/internal/peer"

	apiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	apiconnect "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Reader reads bounded run trees from Agent Manager.
type Reader struct {
	Peer *peer.Peer
}

// GetRunTree reads a managed root by the exact Agent Manager run UUID retained
// in Research Desk's launch receipt.
func (r *Reader) GetRunTree(ctx context.Context, runID string) (*apiv1.RunTree, error) {
	if _, err := uuid.Parse(runID); err != nil {
		return nil, errors.New("managed run binding is not a UUID")
	}
	client, err := r.client(ctx)
	if err != nil {
		return nil, err
	}
	response, err := client.GetRunTree(ctx, connect.NewRequest(&apiv1.GetRunTreeRequest{RunId: runID}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

// GetRun reads one exact Agent Manager run, including its canonical terminal
// result. The caller must first prove the run's membership in its commission
// tree; this method owns transport only.
func (r *Reader) GetRun(ctx context.Context, runID string) (*domainv1.Run, error) {
	if _, err := uuid.Parse(runID); err != nil {
		return nil, errors.New("managed run binding is not a UUID")
	}
	client, err := r.client(ctx)
	if err != nil {
		return nil, err
	}
	response, err := client.GetRun(ctx, connect.NewRequest(&apiv1.GetRunRequest{RunId: runID}))
	if err != nil {
		return nil, err
	}
	if response == nil || response.Msg == nil || response.Msg.GetRun() == nil {
		return nil, errors.New("Agent Manager returned no run")
	}
	return response.Msg.GetRun(), nil
}

// VerifyRunArtifacts asks Agent Manager to check exact artifact UUIDs against
// current stored bytes after proving the exact run. Artifact refs never become
// filesystem paths at this boundary.
func (r *Reader) VerifyRunArtifacts(ctx context.Context, runID string, refs []childresult.ArtifactRef) ([]childresult.ArtifactIntegrityVerification, error) {
	runUUID, err := uuid.Parse(runID)
	if err != nil || runUUID.String() != runID || runUUID == uuid.Nil {
		return nil, errors.New("managed run binding is not a canonical UUID")
	}
	if len(refs) == 0 || len(refs) > childresult.MaxArtifacts {
		return nil, errors.New("managed artifact refs are empty or exceed the bounded count")
	}
	requestRefs := make([]*apiv1.ArtifactChecksumRef, 0, len(refs))
	seen := make(map[string]struct{}, len(refs))
	for _, ref := range refs {
		artifactID, ok := childresult.AgentManagerArtifactID(ref.Ref)
		if !ok || !validSHA256(ref.SHA256) {
			return nil, errors.New("managed artifact ref or sha256 is invalid")
		}
		if _, duplicate := seen[artifactID]; duplicate {
			return nil, errors.New("managed artifact ref repeats an artifact UUID")
		}
		seen[artifactID] = struct{}{}
		requestRefs = append(requestRefs, &apiv1.ArtifactChecksumRef{ArtifactId: artifactID, Sha256: ref.SHA256})
	}
	client, err := r.client(ctx)
	if err != nil {
		return nil, err
	}
	response, err := client.VerifyRunArtifacts(ctx, connect.NewRequest(&apiv1.VerifyRunArtifactsRequest{RunId: runID, Artifacts: requestRefs}))
	if err != nil {
		return nil, err
	}
	if response == nil || response.Msg == nil || len(response.Msg.GetResults()) != len(refs) {
		return nil, errors.New("Agent Manager returned incomplete artifact verification results")
	}
	byID := make(map[string]*apiv1.ArtifactVerificationResult, len(refs))
	for _, result := range response.Msg.GetResults() {
		if result == nil {
			return nil, errors.New("Agent Manager returned an empty artifact verification result")
		}
		id, parseErr := uuid.Parse(result.GetArtifactId())
		if parseErr != nil || id == uuid.Nil || id.String() != result.GetArtifactId() {
			return nil, errors.New("Agent Manager returned a non-canonical artifact UUID")
		}
		if _, duplicate := byID[result.GetArtifactId()]; duplicate {
			return nil, errors.New("Agent Manager returned a duplicate artifact verification result")
		}
		byID[result.GetArtifactId()] = result
	}
	checks := make([]childresult.ArtifactIntegrityVerification, 0, len(refs))
	for _, ref := range refs {
		artifactID, _ := childresult.AgentManagerArtifactID(ref.Ref)
		result := byID[artifactID]
		if result == nil {
			return nil, errors.New("Agent Manager omitted an artifact verification result")
		}
		check := childresult.ArtifactIntegrityVerification{Ref: ref.Ref, SHA256: ref.SHA256, ContentSize: result.GetContentSize()}
		switch result.GetStatus() {
		case apiv1.ArtifactVerificationStatus_ARTIFACT_VERIFICATION_STATUS_VERIFIED:
			if !validSHA256(result.GetActualSha256()) || result.GetActualSha256() != ref.SHA256 || result.GetContentSize() < 0 || result.GetReason() != apiv1.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_NONE {
				return nil, errors.New("Agent Manager verified artifact result omitted or contradicted exact digest facts")
			}
			check.State = childresult.StateVerified
			check.ActualSHA256 = result.GetActualSha256()
		case apiv1.ArtifactVerificationStatus_ARTIFACT_VERIFICATION_STATUS_MISMATCH:
			check.State = childresult.StateInvalid
			if result.GetReason() == apiv1.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_WRONG_RUN {
				check.Reason = artifactVerificationReason(result.GetReason())
			} else {
				if !validSHA256(result.GetActualSha256()) || result.GetActualSha256() == ref.SHA256 || result.GetReason() != apiv1.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_NONE {
					return nil, errors.New("Agent Manager mismatched artifact result omitted or contradicted exact digest facts")
				}
				check.Reason = "artifact_payload_digest_mismatch"
				check.ActualSHA256 = result.GetActualSha256()
			}
		case apiv1.ArtifactVerificationStatus_ARTIFACT_VERIFICATION_STATUS_UNKNOWN:
			if result.GetReason() == apiv1.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_WRONG_RUN {
				check.State = childresult.StateInvalid
			} else {
				check.State = childresult.StateUnknown
			}
			check.Reason = artifactVerificationReason(result.GetReason())
			if check.Reason == "" {
				return nil, errors.New("Agent Manager unknown artifact result omitted its reason")
			}
			check.ActualSHA256 = result.GetActualSha256()
			if check.ActualSHA256 != "" && !validSHA256(check.ActualSHA256) {
				return nil, errors.New("Agent Manager returned a malformed artifact digest")
			}
		default:
			return nil, errors.New("Agent Manager returned an unsupported artifact verification status")
		}
		checks = append(checks, check)
	}
	return checks, nil
}

func validSHA256(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func artifactVerificationReason(reason apiv1.ArtifactVerificationReason) string {
	switch reason {
	case apiv1.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_MISSING:
		return "artifact_missing_from_agent_manager_owner"
	case apiv1.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_WRONG_RUN:
		return "artifact_belongs_to_another_run"
	case apiv1.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_OVERSIZE:
		return "artifact_payload_exceeds_agent_manager_verification_cap"
	case apiv1.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_UNREADABLE:
		return "artifact_payload_unreadable"
	case apiv1.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_NONE:
		return ""
	default:
		return ""
	}
}

// GetRunTreeEffortWindow reads the same exact root for a half-open UTC
// interval. Agent Manager owns measurement coverage, freshness and truncation.
func (r *Reader) GetRunTreeEffortWindow(ctx context.Context, runID string, from, to time.Time) (*apiv1.RunTree, error) {
	if _, err := uuid.Parse(runID); err != nil {
		return nil, errors.New("managed run binding is not a UUID")
	}
	from, to = from.UTC(), to.UTC()
	if !from.Before(to) || to.Sub(from) > 90*24*time.Hour {
		return nil, errors.New("effort window must be positive and no longer than 90 days")
	}
	client, err := r.client(ctx)
	if err != nil {
		return nil, err
	}
	response, err := client.GetRunTreeEffortWindow(ctx, connect.NewRequest(&apiv1.GetRunTreeEffortWindowRequest{
		RunId: runID, From: timestamppb.New(from), To: timestamppb.New(to),
	}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

// GetRunTreeByWebConsoleThread uses the exact persisted pair. The Agent
// Manager owner returns a tree only when exactly one root matches.
func (r *Reader) GetRunTreeByWebConsoleThread(ctx context.Context, sessionID, threadID string) (*apiv1.GetRunTreeByWebConsoleThreadResponse, error) {
	if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(threadID) == "" {
		return nil, errors.New("native run binding requires both Web Console session and runner thread IDs")
	}
	client, err := r.client(ctx)
	if err != nil {
		return nil, err
	}
	response, err := client.GetRunTreeByWebConsoleThread(ctx, connect.NewRequest(&apiv1.GetRunTreeByWebConsoleThreadRequest{
		WebConsoleSessionId: sessionID,
		ThreadId:            threadID,
	}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func (r *Reader) client(ctx context.Context) (apiconnect.AgentManagerServiceClient, error) {
	if r == nil || r.Peer == nil || r.Peer.BaseURL == nil {
		return nil, errors.New("Agent Manager run-tree reader is unavailable")
	}
	client, base, option, err := r.Peer.Dial(ctx)
	if err != nil {
		return nil, err
	}
	if client == nil {
		client = http.DefaultClient
	}
	return apiconnect.NewAgentManagerServiceClient(client, base, option), nil
}
