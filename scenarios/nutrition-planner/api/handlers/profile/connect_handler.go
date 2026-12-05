package profile

import (
	"context"
	"errors"
	"log"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/profile"
	eligibilityH "nutrition-planner/handlers/eligibility"
	"nutrition-planner/internal/eligibility"
	"nutrition-planner/internal/planeligibility"
	internal "nutrition-planner/internal/profile"
	recipe "nutrition-planner/internal/recipe"
	"nutrition-planner/internal/starter"
	workspace "nutrition-planner/internal/workspace"
)

type connectHandler struct {
	s           internal.Service
	ws          workspace.Service
	recipes     recipe.Service
	logger      *log.Logger
	planReviews *eligibilityH.SavedPlanReviews
}

func NewConnectHandler(s internal.Service, ws workspace.Service, recipes recipe.Service, l *log.Logger) *connectHandler {
	if l == nil {
		l = log.Default()
	}
	return &connectHandler{s: s, ws: ws, recipes: recipes, logger: l}
}

func (h *connectHandler) WithSavedPlanReviews(reviews *eligibilityH.SavedPlanReviews) *connectHandler {
	h.planReviews = reviews
	return h
}

func workspaceID(ctx context.Context, id string, ws workspace.Service) (string, error) {
	ownerSubject := workspace.LocalOwnerSubject
	if id == "" {
		return "", connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	if _, err := ws.Get(ctx, id, ownerSubject); err != nil {
		var nf workspace.ErrNotFound
		if errors.As(err, &nf) {
			return "", connect.NewError(connect.CodeNotFound, err)
		}
		var forbidden workspace.ErrForbidden
		if errors.As(err, &forbidden) {
			return "", connect.NewError(connect.CodePermissionDenied, err)
		}
		return "", connect.NewError(connect.CodeInternal, err)
	}
	return id, nil
}

func (h *connectHandler) GetProfile(ctx context.Context, q *connect.Request[v1.GetProfileRequest]) (*connect.Response[v1.GetProfileResponse], error) {
	id, e := workspaceID(ctx, q.Msg.WorkspaceId, h.ws)
	if e != nil {
		return nil, e
	}
	p, e := h.s.Get(ctx, id)
	if e != nil {
		var nf internal.ErrNotFound
		if errors.As(e, &nf) {
			return nil, connect.NewError(connect.CodeNotFound, e)
		}
		return nil, connect.NewError(connect.CodeInternal, e)
	}
	return connect.NewResponse(&v1.GetProfileResponse{Profile: toProto(p)}), nil
}

func (h *connectHandler) SaveProfileDraft(ctx context.Context, q *connect.Request[v1.SaveProfileDraftRequest]) (*connect.Response[v1.SaveProfileDraftResponse], error) {
	id, e := workspaceID(ctx, q.Msg.WorkspaceId, h.ws)
	if e != nil {
		return nil, e
	}
	p, e := h.s.SaveDraft(ctx, id, q.Msg.DraftJson, q.Msg.ExpectedRevision)
	if e != nil {
		if errors.Is(e, internal.ErrStaleRevision) {
			return nil, connect.NewError(connect.CodeAborted, e)
		}
		return nil, connect.NewError(connect.CodeInternal, e)
	}
	return connect.NewResponse(&v1.SaveProfileDraftResponse{Profile: toProto(p)}), nil
}

func (h *connectHandler) SetTemporaryPriorities(ctx context.Context, q *connect.Request[v1.SetTemporaryPrioritiesRequest]) (*connect.Response[v1.SetTemporaryPrioritiesResponse], error) {
	id, err := workspaceID(ctx, q.Msg.WorkspaceId, h.ws)
	if err != nil {
		return nil, err
	}
	if q.Msg.ExpectedRevision == nil || *q.Msg.ExpectedRevision < 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a non-negative expected_revision is required"))
	}
	var priorities *internal.TemporaryPriorities
	if input := q.Msg.TemporaryPriorities; input != nil {
		priorities = &internal.TemporaryPriorities{
			FromDate: input.FromDate, ThroughDate: input.ThroughDate, SlotName: input.SlotName, TimeZone: input.TimeZone,
			CostWeight: input.CostWeight, EffortWeight: input.EffortWeight, VarietyWeight: input.VarietyWeight,
		}
	}
	p, err := h.s.SetTemporaryPriorities(ctx, id, *q.Msg.ExpectedRevision, priorities)
	switch {
	case errors.Is(err, internal.ErrStaleRevision):
		return nil, connect.NewError(connect.CodeAborted, err)
	case errors.Is(err, internal.ErrInvalidTemporaryPriorities):
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	case err != nil:
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.SetTemporaryPrioritiesResponse{Profile: toProto(p)}), nil
}

