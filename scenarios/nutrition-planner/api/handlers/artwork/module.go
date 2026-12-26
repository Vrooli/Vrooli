package artwork

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/endpoints"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/artwork"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/artwork/artwork_v1connect"

	"nutrition-planner/internal/artwork"
	"nutrition-planner/internal/module"
	"nutrition-planner/internal/workspace"
)

const imagePath = "/api/v1/artwork/{workspace}/{id}"

type handler struct {
	service    *artwork.Service
	workspaces workspace.Service
}

func Module(service *artwork.Service, workspaces workspace.Service) module.Module {
	h := &handler{service: service, workspaces: workspaces}
	path, rpcHandler := rpc.NewArtworkServiceHandler(h)
	return module.Module{Name: "artwork", Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: rpcHandler})
		r.HandleFunc(imagePath, h.image).Methods(http.MethodGet)
	}, Endpoints: Endpoints}
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "artwork_get_settings", Path: rpc.ArtworkServiceGetArtworkSettingsProcedure, Method: "POST", Summary: "Read local artwork permission, capability, and job history", Category: "artwork"},
	{ID: "artwork_set_permission", Path: rpc.ArtworkServiceSetArtworkPermissionProcedure, Method: "POST", Summary: "Set workspace permission for local artwork generation", Category: "artwork"},
	{ID: "artwork_quote", Path: rpc.ArtworkServiceQuoteArtworkProcedure, Method: "POST", Summary: "Quote a local artwork attempt without submitting it", Category: "artwork"},
	{ID: "artwork_update", Path: rpc.ArtworkServiceUpdateArtworkProcedure, Method: "POST", Summary: "Accept, resume, cancel, review, or activate a scoped artwork job", Category: "artwork"},
	{ID: "artwork_list_active", Path: rpc.ArtworkServiceListActiveArtworkProcedure, Method: "POST", Summary: "Read activated artwork for pinned recipe revisions", Category: "artwork"},
	{ID: "artwork_image", Path: imagePath, Method: "GET", Summary: "Load generated artwork for review or display", Category: "artwork",
		Response: &module.Schema{Type: "binary"}, RESTException: &module.RESTException{
			Reason: endpoints.RESTReasonBrowserSurface, Note: "Browsers load reviewed images by URL in a native image element.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "none", Conformance: "none"},
				Response: module.RESTPayload{Transport: "binary", Conformance: "external_shape"},
				Error:    module.RESTPayload{Transport: "text", Conformance: "external_shape"},
			},
		}},
}

func (h *handler) scope(ctx context.Context, id string) error {
	if id == "" {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("workspace is required"))
	}
	_, err := h.workspaces.Get(ctx, id, workspace.LocalOwnerSubject)
	return rpcErr(err)
}

func (h *handler) GetArtworkSettings(ctx context.Context, req *connect.Request[v1.ArtworkScope]) (*connect.Response[v1.ArtworkSettings], error) {
	ws := req.Msg.GetWorkspaceId()
	if err := h.scope(ctx, ws); err != nil {
		return nil, err
	}
	settings, err := h.service.Settings(ctx, ws)
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(settingsToProto(settings)), nil
}

func (h *handler) SetArtworkPermission(ctx context.Context, req *connect.Request[v1.SetArtworkPermissionRequest]) (*connect.Response[v1.ArtworkSettings], error) {
	ws := req.Msg.GetWorkspaceId()
	if err := h.scope(ctx, ws); err != nil {
		return nil, err
	}
	settings, err := h.service.SetPermission(ctx, ws, req.Msg.GetLocalGenerationEnabled())
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(settingsToProto(settings)), nil
}

func (h *handler) QuoteArtwork(ctx context.Context, req *connect.Request[v1.QuoteArtworkRequest]) (*connect.Response[v1.ArtworkJob], error) {
	ws := req.Msg.GetWorkspaceId()
	if err := h.scope(ctx, ws); err != nil {
		return nil, err
	}
	selected := req.Msg.GetTarget()
	target := artwork.Target{
		RecipeID: selected.GetRecipeId(), Revision: selected.GetRecipeRevision(),
		Kind:       enumValue(selected.GetKind().String(), "ARTWORK_KIND_"),
		Appearance: enumValue(selected.GetAppearance().String(), "ARTWORK_APPEARANCE_"),
	}
	if target.RecipeID == "" || target.Revision < 1 {
		return nil, rpcErr(artwork.ErrInvalid)
	}
	job, err := h.service.Quote(ctx, ws, target, req.Msg.GetVisualSummary(), req.Msg.GetVariationId())
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(jobToProto(job)), nil
}

func (h *handler) UpdateArtwork(ctx context.Context, req *connect.Request[v1.UpdateArtworkRequest]) (*connect.Response[v1.ArtworkJob], error) {
	ws := req.Msg.GetWorkspaceId()
	if err := h.scope(ctx, ws); err != nil {
		return nil, err
	}
	action := artwork.Action(enumValue(req.Msg.GetAction().String(), "ARTWORK_ACTION_"))
	job, err := h.service.Update(ctx, ws, req.Msg.GetJobId(), action)
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(jobToProto(job)), nil
}

