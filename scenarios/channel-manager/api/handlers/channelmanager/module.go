// Package channelmanager exposes the manual-operations API.  It intentionally
// never accepts a platform credential: identity creation takes a credential-
// authority reference and every platform interaction remains an operator action.
package channelmanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	assetstudio "channel-manager/integrations/assetstudio"
	"channel-manager/integrations/browser"
	contentdesk "channel-manager/integrations/contentdesk"
	core "channel-manager/internal/channelmanager"
	"channel-manager/internal/module"
	"channel-manager/internal/operator"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	coremodule "github.com/vrooli/api-core/module"
	"github.com/vrooli/api-core/schedule"
	channelmanagerv1 "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager"
	channelmanagerconnect "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager/channelmanager_v1connect"
)

type api struct {
	service   *core.Service
	store     core.Store
	clock     schedule.Clock
	deliverer contentdesk.Deliverer
	browser   core.BrowserDispatch
	assets    assetstudio.Resolver
	plannerMu sync.Mutex
}

func Module(service *core.Service, store core.Store) module.Module {
	return ModuleWithClock(service, store, schedule.System())
}

func ModuleWithClock(service *core.Service, store core.Store, clock schedule.Clock) module.Module {
	return moduleWithClock(service, store, contentdesk.NewClient(), browser.NewClient(), assetstudio.NewClient(), clock)
}

func moduleWithDeliverer(service *core.Service, store core.Store, deliverer contentdesk.Deliverer) module.Module {
	return moduleWithDependencies(service, store, deliverer, nil)
}

func moduleWithDependencies(service *core.Service, store core.Store, deliverer contentdesk.Deliverer, browser core.BrowserDispatch) module.Module {
	return moduleWithAssetResolver(service, store, deliverer, browser, nil)
}

func moduleWithAssetResolver(service *core.Service, store core.Store, deliverer contentdesk.Deliverer, browser core.BrowserDispatch, assets assetstudio.Resolver) module.Module {
	return moduleWithClock(service, store, deliverer, browser, assets, schedule.System())
}

func moduleWithClock(service *core.Service, store core.Store, deliverer contentdesk.Deliverer, browser core.BrowserDispatch, assets assetstudio.Resolver, clock schedule.Clock) module.Module {
	if clock == nil {
		clock = schedule.System()
	}
	h := &api{service: service, store: store, deliverer: deliverer, browser: browser, assets: assets, clock: clock}
	return module.Module{Name: "channel-manager", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		h.mount(r)
		// Test Genie leases use the routed store and have no access to live
		// adapters. Only immutable declarations are shared with the host.
		if service == nil {
			return
		}
		isolated, _ := core.NewWithClock(nil, nil, clock)
		isolated.Platforms, isolated.Programs = service.Platforms, service.Programs
		isolated.SetBrowserProfileDeclarations(service.BrowserProfiles)
		local := &api{service: isolated, store: store, clock: clock}
		router := mux.NewRouter()
		local.mount(router)
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if database.IsTestMode(req.Context()) && (strings.HasPrefix(req.URL.Path, "/api/v1/channel-manager/") || strings.HasPrefix(req.URL.Path, "/"+channelmanagerconnect.ChannelManagerServiceName+"/")) {
					router.ServeHTTP(w, req)
					return
				}
				next.ServeHTTP(w, req)
			})
		})
	}}
}

