package exposure

import (
	"context"
	"google.golang.org/protobuf/types/known/timestamppb"
	"log"
	"math"
	"time"

	"tunnel-manager/handlers"
	"tunnel-manager/internal/authz"
	"tunnel-manager/internal/exposure"
	"tunnel-manager/internal/logging"

	"connectrpc.com/connect"

	exposurev1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure"
)

// Deps wires the seams the Connect exposure handler needs.
type Deps struct {
	Service    exposure.Service
	Logger     *log.Logger
	Authorizer authz.Authorizer
}

type connectHandler struct {
	deps Deps
}

func NewConnectHandler(d Deps) *connectHandler {
	d.Logger = logging.DefaultLogger(d.Logger)
	d.Authorizer = authz.DefaultLocalOperator(d.Authorizer)
	return &connectHandler{deps: d}
}

func (h *connectHandler) Expose(ctx context.Context, req *connect.Request[exposurev1.ExposeRequest]) (*connect.Response[exposurev1.ExposeResponse], error) {
	if err := h.deps.Authorizer.Authorize(ctx, authz.OperationExposureExpose, req.Header()); err != nil {
		return nil, authz.ToConnectError(err)
	}
	duration, err := readDuration(req.Msg.TtlSeconds, req.Msg.UntilStopped, req.Msg.ExpiresAt)
	if err != nil {
		return nil, exposure.ToConnectError(err)
	}
	lease, url, localPort, portAssigned, err := h.deps.Service.Expose(ctx, exposure.ExposeInput{
		LocalOwnerID: req.Msg.LocalOwnerId,
		Scenario:     req.Msg.Scenario,
		Duration:     duration,
		RequestedBy:  req.Msg.RequestedBy,
	})
	if err != nil {
		connectErr := exposure.ToConnectError(err)
		if connect.CodeOf(connectErr) == connect.CodeInternal {
			h.deps.Logger.Printf("exposure.Expose(%q): %v", req.Msg.Scenario, err)
		}
		return nil, connectErr
	}
	return connect.NewResponse(&exposurev1.ExposeResponse{
		Lease:        leaseToProto(lease),
		PublicUrl:    url,
		LocalPort:    handlers.Int32(localPort),
		PortAssigned: portAssigned,
	}), nil
}

func (h *connectHandler) ExtendLease(ctx context.Context, req *connect.Request[exposurev1.ExtendLeaseRequest]) (*connect.Response[exposurev1.ExtendLeaseResponse], error) {
	if err := h.deps.Authorizer.Authorize(ctx, authz.OperationExposureExtend, req.Header()); err != nil {
		return nil, authz.ToConnectError(err)
	}
	duration, err := readDuration(req.Msg.TtlSeconds, req.Msg.UntilStopped, req.Msg.ExpiresAt)
	if err != nil {
		return nil, exposure.ToConnectError(err)
	}
	lease, err := h.deps.Service.ExtendLease(ctx, req.Msg.LeaseId, duration)
	if err != nil {
		connectErr := exposure.ToConnectError(err)
		if connect.CodeOf(connectErr) == connect.CodeInternal {
			h.deps.Logger.Printf("exposure.ExtendLease(%q): %v", req.Msg.LeaseId, err)
		}
		return nil, connectErr
	}
	return connect.NewResponse(&exposurev1.ExtendLeaseResponse{Lease: leaseToProto(lease)}), nil
}

func (h *connectHandler) RevokeLease(ctx context.Context, req *connect.Request[exposurev1.RevokeLeaseRequest]) (*connect.Response[exposurev1.RevokeLeaseResponse], error) {
	if err := h.deps.Authorizer.Authorize(ctx, authz.OperationExposureRevoke, req.Header()); err != nil {
		return nil, authz.ToConnectError(err)
	}
	retracted, err := h.deps.Service.RevokeLease(ctx, req.Msg.LeaseId)
	if err != nil {
		connectErr := exposure.ToConnectError(err)
		if connect.CodeOf(connectErr) == connect.CodeInternal {
			h.deps.Logger.Printf("exposure.RevokeLease(%q): %v", req.Msg.LeaseId, err)
		}
		return nil, connectErr
	}
	return connect.NewResponse(&exposurev1.RevokeLeaseResponse{Retracted: retracted}), nil
}

func (h *connectHandler) Unexpose(ctx context.Context, req *connect.Request[exposurev1.UnexposeRequest]) (*connect.Response[exposurev1.UnexposeResponse], error) {
	if err := h.deps.Authorizer.Authorize(ctx, authz.OperationExposureRevoke, req.Header()); err != nil {
		return nil, authz.ToConnectError(err)
	}
	retracted, leaseID, err := h.deps.Service.Unexpose(ctx, req.Msg.Scenario)
	if err != nil {
		connectErr := exposure.ToConnectError(err)
		if connect.CodeOf(connectErr) == connect.CodeInternal {
			h.deps.Logger.Printf("exposure.Unexpose(%q): %v", req.Msg.Scenario, err)
		}
		return nil, connectErr
	}
	return connect.NewResponse(&exposurev1.UnexposeResponse{Retracted: retracted, LeaseId: leaseID}), nil
}

