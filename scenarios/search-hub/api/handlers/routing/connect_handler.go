package routing

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"connectrpc.com/connect"

	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"

	"search-hub/handlers/routing/sourceledger"
	internalrouting "search-hub/internal/routing"
	"search-hub/internal/subscriber"
)

// Querier is the router seam the Connect handler depends on. Production wires
// *internalrouting.Router; handler tests substitute a fake so the transport
// edge is exercised without real provider fan-out.
type Querier interface {
	Query(ctx context.Context, req *routingv1.QueryRequest) (*routingv1.QueryResponse, error)
	Status(ctx context.Context) (*routingv1.StatusResponse, error)
	ProviderStatus(ctx context.Context, providerID string) (*routingv1.ProviderStatusResponse, error)
	RepromoteProvider(ctx context.Context, providerID string) error
}

// Deps wires the seams the routing Connect handler needs.
type Deps struct {
	Router     Querier
	Subscriber *subscriber.Provider
	Logger     *log.Logger
}

type connectHandler struct {
	deps Deps
}

// NewConnectHandler constructs the RoutingService handler. Logger defaults to
// log.Default() when nil.
func NewConnectHandler(d Deps) *connectHandler {
	if d.Logger == nil {
		d.Logger = log.Default()
	}
	return &connectHandler{deps: d}
}

// Compile-time guarantee the handler satisfies the generated interface. A new
// RPC added to routing.proto that the handler hasn't implemented fails here.
var _ = func() any {
	type routingServiceHandler interface {
		Query(context.Context, *connect.Request[routingv1.QueryRequest]) (*connect.Response[routingv1.QueryResponse], error)
		Status(context.Context, *connect.Request[routingv1.StatusRequest]) (*connect.Response[routingv1.StatusResponse], error)
		ProviderStatus(context.Context, *connect.Request[routingv1.ProviderStatusRequest]) (*connect.Response[routingv1.ProviderStatusResponse], error)
		Repromote(context.Context, *connect.Request[routingv1.RepromoteRequest]) (*connect.Response[routingv1.RepromoteResponse], error)
	}
	var _ routingServiceHandler = (*connectHandler)(nil)
	return nil
}()

func (h *connectHandler) Query(ctx context.Context, req *connect.Request[routingv1.QueryRequest]) (*connect.Response[routingv1.QueryResponse], error) {
	ctx = sourceledger.WithProof(ctx, req.Header())
	if local, selected := withoutSubscriber(req.Msg); selected {
		return h.queryWithSubscriber(ctx, req, local)
	}
	if req.Header().Get("Search-Hub-Timing") != "1" {
		return h.queryLocal(ctx, req.Msg)
	}
	var timing internalrouting.QueryTiming
	response, err := h.queryLocal(internalrouting.WithQueryTiming(ctx, &timing), req.Msg)
	if err == nil && timing.Attempted {
		outcome := "recorded"
		if timing.Dropped {
			outcome = "dropped"
		}
		response.Header().Set("Search-Hub-Telemetry", outcome)
		response.Header().Set("Server-Timing", fmt.Sprintf(
			"sh-setup;dur=%.3f, sh-plan;dur=%.3f, sh-retrieve;dur=%.3f, sh-assemble;dur=%.3f, sh-record;dur=%.3f",
			float64(timing.Setup.Microseconds())/1000, float64(timing.Plan.Microseconds())/1000,
			float64(timing.Retrieve.Microseconds())/1000, float64(timing.Assemble.Microseconds())/1000,
			float64(timing.Record.Microseconds())/1000))
	}
	return response, err
}

func (h *connectHandler) queryLocal(ctx context.Context, req *routingv1.QueryRequest) (*connect.Response[routingv1.QueryResponse], error) {
	queryResponse, err := h.deps.Router.Query(ctx, req)
	if err != nil {
		connectErr := toConnectError(err)
		if connect.CodeOf(connectErr) == connect.CodeInternal {
			h.deps.Logger.Printf("routing.Query failed (%T)", err)
		}
		return nil, connectErr
	}
	response := connect.NewResponse(queryResponse)
	response.Header().Set("Cache-Control", "private, no-store")
	return response, nil
}