func (h *api) mount(r *mux.Router) {
	connectPath, connectHandler := channelmanagerconnect.NewChannelManagerServiceHandler(h)
	connectx.RegisterServices(r, connectx.ServiceMount{Path: connectPath, Handler: connectHandler})
	r.HandleFunc("/api/v1/workspace", h.workspace).Methods(http.MethodGet, http.MethodPut)
	r.HandleFunc("/api/v1/workspace/planner", h.plannerSnapshot).Methods(http.MethodGet, http.MethodPost)
	r.HandleFunc("/api/v1/results", h.results).Methods(http.MethodGet, http.MethodPost)
	r.HandleFunc("/api/v1/released-asset", h.releasedAsset).Methods(http.MethodGet)
	r.HandleFunc("/api/v1/content-drafts", h.contentDrafts).Methods(http.MethodGet)
	r.HandleFunc("/api/v1/channel-manager/overview", h.overview).Methods(http.MethodGet)
	r.HandleFunc("/api/v1/channel-manager/provider-releases", h.providerReleaseSnapshot).Methods(http.MethodGet)
	r.HandleFunc("/api/v1/channel-manager/identities", h.createIdentity).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/channel-manager/identities/{id}", h.updateIdentity).Methods(http.MethodPut)
	r.HandleFunc("/api/v1/channel-manager/identities/{id}/retire", h.retireIdentity).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/channel-manager/identities/{id}/timeline", h.timeline).Methods(http.MethodGet)
	r.HandleFunc("/api/v1/channel-manager/identities/{id}/start", h.start).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/channel-manager/actions", h.enqueue).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/channel-manager/actions/{id}/complete", h.complete).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/channel-manager/actions/{id}/dispatch-browser", h.dispatchBrowser).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/channel-manager/identities/{id}/automation", h.assignAutomation).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/channel-manager/portfolio", h.configurePortfolio).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/channel-manager/identities/{id}/observations", h.observe).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/channel-manager/identities/{id}/eligibility", h.eligibility).Methods(http.MethodGet)
	r.HandleFunc("/api/v1/channel-manager/releases/preview", h.previewRelease).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/channel-manager/releases/{id}/metrics", h.recordMetric).Methods(http.MethodPost)
}

var errBrowserOperator = errors.New("browser automation requires a verified operator")

func requireBrowserOperator(w http.ResponseWriter, r *http.Request) bool {
	if operator.Verified(r.Context()) {
		return true
	}
	writeJSON(w, http.StatusForbidden, map[string]string{"error": errBrowserOperator.Error()})
	return false
}

func (h *api) dispatchBrowser(w http.ResponseWriter, r *http.Request) {
	if !requireBrowserOperator(w, r) {
		return
	}
	if h.browser == nil {
		writeError(w, errors.New("browser automation is not configured"))
		return
	}
	executionID, err := h.dispatchAndRecord(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"execution_id": executionID})
}

func (h *api) assignAutomation(w http.ResponseWriter, r *http.Request) {
	if !requireBrowserOperator(w, r) {
		return
	}
	var req struct {
		ConsumerProfileKey string   `json:"consumer_profile_key"`
		SessionProfileRef  string   `json:"session_profile_ref"`
		WorkflowRef        string   `json:"workflow_ref"`
		EnabledActionKinds []string `json:"enabled_action_kinds"`
		OperatorNote       string   `json:"operator_note"`
	}
	if !decode(w, r, &req) {
		return
	}
	ledger, readErr := h.store.Snapshot(r.Context(), h.service)
	if readErr != nil {
		writeJSON(w, 503, map[string]string{"error": "Ledger unavailable."})
		return
	}
	err := ledger.AssignAutomation(mux.Vars(r)["id"], req.ConsumerProfileKey, req.SessionProfileRef, req.WorkflowRef, req.EnabledActionKinds, req.OperatorNote)
	if err == nil {
		err = h.store.Save(r.Context(), ledger)
	}

	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"identity_id": mux.Vars(r)["id"]})
}

func (h *api) configurePortfolio(w http.ResponseWriter, r *http.Request) {
	var policy core.PortfolioPolicy
	if !decode(w, r, &policy) {
		return
	}
	ledger, readErr := h.store.Snapshot(r.Context(), h.service)
	if readErr != nil {
		writeJSON(w, 503, map[string]string{"error": "Ledger unavailable."})
		return
	}
	err := ledger.ConfigurePortfolioPolicy(policy)
	if err == nil {
		err = h.store.Save(r.Context(), ledger)
	}

	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, policy)
}

