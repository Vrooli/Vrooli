package workflows

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/enums"
	"google.golang.org/protobuf/proto"
)

// Only an asynchronous, versioned saved run has a stable admission receipt.
// Seed application precedes execution admission and therefore cannot be part
// of a keyed request. Authentication and profile state stay with the owner.
func executionRequest(key database.ExecutionKey, req *basapi.ExecuteWorkflowRequest) (*database.ExecutionRequest, error) {
	if req.GetWorkflowVersion() < 1 || req.GetWaitForCompletion() || proto.Size(req.GetOptions()) != 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a keyed execution requires an asynchronous saved workflow revision without execution overrides"))
	}
	if p := req.GetParameters(); p != nil {
		// Keep mutable state, profile writes, navigation and capture overrides
		// out of this contract. New proto fields are opt-in.
		if !proto.Equal(p, &basexecution.ExecutionParameters{InitialParams: p.InitialParams, SessionProfileId: p.SessionProfileId}) {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("keyed executions accept only initial_params and an optional read-only session_profile_id"))
		}
		if p.SessionProfileId != nil {
			if id, err := uuid.Parse(p.GetSessionProfileId()); err != nil || id == uuid.Nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid session_profile_id"))
			}
		}
	}
	raw, err := (proto.MarshalOptions{Deterministic: true}).Marshal(req)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid workflow execution request"))
	}
	digest := sha256.Sum256(raw)
	return &database.ExecutionRequest{ExecutionKey: key, RequestDigest: hex.EncodeToString(digest[:])}, nil
}

func (s *service) priorExecution(ctx context.Context, request *database.ExecutionRequest) (*connect.Response[basapi.ExecuteWorkflowResponse], error) {
	if s.deps.Requests == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("workflow execution request index unavailable"))
	}
	binding, err := s.deps.Requests.LookupExecutionRequest(ctx, request.ExecutionKey)
	if errors.Is(err, database.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("cannot verify workflow execution request"))
	}
	if binding.RequestDigest != request.RequestDigest {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("idempotency key already identifies different workflow inputs"))
	}
	if binding.Status == "" {
		return nil, connect.NewError(connect.CodeUnavailable, database.ErrReconciliationRequired)
	}
	response := connect.NewResponse(&basapi.ExecuteWorkflowResponse{ExecutionId: binding.ExecutionID.String(), Status: enums.StringToExecutionStatus(binding.Status)})
	response.Header().Set("Idempotency-Replayed", "true")
	response.Header().Set("X-Vrooli-Browser-Effect", "unverified")
	return response, nil
}