func (h *connectHandler) PreviewProfile(ctx context.Context, q *connect.Request[v1.ApplyProfileRequest]) (*connect.Response[v1.PreviewProfileResponse], error) {
	in, err := h.profileInput(ctx, q.Msg)
	if err != nil {
		return nil, err
	}
	current, err := h.s.Get(ctx, in.WorkspaceID)
	var notFound internal.ErrNotFound
	if err != nil && !errors.As(err, &notFound) {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	proposed, err := internal.Propose(current, in)
	if err != nil {
		return nil, profileEditError(err)
	}
	counts, err := h.countFits(ctx, proposed)
	if err != nil {
		return nil, err
	}
	if h.planReviews != nil {
		counts.SavedPlanEligibility = h.planReviews.Preview(ctx, in.WorkspaceID, planeligibility.ProfileEvidence(current), planeligibility.ProfileEvidence(proposed))
	}
	return connect.NewResponse(counts), nil
}

func (h *connectHandler) ApplyProfile(ctx context.Context, q *connect.Request[v1.ApplyProfileRequest]) (*connect.Response[v1.ApplyProfileResponse], error) {
	in, err := h.profileInput(ctx, q.Msg)
	if err != nil {
		return nil, err
	}
	applied, err := h.s.Apply(ctx, in)
	if err != nil {
		return nil, profileEditError(err)
	}
	counts, err := h.countFits(ctx, applied)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1.ApplyProfileResponse{
		Profile: toProto(applied), MatchingMeals: counts.MatchingMeals,
		NeedsReviewMeals: counts.NeedsReviewMeals, ExcludedMeals: counts.ExcludedMeals,
	}), nil
}

func (h *connectHandler) profileInput(ctx context.Context, msg *v1.ApplyProfileRequest) (internal.ApplyInput, error) {
	id, err := workspaceID(ctx, msg.WorkspaceId, h.ws)
	if err != nil {
		return internal.ApplyInput{}, err
	}
	var devices []internal.KitchenDevice
	if msg.ReplaceKitchenDevices {
		devices = make([]internal.KitchenDevice, 0, len(msg.KitchenDevices))
		for _, device := range msg.KitchenDevices {
			item := internal.KitchenDevice{ID: device.GetId(), Type: device.GetType(), Count: device.GetCount(), Capacity: device.GetCapacity(), Capabilities: device.GetCapabilities()}
			if err := item.Validate(); err != nil {
				return internal.ApplyInput{}, connect.NewError(connect.CodeInvalidArgument, err)
			}
			devices = append(devices, item)
		}
	}
	return internal.ApplyInput{
		WorkspaceID: id, ExpectedRevision: msg.ExpectedRevision, HouseholdServings: msg.HouseholdServings,
		CompleteSetup: msg.CompleteSetup, SetupDraftJSON: msg.SetupDraftJson,
		UseNeutralRanking: msg.UseNeutralRanking,
		Preset:            msg.Preset, ExcludedGroups: msg.ExcludedGroups, Allergies: msg.Allergies, Appliances: msg.Appliances,
		Cookware: msg.Cookware, Tools: msg.Tools, KitchenDevices: devices,
		CostWeight: msg.CostWeight, EffortWeight: msg.EffortWeight, VarietyWeight: msg.VarietyWeight,
	}, nil
}