func (h *api) previewRelease(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PlatformID                string `json:"platform_id"`
		Caption                   string `json:"caption"`
		Title                     string `json:"title"`
		PostType                  string `json:"post_type"`
		FormatKind                string `json:"format_kind"`
		MediaWidth                int    `json:"media_width"`
		MediaHeight               int    `json:"media_height"`
		DisclosureVisible         bool   `json:"disclosure_visible"`
		DisclosureInVisibleRegion bool   `json:"disclosure_in_visible_region"`
		FirstComment              string `json:"first_comment"`
	}
	if !decode(w, r, &req) {
		return
	}
	ledger, readErr := h.store.Snapshot(r.Context(), h.service)
	if readErr != nil {
		writeJSON(w, 503, map[string]string{"error": "Ledger unavailable."})
		return
	}
	preview, err := ledger.PreviewRelease(core.PreviewInput{PlatformID: req.PlatformID, Caption: req.Caption, Title: req.Title, PostType: req.PostType, FormatKind: req.FormatKind, MediaWidth: req.MediaWidth, MediaHeight: req.MediaHeight, DisclosureVisible: req.DisclosureVisible, DisclosureInVisibleRegion: req.DisclosureInVisibleRegion, FirstComment: req.FirstComment})

	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (h *api) GetOverview(ctx context.Context, _ *connect.Request[channelmanagerv1.GetOverviewRequest]) (*connect.Response[channelmanagerv1.GetOverviewResponse], error) {
	ledger, readErr := h.store.Snapshot(ctx, h.service)
	if readErr != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("ledger unavailable"))
	}

	response := &channelmanagerv1.GetOverviewResponse{}
	for _, identity := range ledger.Identities {
		response.Identities = append(response.Identities, &channelmanagerv1.Identity{Id: identity.ID, PlatformId: identity.PlatformID, Purpose: identity.Purpose, EnvironmentRef: identity.EnvironmentRef, Status: identity.Status, LaneGrants: identity.LaneGrants, Handle: identity.Handle, DisplayLabel: identity.DisplayLabel, Lifecycle: identity.Lifecycle, AutomationMode: identity.AutomationMode})
	}
	for _, action := range ledger.Actions {
		if action.RolledCount < 0 || action.RolledCount > math.MaxInt32 {
			return nil, connect.NewError(connect.CodeOutOfRange, errors.New("action roll count is outside the supported range"))
		}
		response.Actions = append(response.Actions, &channelmanagerv1.Action{Id: action.ID, IdentityId: action.IdentityID, Kind: action.Kind, Window: action.Window.Format(time.RFC3339), Status: string(action.Status), RolledCount: int32(action.RolledCount)})
	}
	return connect.NewResponse(response), nil
}

// GetManualHandoffRecords exposes only release receipts and samples associated
// with an explicit, bounded draft scope. Identity and account records are never
// copied into this reporting surface.
func (h *api) GetManualHandoffRecords(ctx context.Context, request *connect.Request[channelmanagerv1.GetManualHandoffRecordsRequest]) (*connect.Response[channelmanagerv1.GetManualHandoffRecordsResponse], error) {
	ids := make([]string, 0, len(request.Msg.DraftIds))
	wanted := make(map[string]struct{}, len(request.Msg.DraftIds))
	for _, raw := range request.Msg.DraftIds {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("draft_ids cannot contain an empty ID"))
		}
		if _, ok := wanted[id]; ok {
			continue
		}
		wanted[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 || len(ids) > 100 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("draft_ids must contain between 1 and 100 unique IDs"))
	}
	response := &channelmanagerv1.GetManualHandoffRecordsResponse{DraftIds: ids}
	ledger, readErr := h.store.Snapshot(ctx, h.service)
	if readErr != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("ledger unavailable"))
	}
	for _, release := range ledger.Releases {
		if _, ok := wanted[release.DraftID]; !ok {
			continue
		}
		completedAt := ""
		if !release.CompletedAt.IsZero() {
			completedAt = release.CompletedAt.UTC().Format(time.RFC3339Nano)
		}
		response.Releases = append(response.Releases, &channelmanagerv1.ManualReleaseRecord{Id: release.ID, DraftId: release.DraftID, Status: release.Status, PlatformPostId: release.PlatformPostID, PublishedUrl: release.PublishedURL, CompletedAt: completedAt})
	}
	for _, sample := range ledger.MetricSamples {
		if _, ok := wanted[sample.DraftID]; !ok {
			continue
		}
		response.MetricSamples = append(response.MetricSamples, &channelmanagerv1.ManualMetricSample{Id: sample.ID, ReleaseId: sample.ReleaseID, DraftId: sample.DraftID, Metric: sample.Metric, Value: sample.Value, ObservedAt: sample.ObservedAt.UTC().Format(time.RFC3339Nano), DeliveryStatus: sample.DeliveryStatus})
	}

	sort.Slice(response.Releases, func(i, j int) bool { return response.Releases[i].Id < response.Releases[j].Id })
	sort.Slice(response.MetricSamples, func(i, j int) bool { return response.MetricSamples[i].Id < response.MetricSamples[j].Id })
	return connect.NewResponse(response), nil
}

