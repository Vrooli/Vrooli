package scopes

import (
	"context"
	"errors"
	"log"

	"source-ledger/internal/access"
	internaljournal "source-ledger/internal/journal"
	internalpolicy "source-ledger/internal/policy"
	internalrecall "source-ledger/internal/recall"

	"connectrpc.com/connect"
	scopesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes"
)

type livenessProvider interface {
	Liveness(context.Context) (internalrecall.CompactionLiveness, error)
}

type enrichmentProvider interface {
	EnrichmentLiveness(context.Context) (internaljournal.EnrichmentLiveness, error)
}

type connectHandler struct {
	registry   *internalpolicy.Registry
	logger     *log.Logger
	liveness   livenessProvider
	enrichment enrichmentProvider
}

func NewConnectHandler(registry *internalpolicy.Registry, logger *log.Logger, liveness ...livenessProvider) *connectHandler {
	if logger == nil {
		logger = log.Default()
	}
	h := &connectHandler{registry: registry, logger: logger}
	if len(liveness) > 0 {
		h.liveness = liveness[0]
	}
	return h
}

func (h *connectHandler) CreateScope(ctx context.Context, req *connect.Request[scopesv1.CreateScopeRequest]) (*connect.Response[scopesv1.CreateScopeResponse], error) {
	if req.Msg.GetScope() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("scope is required"))
	}
	pb := req.Msg.GetScope()
	definition := internalpolicy.ScopeDefinition{
		ID:    pb.GetId(),
		Label: pb.GetLabel(),
		Config: internalpolicy.Config{
			FrontierTarget:  int(pb.GetFrontierTarget()),
			WakeBudget:      int(pb.GetWakeBudget()),
			WakeBudgetChars: int(pb.GetWakeBudgetChars()),
			MaxEntryLines:   int(pb.GetMaxEntryLines()),
			MaxEntryChars:   int(pb.GetMaxEntryChars()),
		},
	}
	for _, facet := range pb.GetFacets() {
		definition.Facets = append(definition.Facets, internalpolicy.FacetDefinition{ID: facet.GetId(), Label: facet.GetLabel(), Guidance: facet.GetGuidance(), RetentionPolicy: facet.GetRetentionPolicy(), CompactionEligible: facet.GetCompactionEligible(), ResidentBudget: int(facet.GetResidentBudget())})
	}
	if err := h.registry.Create(ctx, definition); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(&scopesv1.CreateScopeResponse{Scope: pb}), nil
}

func (h *connectHandler) ListScopes(ctx context.Context, req *connect.Request[scopesv1.ListScopesRequest]) (*connect.Response[scopesv1.ListScopesResponse], error) {
	gate := access.FromContext(ctx)
	visible := func(scope string) bool {
		return (req.Msg.GetScope() == "" || scope == req.Msg.GetScope()) && (gate == nil || gate.Discoverable(ctx, scope))
	}
	items, err := h.registry.ListVisible(ctx, visible)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	response := &scopesv1.ListScopesResponse{}
	for _, item := range items {
		if !visible(item.ID) {
			continue
		}
		response.Scopes = append(response.Scopes, &scopesv1.Scope{Id: item.ID, Label: item.Label, FrontierTarget: int32(item.Config.FrontierTarget), WakeBudget: int32(item.Config.WakeBudget), MaxEntryLines: int32(item.Config.MaxEntryLines), WakeBudgetChars: int32(item.Config.WakeBudgetChars), MaxEntryChars: int32(item.Config.MaxEntryChars)})
	}
	return connect.NewResponse(response), nil
}

func (h *connectHandler) GetPolicy(ctx context.Context, req *connect.Request[scopesv1.GetPolicyRequest]) (*connect.Response[scopesv1.GetPolicyResponse], error) {
	effective, err := h.registry.Resolve(ctx, req.Msg.GetScope())
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	ctx = internalpolicy.WithScope(ctx, req.Msg.GetScope())
	return connect.NewResponse(&scopesv1.GetPolicyResponse{
		Effective: snapshot(effective), Defaults: snapshot(h.registry.Defaults()),
		Liveness: h.livenessSnapshot(ctx), Enrichment: h.enrichmentSnapshot(ctx),
	}), nil
}