func profileEditError(err error) error {
	if errors.Is(err, internal.ErrStaleRevision) {
		return connect.NewError(connect.CodeAborted, err)
	}
	return connect.NewError(connect.CodeInvalidArgument, err)
}

func (h *connectHandler) countFits(ctx context.Context, p internal.Profile) (*v1.PreviewProfileResponse, error) {
	counts := &v1.PreviewProfileResponse{}
	if h.recipes == nil {
		return counts, nil
	}
	items, err := h.recipes.List(ctx, p.WorkspaceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	rules := eligibilityProfile(p)
	for _, item := range append(items, starter.Available(p.WorkspaceID, items)...) {
		if item.Archived {
			continue
		}
		if item.Revision == 0 {
			counts.NeedsReviewMeals++
			continue
		}
		decision := eligibility.Evaluate(rules, eligibility.Candidate{Revision: item.Revision, Groups: item.Groups, AllergenEvidence: mapEvidence(item.AllergenEvidence), Methods: eligibilityMethods(item.Methods)})
		switch decision.Status {
		case eligibility.Eligible:
			counts.MatchingMeals++
		case eligibility.NeedsInformation:
			counts.NeedsReviewMeals++
		case eligibility.Ineligible:
			counts.ExcludedMeals++
		}
	}
	return counts, nil
}

func eligibilityProfile(p internal.Profile) eligibility.Profile {
	functions := make([]string, 0)
	for _, device := range p.KitchenDevices {
		functions = append(functions, device.Capabilities...)
	}
	return eligibility.Profile{Revision: p.Revision, ExcludedGroups: append(append([]string(nil), p.ActiveRules...), p.ExcludedGroups...), Allergies: p.Allergies, Appliances: p.Appliances, Cookware: p.Cookware, Tools: p.Tools, DeviceFunctions: functions}
}

func eligibilityMethods(methods []recipe.Method) []eligibility.Method {
	out := make([]eligibility.Method, 0, len(methods))
	for _, method := range methods {
		out = append(out, eligibility.Method{ID: method.ID, Name: method.Name, PreparationMode: method.PreparationMode, RequiredAppliances: method.RequiredAppliances, RequiredCookware: method.RequiredCookware, RequiredTools: method.RequiredTools, RequiredDeviceFunctions: method.RequiredDeviceFunctions})
	}
	return out
}

func mapEvidence(in map[string]string) map[string]eligibility.EvidenceState {
	out := make(map[string]eligibility.EvidenceState, len(in))
	for key, value := range in {
		out[key] = eligibility.EvidenceState(value)
	}
	return out
}

func toProto(p internal.Profile) *v1.Profile {
	devices := make([]*v1.KitchenDevice, 0, len(p.KitchenDevices))
	for _, device := range p.KitchenDevices {
		devices = append(devices, &v1.KitchenDevice{Id: device.ID, Type: device.Type, Count: device.Count, Capacity: device.Capacity, Capabilities: device.Capabilities})
	}
	var priorities *v1.TemporaryPriorities
	if saved := p.TemporaryPriorities; saved != nil {
		priorities = &v1.TemporaryPriorities{
			FromDate: saved.FromDate, ThroughDate: saved.ThroughDate, SlotName: saved.SlotName, TimeZone: saved.TimeZone,
			CostWeight: saved.CostWeight, EffortWeight: saved.EffortWeight, VarietyWeight: saved.VarietyWeight,
		}
	}
	return &v1.Profile{WorkspaceId: p.WorkspaceID, Revision: p.Revision, Preset: p.Preset, PresetVersion: p.PresetVersion, ActiveRules: p.ActiveRules, ExcludedGroups: p.ExcludedGroups, Allergies: p.Allergies, Appliances: p.Appliances, Cookware: p.Cookware, Tools: p.Tools, KitchenDevices: devices, CostWeight: p.CostWeight, EffortWeight: p.EffortWeight, VarietyWeight: p.VarietyWeight, DraftJson: p.DraftJSON, TemporaryPriorities: priorities, HouseholdServings: &p.HouseholdServings}
}
