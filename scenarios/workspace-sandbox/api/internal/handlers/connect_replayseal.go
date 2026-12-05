package handlers

import (
	"context"
	"errors"
	"fmt"

	"connectrpc.com/connect"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace"
	"workspace-sandbox/internal/replayseal"
)

func (h *ConnectHandler) CreateReplaySeal(ctx context.Context, req *connect.Request[workspacev1.CreateReplaySealRequest]) (*connect.Response[workspacev1.CreateReplaySealResponse], error) {
	role, err := replayRole(req.Msg.GetRole())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	id, err := parseSandboxID(req.Msg.GetSandboxId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if _, err = h.Service.Get(ctx, id); err != nil {
		return nil, domainConnectError(err)
	}
	owner, err := h.replaySealOwner()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("replay seal owner is unavailable"))
	}
	snapshot, err := owner.Create(ctx, req.Msg.GetSandboxId(), req.Msg.GetCaseId(), role)
	if err != nil {
		if errors.Is(err, replayseal.ErrAlreadySealed) || errors.Is(err, replayseal.ErrTampered) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(&workspacev1.CreateReplaySealResponse{Success: true, CaseId: snapshot.CaseID, Role: wireReplayRole(snapshot.Role), SealDigest: snapshot.Digest, FileCount: snapshot.Files, TotalBytes: snapshot.Bytes}), nil
}

func (h *ConnectHandler) ResolveReplaySeal(_ context.Context, req *connect.Request[workspacev1.ResolveReplaySealRequest]) (*connect.Response[workspacev1.ResolveReplaySealResponse], error) {
	role, err := replayRole(req.Msg.GetRole())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	owner, err := h.replaySealOwner()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("replay seal owner is unavailable"))
	}
	root, err := owner.Resolve(req.Msg.GetCaseId(), role, req.Msg.GetSealDigest())
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&workspacev1.ResolveReplaySealResponse{Success: true, CaseId: req.Msg.GetCaseId(), Role: wireReplayRole(role), SealDigest: req.Msg.GetSealDigest(), WorkspaceRoot: root}), nil
}

func (h *ConnectHandler) VerifyReplaySeal(_ context.Context, req *connect.Request[workspacev1.VerifyReplaySealRequest]) (*connect.Response[workspacev1.VerifyReplaySealResponse], error) {
	role, err := replayRole(req.Msg.GetRole())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	owner, err := h.replaySealOwner()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("replay seal owner is unavailable"))
	}
	err = owner.Verify(req.Msg.GetCaseId(), role, req.Msg.GetSealDigest())
	if err != nil {
		if errors.Is(err, replayseal.ErrTampered) {
			return connect.NewResponse(&workspacev1.VerifyReplaySealResponse{Success: true, Intact: false, TamperDetected: true, CaseId: req.Msg.GetCaseId(), Role: wireReplayRole(role), SealDigest: req.Msg.GetSealDigest()}), nil
		}
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(&workspacev1.VerifyReplaySealResponse{Success: true, Intact: true, CaseId: req.Msg.GetCaseId(), Role: wireReplayRole(role), SealDigest: req.Msg.GetSealDigest()}), nil
}

func (h *ConnectHandler) replaySealOwner() (*replayseal.Owner, error) {
	h.sealOnce.Do(func() {
		h.sealOwner, h.sealErr = replayseal.NewDefaultOwner(func(ctx context.Context, sandboxID string) (string, error) {
			id, err := parseSandboxID(sandboxID)
			if err != nil {
				return "", err
			}
			return h.Service.GetWorkspacePath(ctx, id)
		})
	})
	return h.sealOwner, h.sealErr
}

func replayRole(role workspacev1.ReplaySealRole) (replayseal.Role, error) {
	switch role {
	case workspacev1.ReplaySealRole_REPLAY_SEAL_ROLE_SOURCE:
		return replayseal.RoleSource, nil
	case workspacev1.ReplaySealRole_REPLAY_SEAL_ROLE_CANDIDATE:
		return replayseal.RoleCandidate, nil
	case workspacev1.ReplaySealRole_REPLAY_SEAL_ROLE_REFERENCE:
		return replayseal.RoleReference, nil
	default:
		return "", fmt.Errorf("unsupported replay seal role %s", role)
	}
}

func wireReplayRole(role replayseal.Role) workspacev1.ReplaySealRole {
	switch role {
	case replayseal.RoleSource:
		return workspacev1.ReplaySealRole_REPLAY_SEAL_ROLE_SOURCE
	case replayseal.RoleCandidate:
		return workspacev1.ReplaySealRole_REPLAY_SEAL_ROLE_CANDIDATE
	case replayseal.RoleReference:
		return workspacev1.ReplaySealRole_REPLAY_SEAL_ROLE_REFERENCE
	default:
		return workspacev1.ReplaySealRole_REPLAY_SEAL_ROLE_UNSPECIFIED
	}
}