func (h *api) DeliverMetricSample(ctx context.Context, request *connect.Request[channelmanagerv1.DeliverMetricSampleRequest]) (*connect.Response[channelmanagerv1.DeliverMetricSampleResponse], error) {
	if h.deliverer == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("content desk delivery is not configured"))
	}
	ledger, readErr := h.store.Snapshot(ctx, h.service)
	if readErr != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("ledger unavailable"))
	}
	sample := ledger.MetricSamples[request.Msg.SampleId]
	if sample == nil {

		return nil, connect.NewError(connect.CodeNotFound, errors.New("metric sample not found"))
	}
	copy := *sample

	err := h.deliverer.DeliverMetric(ctx, contentdesk.MetricSample{ID: copy.ID, ReleaseID: copy.ReleaseID, DraftID: copy.DraftID, Metric: copy.Metric, Value: copy.Value, ObservedAt: copy.ObservedAt})
	if err == nil {
		err = ledger.AcknowledgeMetric(copy.ID)
	}
	if err == nil {
		err = h.store.Save(ctx, ledger)
	}

	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	return connect.NewResponse(&channelmanagerv1.DeliverMetricSampleResponse{DeliveryStatus: "acknowledged"}), nil
}

func (h *api) AssignAutomation(ctx context.Context, request *connect.Request[channelmanagerv1.AssignAutomationRequest]) (*connect.Response[channelmanagerv1.AssignAutomationResponse], error) {
	if !operator.Verified(ctx) {
		return nil, connect.NewError(connect.CodePermissionDenied, errBrowserOperator)
	}
	ledger, readErr := h.store.Snapshot(ctx, h.service)
	if readErr != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("ledger unavailable"))
	}
	err := ledger.AssignAutomation(request.Msg.IdentityId, request.Msg.ConsumerProfileKey, request.Msg.SessionProfileRef, request.Msg.WorkflowRef, request.Msg.EnabledActionKinds, request.Msg.OperatorNote)
	if err == nil {
		err = h.store.Save(ctx, ledger)
	}

	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&channelmanagerv1.AssignAutomationResponse{IdentityId: request.Msg.IdentityId}), nil
}

func (h *api) DispatchBrowserAction(ctx context.Context, request *connect.Request[channelmanagerv1.DispatchBrowserActionRequest]) (*connect.Response[channelmanagerv1.DispatchBrowserActionResponse], error) {
	if !operator.Verified(ctx) {
		return nil, connect.NewError(connect.CodePermissionDenied, errBrowserOperator)
	}
	if h.browser == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("browser automation is not configured"))
	}
	executionID, err := h.dispatchAndRecord(ctx, request.Msg.ActionId)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&channelmanagerv1.DispatchBrowserActionResponse{ExecutionId: executionID}), nil
}

func Schema() string { return core.Schema() }

var Endpoints = slices.Concat(publicationEndpoints, ledgerEndpoints, workspaceEndpoints, resultsEndpoints, releasedAssetEndpoints)

