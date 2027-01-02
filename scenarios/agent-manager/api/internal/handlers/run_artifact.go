package handlers

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"

	"agent-manager/internal/orchestration"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	coreidentity "github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
)

func (h *AgentManagerConnectHandler) VerifyRunArtifacts(ctx context.Context, req *connect.Request[apipb.VerifyRunArtifactsRequest]) (*connect.Response[apipb.VerifyRunArtifactsResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	if err := h.validateMessage(req.Msg); err != nil {
		return nil, err
	}
	if len(req.Msg.GetArtifacts()) == 0 || len(req.Msg.GetArtifacts()) > orchestration.MaxRunArtifactVerificationRefs {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("artifacts must contain between 1 and 100 references"))
	}
	runID, err := canonicalUUID(req.Msg.GetRunId(), "run_id")
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	refs := make([]orchestration.ArtifactVerificationRef, 0, len(req.Msg.GetArtifacts()))
	for _, item := range req.Msg.GetArtifacts() {
		if item == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("artifact reference is required"))
		}
		id, parseErr := canonicalUUID(item.GetArtifactId(), "artifact_id")
		if parseErr != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, parseErr)
		}
		if len(item.GetSha256()) != 64 {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("sha256 must contain 64 hexadecimal characters"))
		}
		if _, decodeErr := hex.DecodeString(item.GetSha256()); decodeErr != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("sha256 must contain 64 hexadecimal characters"))
		}
		refs = append(refs, orchestration.ArtifactVerificationRef{ArtifactID: id, SHA256: item.GetSha256()})
	}
	if h == nil || h.h == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("run artifact verification is unavailable"))
	}
	service := h.h.svc.RunArtifactService
	if service == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("run artifact verification is unavailable"))
	}
	results, err := service.VerifyRunArtifacts(ctx, runID, refs)
	if err != nil {
		return nil, workflowConnectError(err)
	}
	response := &apipb.VerifyRunArtifactsResponse{Results: make([]*apipb.ArtifactVerificationResult, 0, len(results))}
	for _, result := range results {
		response.Results = append(response.Results, &apipb.ArtifactVerificationResult{
			ArtifactId:   result.ArtifactID.String(),
			Status:       artifactVerificationStatusToProto(result.Status),
			Reason:       artifactVerificationReasonToProto(result.Reason),
			ActualSha256: result.ActualSHA256,
			ContentSize:  result.ContentSize,
		})
	}
	return connect.NewResponse(response), nil
}

func (h *AgentManagerConnectHandler) StoreRunArtifact(ctx context.Context, req *connect.Request[apipb.StoreRunArtifactRequest]) (*connect.Response[apipb.StoreRunArtifactResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	if err := h.validateMessage(req.Msg); err != nil {
		return nil, err
	}
	if len(req.Msg.GetContent()) > orchestration.MaxRunArtifactBytes {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("artifact content exceeds the 64 MiB limit"))
	}
	if h == nil || h.h == nil || h.h.svc.IdentityService == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("run identity verifier is unavailable"))
	}
	token := strings.TrimSpace(req.Header().Get(cliutil.HeaderAgentIdentityToken))
	if token == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("a verified active run identity is required"))
	}
	verified, err := h.h.svc.VerifyIdentityToken(ctx, token)
	if err != nil || verified == nil || !verified.Valid || verified.Claims == nil || verified.Claims.RunID == uuid.Nil || verified.Claims.Purpose != "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("run identity is invalid, expired, revoked, or not an ordinary run identity"))
	}
	principal, present := coreidentity.PrincipalFromContext(ctx)
	verifiedProvenance := provenance.FromContext(ctx)
	if !present || !principal.IsVerified() || principal.Kind != coreidentity.ActorAgent || principal.Subject != verified.Claims.RunID.String() ||
		!verifiedProvenance.IsVerifiedAgent() || verifiedProvenance.RunID != verified.Claims.RunID.String() {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("verified agent principal must match the run identity"))
	}
	service := h.h.svc.RunArtifactService
	if service == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("run artifact storage is unavailable"))
	}
	stored, err := service.StoreRunArtifact(ctx, verified.Claims.RunID, orchestration.StoreRunArtifactInput{
		Type: req.Msg.GetType(), Name: req.Msg.GetName(), Content: req.Msg.GetContent(),
	})
	if err != nil {
		return nil, workflowConnectError(err)
	}
	return connect.NewResponse(&apipb.StoreRunArtifactResponse{
		ArtifactId: stored.ArtifactID.String(), Sha256: stored.SHA256, ContentSize: stored.ContentSize,
	}), nil
}

func canonicalUUID(value, field string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil || id.String() != value {
		return uuid.Nil, errors.New(field + " must be a canonical UUID")
	}
	return id, nil
}

func artifactVerificationStatusToProto(status orchestration.ArtifactVerificationStatus) apipb.ArtifactVerificationStatus {
	switch status {
	case orchestration.ArtifactVerificationVerified:
		return apipb.ArtifactVerificationStatus_ARTIFACT_VERIFICATION_STATUS_VERIFIED
	case orchestration.ArtifactVerificationMismatch:
		return apipb.ArtifactVerificationStatus_ARTIFACT_VERIFICATION_STATUS_MISMATCH
	default:
		return apipb.ArtifactVerificationStatus_ARTIFACT_VERIFICATION_STATUS_UNKNOWN
	}
}

func artifactVerificationReasonToProto(reason orchestration.ArtifactVerificationReason) apipb.ArtifactVerificationReason {
	switch reason {
	case orchestration.ArtifactVerificationMissing:
		return apipb.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_MISSING
	case orchestration.ArtifactVerificationWrongRun:
		return apipb.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_WRONG_RUN
	case orchestration.ArtifactVerificationOversize:
		return apipb.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_OVERSIZE
	case orchestration.ArtifactVerificationUnreadable:
		return apipb.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_UNREADABLE
	default:
		return apipb.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_NONE
	}
}