func (h *connectHandler) ListLeases(ctx context.Context, req *connect.Request[exposurev1.ListLeasesRequest]) (*connect.Response[exposurev1.ListLeasesResponse], error) {
	leases, err := h.deps.Service.ListLeases(ctx, leaseStatusFromProto(req.Msg.Status))
	if err != nil {
		h.deps.Logger.Printf("exposure.ListLeases: %v", err)
		return nil, exposure.ToConnectError(err)
	}
	resp := &exposurev1.ListLeasesResponse{Leases: make([]*exposurev1.Lease, 0, len(leases))}
	for _, l := range leases {
		resp.Leases = append(resp.Leases, leaseToProto(l))
	}
	return connect.NewResponse(resp), nil
}

func (h *connectHandler) ListExposures(ctx context.Context, _ *connect.Request[exposurev1.ListExposuresRequest]) (*connect.Response[exposurev1.ListExposuresResponse], error) {
	exposures, err := h.deps.Service.ListExposures(ctx)
	if err != nil {
		h.deps.Logger.Printf("exposure.ListExposures: %v", err)
		return nil, exposure.ToConnectError(err)
	}
	resp := &exposurev1.ListExposuresResponse{Exposures: make([]*exposurev1.Exposure, 0, len(exposures))}
	for _, e := range exposures {
		resp.Exposures = append(resp.Exposures, exposureToProto(e))
	}
	return connect.NewResponse(resp), nil
}

func (h *connectHandler) IsExposed(ctx context.Context, req *connect.Request[exposurev1.IsExposedRequest]) (*connect.Response[exposurev1.IsExposedResponse], error) {
	exposed, url, err := h.deps.Service.IsExposed(ctx, req.Msg.Scenario)
	if err != nil {
		connectErr := exposure.ToConnectError(err)
		if connect.CodeOf(connectErr) == connect.CodeInternal {
			h.deps.Logger.Printf("exposure.IsExposed(%q): %v", req.Msg.Scenario, err)
		}
		return nil, connectErr
	}
	return connect.NewResponse(&exposurev1.IsExposedResponse{Exposed: exposed, PublicUrl: url}), nil
}

func (h *connectHandler) Reconcile(ctx context.Context, req *connect.Request[exposurev1.ReconcileRequest]) (*connect.Response[exposurev1.ReconcileResponse], error) {
	if err := h.deps.Authorizer.Authorize(ctx, authz.OperationExposureReconcile, req.Header()); err != nil {
		return nil, authz.ToConnectError(err)
	}
	reaped, err := h.deps.Service.Reconcile(ctx)
	if err != nil {
		h.deps.Logger.Printf("exposure.Reconcile: %v", err)
		return nil, exposure.ToConnectError(err)
	}
	return connect.NewResponse(&exposurev1.ReconcileResponse{
		LeasesReaped: handlers.Int32(reaped),
	}), nil
}

func readDuration(seconds int64, untilStopped bool, at *timestamppb.Timestamp) (exposure.Duration, error) {
	if seconds < 0 || seconds > math.MaxInt64/int64(time.Second) {
		return exposure.Duration{}, exposure.ErrInvalidExposure{Field: "ttl_seconds", Reason: "out of range"}
	}
	d := exposure.Duration{TTL: time.Duration(seconds) * time.Second, UntilStopped: untilStopped}
	if at != nil {
		if at.CheckValid() != nil || at.AsTime().IsZero() {
			return exposure.Duration{}, exposure.ErrInvalidExposure{Field: "expires_at", Reason: "invalid timestamp"}
		}
		d.ExpiresAt = at.AsTime()
	}
	return d, nil
}

func (h *connectHandler) CheckLocalApp(ctx context.Context, req *connect.Request[exposurev1.CheckLocalAppRequest]) (*connect.Response[exposurev1.CheckLocalAppResponse], error) {
	if err := h.deps.Authorizer.Authorize(ctx, authz.OperationExposureExpose, req.Header()); err != nil {
		return nil, authz.ToConnectError(err)
	}
	status, owner, err := exposure.CheckLocalApp(ctx, int(req.Msg.Port))
	if err != nil {
		return nil, exposure.ToConnectError(err)
	}
	return connect.NewResponse(&exposurev1.CheckLocalAppResponse{OwnerId: owner, Status: handlers.Int32(status)}), nil
}