func (h *handler) ListActiveArtwork(ctx context.Context, req *connect.Request[v1.ArtworkScope]) (*connect.Response[v1.ListActiveArtworkResponse], error) {
	ws := req.Msg.GetWorkspaceId()
	if err := h.scope(ctx, ws); err != nil {
		return nil, err
	}
	items, err := h.service.Active(ctx, ws)
	if err != nil {
		return nil, rpcErr(err)
	}
	response := &v1.ListActiveArtworkResponse{}
	for _, item := range items {
		response.Assets = append(response.Assets, &v1.ArtworkJob{Id: item.ID, Target: targetToProto(item.Target),
			Width:         int32(item.Width),  // #nosec G115 -- scanJob rejects persisted dimensions outside 1..4096.
			Height:        int32(item.Height), // #nosec G115 -- scanJob rejects persisted dimensions outside 1..4096.
			ContentSha256: item.ContentHash})
	}
	return connect.NewResponse(response), nil
}

func (h *handler) image(w http.ResponseWriter, req *http.Request) {
	params := mux.Vars(req)
	ws := params["workspace"]
	if err := h.scope(req.Context(), ws); err != nil {
		http.NotFound(w, req)
		return
	}
	art, err := h.service.Image(req.Context(), ws, params["id"])
	if errors.Is(err, artwork.ErrNotFound) {
		http.NotFound(w, req)
		return
	}
	if err != nil {
		http.Error(w, "Artwork could not be loaded.", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", art.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(art.Bytes)))
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(art.Bytes)
}

func enumValue(value, prefix string) string {
	return strings.ToLower(strings.TrimPrefix(value, prefix))
}

func targetToProto(target artwork.Target) *v1.ArtworkTarget {
	return &v1.ArtworkTarget{RecipeId: target.RecipeID, RecipeRevision: target.Revision,
		Kind:       v1.ArtworkKind(v1.ArtworkKind_value["ARTWORK_KIND_"+strings.ToUpper(target.Kind)]),
		Appearance: v1.ArtworkAppearance(v1.ArtworkAppearance_value["ARTWORK_APPEARANCE_"+strings.ToUpper(target.Appearance)])}
}

func jobToProto(j artwork.Job) *v1.ArtworkJob {
	return &v1.ArtworkJob{Id: j.ID, Target: targetToProto(j.Target), RecipeName: j.RecipeName, VisualPrompt: j.Prompt,
		ModelId: j.ModelID, State: v1.ArtworkState(v1.ArtworkState_value["ARTWORK_STATE_"+strings.ToUpper(string(j.State))]),
		QuoteExpiresAt: time.Unix(j.Expires, 0).UTC().Format(time.RFC3339), MaximumProviderChargeCents: j.MaximumProviderChargeCents,
		Detail: j.Detail, ContentSha256: j.ContentHash, Width: int32(j.Width), // #nosec G115 -- scanJob rejects persisted dimensions outside 1..4096.
		Height:        int32(j.Height), // #nosec G115 -- scanJob rejects persisted dimensions outside 1..4096.
		ExecutionTier: j.Tier, ImageToolsJobId: j.ProviderJobID, RightsBasis: artwork.RightsBasis, ContentType: j.ContentType}
}

func settingsToProto(settings artwork.Settings) *v1.ArtworkSettings {
	out := &v1.ArtworkSettings{LocalGenerationEnabled: settings.Enabled, LocalModelReady: settings.ModelReady, CapabilityDetail: settings.CapabilityDetail}
	for _, job := range settings.Jobs {
		out.Jobs = append(out.Jobs, jobToProto(job))
	}
	return out
}

func rpcErr(err error) error {
	var missingWorkspace workspace.ErrNotFound
	var forbiddenWorkspace workspace.ErrForbidden
	switch {
	case err == nil:
		return nil
	case errors.Is(err, artwork.ErrInvalid):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, artwork.ErrOff), errors.Is(err, artwork.ErrExpired), errors.Is(err, artwork.ErrConflict):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, artwork.ErrUnavailable), errors.Is(err, artwork.ErrRemote):
		return connect.NewError(connect.CodeUnavailable, err)
	case errors.Is(err, artwork.ErrNotFound), errors.As(err, &missingWorkspace):
		return connect.NewError(connect.CodeNotFound, errors.New("workspace, recipe, or artwork job not found"))
	case errors.As(err, &forbiddenWorkspace):
		return connect.NewError(connect.CodePermissionDenied, errors.New("this workspace or recipe is unavailable"))
	default:
		return connect.NewError(connect.CodeInternal, errors.New("artwork data could not be loaded or saved"))
	}
}