func (h *connectHandler) Repromote(ctx context.Context, req *connect.Request[routingv1.RepromoteRequest]) (*connect.Response[routingv1.RepromoteResponse], error) {
	if err := h.deps.Router.RepromoteProvider(ctx, req.Msg.GetProviderId()); err != nil {
		connectErr := toConnectError(err)
		if connect.CodeOf(connectErr) == connect.CodeInternal {
			h.deps.Logger.Printf("routing.Repromote(%q): %v", req.Msg.GetProviderId(), err)
		}
		return nil, connectErr
	}
	return connect.NewResponse(&routingv1.RepromoteResponse{
		ProviderId: req.Msg.GetProviderId(),
		Reset_:     true,
		Message:    "graded-empty demotion evidence cleared; automatic routing may probe the provider",
	}), nil
}

// Status reports federation health (Phase 7): per-provider reachability plus
// classifier/reranker availability. It delegates to the router, which never
// fails on an individual provider — a registry read failure is the only error
// path (an opaque Internal so store internals never leak).
func (h *connectHandler) Status(ctx context.Context, _ *connect.Request[routingv1.StatusRequest]) (*connect.Response[routingv1.StatusResponse], error) {
	resp, err := h.deps.Router.Status(ctx)
	if err != nil {
		h.deps.Logger.Printf("routing.Status: %v", err)
		return nil, connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
	return connect.NewResponse(resp), nil
}

// ProviderStatus probes the exact selected provider without invoking the
// federation-wide status operation. Successful responses include separate
// X-Search-Hub-Selected-Owner-* projection headers for identity, status-RPC
// delivery, owner endpoint reachability, freshness, and supported fallback.
// The fallback header remains UNKNOWN until an approved owner/task contract
// supplies evidence.
func (h *connectHandler) ProviderStatus(ctx context.Context, req *connect.Request[routingv1.ProviderStatusRequest]) (*connect.Response[routingv1.ProviderStatusResponse], error) {
	resp, err := h.deps.Router.ProviderStatus(ctx, req.Msg.GetProviderId())
	if err != nil {
		connectErr := toConnectError(err)
		if connect.CodeOf(connectErr) == connect.CodeInternal {
			h.deps.Logger.Printf("routing.ProviderStatus(%q): %v", req.Msg.GetProviderId(), err)
		}
		return nil, connectErr
	}
	// Keep owner identity, selected scope, and the health payload joined at the
	// transport boundary. A malformed/mismatched router response must never be
	// rendered as readiness evidence for the caller's selected provider.
	expectedID := strings.TrimSpace(req.Msg.GetProviderId())
	if resp == nil || strings.TrimSpace(resp.GetProviderId()) != expectedID || resp.GetHealth() == nil || strings.TrimSpace(resp.GetHealth().GetProviderId()) != expectedID {
		h.deps.Logger.Printf("routing.ProviderStatus(%q): response identity contract violated", expectedID)
		return nil, connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
	response := connect.NewResponse(resp)
	projectSelectedOwnerStatus(expectedID, resp).writeHeaders(response.Header())
	return response, nil
}

// toConnectError translates routing-domain sentinels into Connect codes at the
// transport edge (the domain layer never imports connect). A caller mistake
// (ErrInvalidQuery) becomes InvalidArgument with its message; everything else
// is an opaque Internal so registry/transport internals never leak.
func toConnectError(err error) error {
	if err == nil {
		return nil
	}
	var invalid internalrouting.ErrInvalidQuery
	if errors.As(err, &invalid) {
		return connect.NewError(connect.CodeInvalidArgument, invalid)
	}
	var invalidProvider internalrouting.ErrInvalidProviderStatusRequest
	if errors.As(err, &invalidProvider) {
		return connect.NewError(connect.CodeInvalidArgument, invalidProvider)
	}
	var providerNotFound internalrouting.ErrProviderStatusNotFound
	if errors.As(err, &providerNotFound) {
		return connect.NewError(connect.CodeNotFound, providerNotFound)
	}
	return connect.NewError(connect.CodeInternal, errors.New("internal error"))
}