var ledgerEndpoints = []module.EndpointDescriptor{
	{
		ID: "channel_manager_provider_release_snapshot", Path: "/api/v1/channel-manager/provider-releases", Method: http.MethodGet,
		Summary:     "Read approved release lifecycle metadata",
		Description: "Requires a verified principal with channel-manager:read. Projects the approved internal_project_metadata allowlist; provider references remain in owner state and are omitted. Evidence references are opaque local locators.",
		Category:    "channel-manager", Response: &module.Schema{Type: "object"},
		RESTException: coremodule.OpsRESTException("The authenticated release lifecycle report exposes an allowlisted JSON snapshot to operators without disclosing provider references."),
	},
	{
		ID: "channel_manager_overview", Path: channelmanagerconnect.ChannelManagerServiceGetOverviewProcedure, Method: http.MethodPost,
		Summary: "Get channel manager overview", Description: "Returns identity and queued-action references without credential values.", Category: "channel-manager",
		Response: &module.Schema{Type: "object", Properties: map[string]string{"identities": "array<Identity>", "actions": "array<Action>"}},
	},
	{ID: "channel_manager_manual_handoff_records", Path: channelmanagerconnect.ChannelManagerServiceGetManualHandoffRecordsProcedure, Method: http.MethodPost, Summary: "Read release and metric records for explicit draft IDs only; excludes account identities", Category: "channel-manager"},
	{ID: "channel_manager_eligibility", Path: channelmanagerconnect.ChannelManagerServiceGetEligibilityProcedure, Method: http.MethodPost, Summary: "Get identity lane eligibility", Category: "channel-manager"},
	{ID: "channel_manager_submit_release", Path: channelmanagerconnect.ChannelManagerServiceSubmitReleaseProcedure, Method: http.MethodPost, Summary: "Submit idempotent release", Category: "channel-manager"},
	{ID: "channel_manager_deliver_release", Path: channelmanagerconnect.ChannelManagerServiceDeliverReleaseOutcomeProcedure, Method: http.MethodPost, Summary: "Deliver completed release outcome to Content Desk", Category: "channel-manager"},
	{ID: "channel_manager_deliver_metric", Path: channelmanagerconnect.ChannelManagerServiceDeliverMetricSampleProcedure, Method: http.MethodPost, Summary: "Deliver metric sample to Content Desk", Category: "channel-manager"},
	{ID: "channel_manager_assign_automation", Path: channelmanagerconnect.ChannelManagerServiceAssignAutomationProcedure, Method: http.MethodPost, Summary: "Assign an operator-approved browser profile reference", Category: "channel-manager"},
	{ID: "channel_manager_dispatch_browser", Path: channelmanagerconnect.ChannelManagerServiceDispatchBrowserActionProcedure, Method: http.MethodPost, Summary: "Dispatch a durable queued action to Device Control", Category: "channel-manager"},
	{ID: "channel_manager_recover_browser_action", Path: channelmanagerconnect.ChannelManagerServiceRecoverBrowserActionProcedure, Method: http.MethodPost, Summary: "Recover the original browser execution by key without dispatch", Category: "channel-manager"},
	{ID: "channel_manager_browser_execution_review", Path: channelmanagerconnect.ChannelManagerServiceGetBrowserExecutionReviewProcedure, Method: http.MethodPost, Summary: "Review bounded browser execution status and artifact references", Category: "channel-manager"},
}

// providerReleaseSnapshot reads only the approved cross-owner field allowlist. The verified
// principal and capability checks live at this source boundary so direct
// callers cannot bypass the guard by avoiding a portfolio/consumer proxy.
func (h *api) providerReleaseSnapshot(w http.ResponseWriter, r *http.Request) {
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok || !p.IsVerified() || (!p.ExpiresAt.IsZero() && !h.clock.Now().Before(p.ExpiresAt)) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "verified principal required"})
		return
	}
	if _, err := authn.RequireCapability(r.Context(), "channel-manager:read"); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "channel-manager:read capability required"})
		return
	}
	ledger, readErr := h.store.Snapshot(r.Context(), h.service)
	if readErr != nil {
		writeJSON(w, 503, map[string]string{"error": "Ledger unavailable."})
		return
	}
	snapshot := core.BuildProviderReleaseSnapshot(ledger.Releases, h.clock.Now().UTC())

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	_ = json.NewEncoder(w).Encode(snapshot)
}

func (h *api) overview(w http.ResponseWriter, r *http.Request) {
	ledger, readErr := h.store.Snapshot(r.Context(), h.service)
	if readErr != nil {
		writeJSON(w, 503, map[string]string{"error": "Ledger unavailable."})
		return
	}

	support := map[string]int{}
	for _, outcome := range ledger.ProgramOutcomes {
		support[outcome.ProgramID]++
	}
	identities := make(map[string]core.Identity, len(ledger.Identities))
	for id, identity := range ledger.Identities {
		identities[id] = publicIdentity(*identity)
	}
	automation := make(map[string]publicAutomationAssignment, len(ledger.Automation))
	for identityID, assignment := range ledger.Automation {
		automation[identityID] = publicAutomation(assignment)
	}
	releases := make(map[string]core.ReleaseReceipt, len(ledger.Releases))
	for key, r := range ledger.Releases {
		brief := *r
		brief.Package, brief.Evidence, brief.Attempt = nil, nil, nil
		releases[key] = brief
	}
	writeJSON(w, http.StatusOK, map[string]any{"identities": identities, "actions": ledger.Actions, "platforms": ledger.Platforms, "programs": ledger.Programs, "program_support": support, "flags": ledger.Flags, "releases": releases, "metric_samples": ledger.MetricSamples, "automation": automation, "portfolio": ledger.Portfolio, "program_outcomes": ledger.ProgramOutcomes, "environment_checks": ledger.EnvironmentChecks, "activity_events": ledger.Timeline("", "", "")})
}