func (h *connectHandler) SetPolicy(ctx context.Context, req *connect.Request[scopesv1.SetPolicyRequest]) (*connect.Response[scopesv1.SetPolicyResponse], error) {
	override := internalpolicy.Override{}
	if req.Msg.FrontierTarget != nil {
		value := int(req.Msg.GetFrontierTarget())
		override.FrontierTarget = &value
	}
	if req.Msg.WakeBudgetLines != nil {
		value := int(req.Msg.GetWakeBudgetLines())
		override.WakeBudget = &value
	}
	if req.Msg.WakeBudgetChars != nil {
		value := int(req.Msg.GetWakeBudgetChars())
		override.WakeBudgetChars = &value
	}
	if req.Msg.MaxEntryLines != nil {
		value := int(req.Msg.GetMaxEntryLines())
		override.MaxEntryLines = &value
	}
	if req.Msg.MaxEntryChars != nil {
		value := int(req.Msg.GetMaxEntryChars())
		override.MaxEntryChars = &value
	}
	effective, err := h.registry.SetOverride(ctx, req.Msg.GetScope(), override)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(&scopesv1.SetPolicyResponse{Effective: snapshot(effective), Defaults: snapshot(h.registry.Defaults()), Liveness: h.livenessSnapshot(internalpolicy.WithScope(ctx, req.Msg.GetScope()))}), nil
}

func (h *connectHandler) ResetPolicy(ctx context.Context, req *connect.Request[scopesv1.ResetPolicyRequest]) (*connect.Response[scopesv1.ResetPolicyResponse], error) {
	effective, err := h.registry.ResetOverride(ctx, req.Msg.GetScope())
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewResponse(&scopesv1.ResetPolicyResponse{Effective: snapshot(effective), Defaults: snapshot(h.registry.Defaults()), Liveness: h.livenessSnapshot(internalpolicy.WithScope(ctx, req.Msg.GetScope()))}), nil
}

func (h *connectHandler) livenessSnapshot(ctx context.Context) *scopesv1.CompactionLiveness {
	if h.liveness == nil {
		return nil
	}
	value, err := h.liveness.Liveness(ctx)
	if err != nil {
		h.logger.Printf("read compaction liveness: %v", err)
		return nil
	}
	return &scopesv1.CompactionLiveness{UnsummarizedLeafCount: int32(value.UnsummarizedLeafCount), OldestUnsummarizedLeafAt: value.OldestUnsummarizedLeafAt, LastSummaryAt: value.LastSummaryAt}
}

func (h *connectHandler) enrichmentSnapshot(ctx context.Context) *scopesv1.EnrichmentLiveness {
	if h.enrichment == nil {
		return nil
	}
	value, err := h.enrichment.EnrichmentLiveness(ctx)
	if err != nil {
		h.logger.Printf("read enrichment liveness: %v", err)
		return nil
	}
	return &scopesv1.EnrichmentLiveness{
		PendingEmbeddings: value.PendingEmbeddings, PendingClassifications: value.PendingClassifications,
		OldestPendingEntryAt: value.OldestPendingEntryAt,
		DeferredEmbeddings:   value.DeferredEmbeddings, DeferredClassifications: value.DeferredClassifications,
	}
}

func snapshot(config internalpolicy.Config) *scopesv1.PolicySnapshot {
	return &scopesv1.PolicySnapshot{
		FrontierTarget: int32(config.FrontierTarget), WakeBudgetLines: int32(config.WakeBudget), WakeBudgetChars: int32(config.WakeBudgetChars), MaxEntryLines: int32(config.MaxEntryLines), MaxEntryChars: int32(config.MaxEntryChars),
		FrontierTargetOrigin: config.Origins.FrontierTarget, WakeBudgetLinesOrigin: config.Origins.WakeBudget, WakeBudgetCharsOrigin: config.Origins.WakeBudgetChars, MaxEntryLinesOrigin: config.Origins.MaxEntryLines, MaxEntryCharsOrigin: config.Origins.MaxEntryChars,
	}
}
