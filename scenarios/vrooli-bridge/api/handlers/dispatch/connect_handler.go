package dispatch

import (
	"context"
	"errors"
	"log"
	"time"

	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/dispatch"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach/jobcase"

	dispatchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/dispatch"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// dryRunHeader is the canonical header cli-core sets on `--dry-run`
// (cli-core/cliutil.DryRunHeader). Mutating Connect methods honour it by
// validating then short-circuiting before the first side effect.
const dryRunHeader = "X-Dry-Run"

// Deps wires the seams the Connect dispatch handler needs.
type Deps struct {
	Service dispatch.Service
	Logger  *log.Logger
}

type connectHandler struct {
	deps Deps
}

// NewConnectHandler constructs the handler, defaulting the logger.
func NewConnectHandler(d Deps) *connectHandler {
	if d.Logger == nil {
		d.Logger = log.Default()
	}
	return &connectHandler{deps: d}
}

// DispatchJob validates {scenario, verb, args} against the allowlist + the
// node's scopes, then (unless a dry-run) creates a durable run, audits the
// dispatch, and pushes the typed job to the node. A case caller is confined
// to this RPC. It never enters the general dispatch/lease/folder gate.
func (h *connectHandler) DispatchJob(ctx context.Context, req *connect.Request[dispatchv1.DispatchJobRequest]) (*connect.Response[dispatchv1.DispatchJobResponse], error) {
	owner, err := auth.RequireDispatchCaller(ctx)
	var scope string
	if errors.Is(err, auth.ErrDispatchServiceScope) {
		var end time.Time
		owner, end, err = auth.CaseCaller(ctx)
		if err == nil {
			scope = owner.Scopes[0]
			// A shorter viewer token can inspect an active run. It cannot
			// authorize an execution extending past its own expiry.
			if until, e := jobcase.Deadline(scope); e != nil || until.After(end) {
				return nil, auth.ToConnectError(auth.ErrCaseDenied)
			}
			var cancel context.CancelFunc
			ctx, cancel = context.WithDeadline(ctx, end)
			defer cancel()
		}
	}
	if err != nil {
		return nil, auth.ToConnectError(err)
	}

	actor := owner.OwnerID
	if actor == "" {
		actor = owner.Email
	}
	if actor == "" {
		actor = "owner"
	}

	dryRun := req.Header().Get(dryRunHeader) == "true"

	decision, err := h.deps.Service.Dispatch(ctx, dispatch.DispatchInput{
		Actor:     actor,
		CaseScope: scope,
		DryRun:    dryRun,
		Job: dispatch.Job{
			NodeID:               req.Msg.NodeId,
			Scenario:             req.Msg.Scenario,
			Verb:                 req.Msg.Verb,
			Args:                 req.Msg.Args,
			RequestID:            req.Msg.GetRequestId(),
			DeploymentTier:       req.Msg.GetDeploymentTier(),
			TimeoutSeconds:       req.Msg.TimeoutSeconds,
			DeviceID:             req.Msg.DeviceId,
			LeaseToken:           req.Msg.LeaseToken,
			CredentialInjections: credentialInjections(req.Msg.GetCredentialInjections()),
		},
	})
	if err != nil {
		connectErr := dispatch.ToConnectError(err)
		// Rejections (allowlist/scope/precondition) are expected operator errors;
		// only log genuine internal failures to avoid noise.
		if !dispatch.IsRejection(err) && connect.CodeOf(connectErr) == connect.CodeInternal {
			h.deps.Logger.Printf("dispatch.DispatchJob(node=%q verb=%q): %v", req.Msg.NodeId, req.Msg.Verb, err)
		}
		return nil, connectErr
	}

	return connect.NewResponse(&dispatchv1.DispatchJobResponse{
		RunId:    decision.RunID,
		DryRun:   decision.DryRun,
		NodeId:   decision.Job.NodeID,
		Scenario: decision.Job.Scenario,
		Verb:     decision.Job.Verb,
		Args:     decision.Job.Args,
		Queued:   decision.Queued,
		Replayed: decision.Replayed,
	}), nil
}

// HoldDeviceLease records the short-lived reach record a device-scoped dispatch
// is checked against. Device-control owns the lease's lifecycle; Bridge stores
// only the token and its expiry. Owner-gated.
func (h *connectHandler) HoldDeviceLease(ctx context.Context, req *connect.Request[dispatchv1.HoldDeviceLeaseRequest]) (*connect.Response[dispatchv1.DeviceLeaseResponse], error) {
	if _, err := auth.RequireDispatchCaller(ctx); err != nil {
		return nil, auth.ToConnectError(err)
	}
	lease, err := h.deps.Service.HoldDeviceLease(ctx, dispatch.HoldDeviceLeaseInput{
		DeviceID:   req.Msg.GetDeviceId(),
		LeaseToken: req.Msg.GetLeaseToken(),
		Actor:      req.Msg.GetActor(),
		TTLSeconds: req.Msg.GetTtlSeconds(),
	})
	if err != nil {
		return nil, dispatch.ToConnectError(err)
	}
	return connect.NewResponse(deviceLeaseResponse(lease)), nil
}

// ReleaseDeviceLease drops a device's reach record. Idempotent; owner-gated.
func (h *connectHandler) ReleaseDeviceLease(ctx context.Context, req *connect.Request[dispatchv1.ReleaseDeviceLeaseRequest]) (*connect.Response[dispatchv1.DeviceLeaseResponse], error) {
	if _, err := auth.RequireDispatchCaller(ctx); err != nil {
		return nil, auth.ToConnectError(err)
	}
	lease, err := h.deps.Service.ReleaseDeviceLease(ctx, dispatch.ReleaseDeviceLeaseInput{
		DeviceID:   req.Msg.GetDeviceId(),
		LeaseToken: req.Msg.GetLeaseToken(),
	})
	if err != nil {
		return nil, dispatch.ToConnectError(err)
	}
	return connect.NewResponse(deviceLeaseResponse(lease)), nil
}

// GetDeviceLease answers whether a token is currently held for a device, so a
// node can authorize a dispatched actuation against Bridge's reach record
// rather than a session it holds. Owner-gated.
func (h *connectHandler) GetDeviceLease(ctx context.Context, req *connect.Request[dispatchv1.GetDeviceLeaseRequest]) (*connect.Response[dispatchv1.DeviceLeaseResponse], error) {
	if _, err := auth.RequireDispatchCaller(ctx); err != nil {
		return nil, auth.ToConnectError(err)
	}
	lease, err := h.deps.Service.GetDeviceLease(ctx, dispatch.GetDeviceLeaseInput{
		DeviceID:   req.Msg.GetDeviceId(),
		LeaseToken: req.Msg.GetLeaseToken(),
	})
	if err != nil {
		return nil, dispatch.ToConnectError(err)
	}
	return connect.NewResponse(deviceLeaseResponse(lease)), nil
}

func deviceLeaseResponse(lease dispatch.DeviceLease) *dispatchv1.DeviceLeaseResponse {
	out := &dispatchv1.DeviceLeaseResponse{DeviceId: lease.DeviceID, Held: lease.Held}
	if !lease.ExpiresAt.IsZero() {
		out.ExpiresAt = timestamppb.New(lease.ExpiresAt.UTC())
	}
	return out
}

func credentialInjections(in []*dispatchv1.CredentialInjection) []dispatch.CredentialInjection {
	if len(in) == 0 {
		return nil
	}
	out := make([]dispatch.CredentialInjection, 0, len(in))
	for _, injection := range in {
		if injection == nil {
			continue
		}
		out = append(out, dispatch.CredentialInjection{LogicalID: injection.GetLogicalId(), Field: injection.GetField(), EnvName: injection.GetEnvName()})
	}
	return out
}
