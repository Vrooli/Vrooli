package routes

import (
	"context"
	"log"

	"tunnel-manager/internal/authz"
	"tunnel-manager/internal/logging"
	"tunnel-manager/internal/routes"
	"tunnel-manager/internal/scenarioroot"

	"connectrpc.com/connect"

	routesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes"
)

// Deps wires the seams the Connect routes handler needs.
type Deps struct {
	Catalog    *scenarioroot.Resolver
	Service    routes.Service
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

func (h *connectHandler) ListRoutes(ctx context.Context, req *connect.Request[routesv1.ListRoutesRequest]) (*connect.Response[routesv1.ListRoutesResponse], error) {
	results, err := h.deps.Service.List(ctx, tierFromProto(req.Msg.Tier))
	if err != nil {
		h.deps.Logger.Printf("routes.ListRoutes: %v", err)
		return nil, routes.ToConnectError(err)
	}
	resp := &routesv1.ListRoutesResponse{Routes: make([]*routesv1.Route, 0, len(results))}
	if req.Msg.IncludeAvailableApps && h.deps.Catalog != nil {
		apps, err := h.deps.Catalog.Apps(ctx)
		if err != nil {
			h.deps.Logger.Printf("routes.ListRoutes: app discovery: %v", err)
		}
		for _, app := range apps {
			resp.AvailableApps = append(resp.AvailableApps, &routesv1.AvailableApp{Scenario: app.Scenario, Name: app.Name, Category: app.Category, LocalPort: app.LocalPort})
		}
	}
	for _, r := range results {
		resp.Routes = append(resp.Routes, domainToProto(r))
	}
	return connect.NewResponse(resp), nil
}

func (h *connectHandler) GetRoute(ctx context.Context, req *connect.Request[routesv1.GetRouteRequest]) (*connect.Response[routesv1.GetRouteResponse], error) {
	got, err := h.deps.Service.Get(ctx, req.Msg.Id)
	if err != nil {
		connectErr := routes.ToConnectError(err)
		if connect.CodeOf(connectErr) == connect.CodeInternal {
			h.deps.Logger.Printf("routes.GetRoute(%q): %v", req.Msg.Id, err)
		}
		return nil, connectErr
	}
	return connect.NewResponse(&routesv1.GetRouteResponse{Route: domainToProto(got)}), nil
}

func (h *connectHandler) CreateRoute(ctx context.Context, req *connect.Request[routesv1.CreateRouteRequest]) (*connect.Response[routesv1.CreateRouteResponse], error) {
	if err := h.deps.Authorizer.Authorize(ctx, authz.OperationRoutesCreate, req.Header()); err != nil {
		return nil, authz.ToConnectError(err)
	}
	if req.Msg.LeaseId != "" {
		return nil, routes.ToConnectError(routes.ErrInvalidRoute{Field: "lease_id", Reason: "only the exposure service assigns leases"})
	}
	in := routes.CreateInput{
		Subdomain: req.Msg.Subdomain,
		Scenario:  req.Msg.Scenario,
		Domain:    req.Msg.Domain,
		LocalPort: int(req.Msg.LocalPort),
		Tier:      tierFromProto(req.Msg.Tier),

		HealthPath:     req.Msg.HealthPath,
		Source:         sourceFromProto(req.Msg.Source),
		ServiceTarget:  req.Msg.ServiceTarget,
		PublicExposure: publicExposureFromProto(req.Msg.PublicExposure),
	}
	if req.Msg.Enabled != nil {
		in.Enabled = req.Msg.Enabled
	}
	// Only Expose validates the process witness and installs a shutdown timer.
	if in.Source == routes.SourceExternal && (in.Enabled == nil || *in.Enabled) {
		return nil, routes.ToConnectError(routes.ErrInvalidRoute{Field: "enabled", Reason: "save local apps switched off, then verify the owner and start remote access"})
	}
	created, err := h.deps.Service.Create(ctx, in)
	if err != nil {
		connectErr := routes.ToConnectError(err)
		if connect.CodeOf(connectErr) == connect.CodeInternal {
			h.deps.Logger.Printf("routes.CreateRoute: %v", err)
		}
		return nil, connectErr
	}
	return connect.NewResponse(&routesv1.CreateRouteResponse{Route: domainToProto(created)}), nil
}

func (h *connectHandler) UpdateRoute(ctx context.Context, req *connect.Request[routesv1.UpdateRouteRequest]) (*connect.Response[routesv1.UpdateRouteResponse], error) {
	if err := h.deps.Authorizer.Authorize(ctx, authz.OperationRoutesUpdate, req.Header()); err != nil {
		return nil, authz.ToConnectError(err)
	}
	in := routes.UpdateInput{
		Subdomain:      req.Msg.Subdomain,
		Scenario:       req.Msg.Scenario,
		Domain:         req.Msg.Domain,
		LocalPort:      int(req.Msg.LocalPort),
		Tier:           tierFromProto(req.Msg.Tier),
		HealthPath:     req.Msg.HealthPath,
		Source:         sourceFromProto(req.Msg.Source),
		ServiceTarget:  req.Msg.ServiceTarget,
		PublicExposure: publicExposureFromProto(req.Msg.PublicExposure),
	}
	if req.Msg.Enabled != nil {
		in.Enabled = req.Msg.Enabled
	}
	if version := req.Msg.ExpectedUpdatedAt; version != nil {
		if err := version.CheckValid(); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		at := version.AsTime()
		in.ExpectedUpdatedAt = &at
	}
	updated, err := h.deps.Service.Update(ctx, req.Msg.Id, in)
	if err != nil {
		connectErr := routes.ToConnectError(err)
		if connect.CodeOf(connectErr) == connect.CodeInternal {
			h.deps.Logger.Printf("routes.UpdateRoute(%q): %v", req.Msg.Id, err)
		}
		return nil, connectErr
	}
	return connect.NewResponse(&routesv1.UpdateRouteResponse{Route: domainToProto(updated)}), nil
}

func (h *connectHandler) DeleteRoute(ctx context.Context, req *connect.Request[routesv1.DeleteRouteRequest]) (*connect.Response[routesv1.DeleteRouteResponse], error) {
	if err := h.deps.Authorizer.Authorize(ctx, authz.OperationRoutesDelete, req.Header()); err != nil {
		return nil, authz.ToConnectError(err)
	}
	deleted, err := h.deps.Service.Delete(ctx, req.Msg.Id)
	if err != nil {
		h.deps.Logger.Printf("routes.DeleteRoute(%q): %v", req.Msg.Id, err)
		return nil, routes.ToConnectError(err)
	}
	return connect.NewResponse(&routesv1.DeleteRouteResponse{Deleted: deleted}), nil
}