func publicIdentity(identity core.Identity) core.Identity {
	identity.CredentialRef = ""
	if identity.Binding != nil {
		binding := *identity.Binding
		binding.Actor, binding.ProofRef = "", ""
		identity.Binding = &binding
	}
	return identity
}

// publicAutomation preserves operator readiness without disclosing Device Control's
// opaque profile/workflow references through the unauthenticated overview.
type publicAutomationAssignment struct {
	ProfileKey   string   `json:"profile_key"`
	EnabledKinds []string `json:"enabled_kinds"`
	OperatorNote string   `json:"operator_note"`
}

func publicAutomation(assignment core.AutomationAssignment) publicAutomationAssignment {
	return publicAutomationAssignment{ProfileKey: assignment.ProfileKey, EnabledKinds: append([]string(nil), assignment.EnabledKinds...), OperatorNote: assignment.OperatorNote}
}

func (h *api) createIdentity(w http.ResponseWriter, r *http.Request) {
	var identity core.Identity
	if !decode(w, r, &identity) {
		return
	}
	if (identity.D009AcceptanceRef != "" || identity.AutomationMode == "operator-gated") && !requireBrowserOperator(w, r) {
		return
	}
	ledger, readErr := h.store.Snapshot(r.Context(), h.service)
	if readErr != nil {
		writeJSON(w, 503, map[string]string{"error": "Ledger unavailable."})
		return
	}
	if err := core.ValidateIdentityInput(identity, true); err != nil {
		writeError(w, err)
		return
	}
	err := ledger.CreateIdentity(identity)
	if err == nil {
		err = h.store.Save(r.Context(), ledger)
	}

	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, publicIdentity(*ledger.Identities[identity.ID]))
}

func (h *api) updateIdentity(w http.ResponseWriter, r *http.Request) {
	var identity core.Identity
	if !decode(w, r, &identity) {
		return
	}
	if (identity.D009AcceptanceRef != "" || identity.AutomationMode == "operator-gated") && !requireBrowserOperator(w, r) {
		return
	}
	ledger, readErr := h.store.Snapshot(r.Context(), h.service)
	if readErr != nil {
		writeJSON(w, 503, map[string]string{"error": "Ledger unavailable."})
		return
	}
	if err := core.ValidateIdentityInput(identity, false); err != nil {
		writeError(w, err)
		return
	}
	err := ledger.UpdateIdentity(mux.Vars(r)["id"], identity)
	if err == nil {
		err = h.store.Save(r.Context(), ledger)
	}

	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, publicIdentity(identity))
}

func (h *api) retireIdentity(w http.ResponseWriter, r *http.Request) {
	ledger, readErr := h.store.Snapshot(r.Context(), h.service)
	if readErr != nil {
		writeJSON(w, 503, map[string]string{"error": "Ledger unavailable."})
		return
	}
	err := ledger.RetireIdentity(mux.Vars(r)["id"])
	if err == nil {
		err = h.store.Save(r.Context(), ledger)
	}

	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "retired"})
}

func (h *api) timeline(w http.ResponseWriter, r *http.Request) {
	ledger, readErr := h.store.Snapshot(r.Context(), h.service)
	if readErr != nil {
		writeJSON(w, 503, map[string]string{"error": "Ledger unavailable."})
		return
	}
	events := ledger.Timeline(mux.Vars(r)["id"], r.URL.Query().Get("action_id"), r.URL.Query().Get("event_type"))

	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

func (h *api) start(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProgramID string `json:"program_id"`
	}
	if !decode(w, r, &req) {
		return
	}
	ledger, readErr := h.store.Snapshot(r.Context(), h.service)
	if readErr != nil {
		writeJSON(w, 503, map[string]string{"error": "Ledger unavailable."})
		return
	}
	err := ledger.StartProgram(mux.Vars(r)["id"], req.ProgramID)
	if err == nil {
		err = h.store.Save(r.Context(), ledger)
	}

	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "warming"})
}

func (h *api) enqueue(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IdentityID     string    `json:"identity_id"`
		Kind           string    `json:"kind"`
		Window         time.Time `json:"window"`
		Seed           uint64    `json:"seed"`
		IdempotencyKey string    `json:"idempotency_key"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Window.IsZero() {
		req.Window = h.clock.Now().UTC()
	}
	ledger, readErr := h.store.Snapshot(r.Context(), h.service)
	if readErr != nil {
		writeJSON(w, 503, map[string]string{"error": "Ledger unavailable."})
		return
	}
	if req.Kind == "publish" {
		writeError(w, core.ErrForbiddenAction)
		return
	}
	a, err := ledger.Enqueue(req.IdentityID, req.Kind, req.Window, req.Seed, req.IdempotencyKey)
	if err == nil {
		err = h.store.Save(r.Context(), ledger)
	}

	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

func (h *api) complete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Evidence string `json:"evidence"`
	}
	if !decode(w, r, &req) {
		return
	}
	ledger, readErr := h.store.Snapshot(r.Context(), h.service)
	if readErr != nil {
		writeJSON(w, 503, map[string]string{"error": "Ledger unavailable."})
		return
	}
	err := ledger.Complete(mux.Vars(r)["id"], req.Evidence, h.clock.Now().UTC())
	if err == nil {
		err = h.store.Save(r.Context(), ledger)
	}

	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "succeeded"})
}

func (h *api) observe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Metric string  `json:"metric"`
		Value  float64 `json:"value"`
	}
	if !decode(w, r, &req) {
		return
	}
	ledger, readErr := h.store.Snapshot(r.Context(), h.service)
	if readErr != nil {
		writeJSON(w, 503, map[string]string{"error": "Ledger unavailable."})
		return
	}
	flag, err := ledger.RecordObservation(mux.Vars(r)["id"], req.Metric, req.Value, h.clock.Now().UTC(), 3, .5)
	if err == nil {
		err = h.store.Save(r.Context(), ledger)
	}

	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"flag": flag})
}

// recordMetric is the operator entry point for the durable metric outbox. It
// records one post-performance sample attributed to a completed release and
// attempts delivery to Content Desk. A delivery failure leaves the sample
// pending and visible; replaying the same sample id retries delivery without
// duplicating the measurement. A measured zero is recorded as zero, never as
// missing data.
func (h *api) recordMetric(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SampleID   string  `json:"sample_id"`
		Metric     string  `json:"metric"`
		Value      float64 `json:"value"`
		ObservedAt string  `json:"observed_at"`
	}
	if !decode(w, r, &req) {
		return
	}
	observedAt := h.clock.Now().UTC()
	if req.ObservedAt != "" {
		parsed, err := time.Parse(time.RFC3339, req.ObservedAt)
		if err != nil {
			writeError(w, fmt.Errorf("observed_at must be an RFC3339 timestamp"))
			return
		}
		observedAt = parsed.UTC()
	}
	ledger, readErr := h.store.Snapshot(r.Context(), h.service)
	if readErr != nil {
		writeJSON(w, 503, map[string]string{"error": "Ledger unavailable."})
		return
	}
	sample, err := ledger.RecordMetric(mux.Vars(r)["id"], req.SampleID, req.Metric, req.Value, observedAt)
	if err == nil {
		err = h.store.Save(r.Context(), ledger)
	}
	if err == nil && h.deliverer != nil && sample.DeliveryStatus != "acknowledged" {
		deliveryErr := h.deliverer.DeliverMetric(r.Context(), contentdesk.MetricSample{ID: sample.ID, ReleaseID: sample.ReleaseID, DraftID: sample.DraftID, Metric: sample.Metric, Value: sample.Value, ObservedAt: sample.ObservedAt})
		if deliveryErr == nil {
			err = ledger.AcknowledgeMetric(sample.ID)
			if err == nil {
				err = h.store.Save(r.Context(), ledger)
			}
		}
	}

	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sample)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	defer r.Body.Close()
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxWorkspaceBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(v); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON request"})
		return false
	}
	return true
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, core.ErrLedgerConflict) || errors.Is(err, core.ErrReconcile) || errors.Is(err, core.ErrPaused) || errors.Is(err, core.ErrRetired) || errors.Is(err, core.ErrCadence) || errors.Is(err, core.ErrForbiddenAction) || errors.Is(err, core.ErrPreconditions) {
		status = http.StatusConflict
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
