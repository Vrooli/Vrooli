// Package intents exposes editorial date/daypart intentions. This surface never
// reserves operator time or schedules provider work.
package intents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	internalartifacts "content-desk/internal/artifacts"
	internalintents "content-desk/internal/intents"
	"content-desk/internal/module"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	intentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/intents"
	intentconnect "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/intents/intents_v1connect"
)

type handler struct {
	service internalintents.Service
	work    internalintents.WorkIntentService
}
type revisionSource struct{ repo internalartifacts.Repository }

const (
	WorkIntentReadCapability    = "content-desk:read"
	WorkIntentWriteCapability   = "content-desk:write"
	workIntentSaveOperation     = "content-desk.work-intent.save"
	workIntentWithdrawOperation = "content-desk.work-intent.withdraw"
)

func (s revisionSource) CurrentRevision(ctx context.Context, draftID string) (internalintents.CurrentRevision, error) {
	r, err := s.repo.GetCurrentRevision(ctx, draftID)
	if err != nil {
		return internalintents.CurrentRevision{}, err
	}
	return internalintents.CurrentRevision{DraftID: r.DraftID, Body: r.Body, RevisionID: r.RevisionID}, nil
}

var _ intentconnect.PublicationIntentServiceHandler = handler{}

func (h handler) ListPublicationIntents(ctx context.Context, req *connect.Request[intentv1.ListPublicationIntentsRequest]) (*connect.Response[intentv1.ListPublicationIntentsResponse], error) {
	items, err := h.service.List(ctx, req.Msg.DraftId, req.Msg.Destination)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := &intentv1.ListPublicationIntentsResponse{}
	for _, item := range items {
		out.Intents = append(out.Intents, message(item))
	}
	return connect.NewResponse(out), nil
}
func (h handler) SetPublicationIntent(ctx context.Context, req *connect.Request[intentv1.SetPublicationIntentRequest]) (*connect.Response[intentv1.SetPublicationIntentResponse], error) {
	m := req.Msg
	item, err := h.service.Set(ctx, internalintents.SetInput{DraftID: m.DraftId, Destination: m.Destination, DesiredLocalDate: m.DesiredLocalDate, TimeZone: m.TimeZone, Daypart: m.Daypart, ExpectedRevisionID: m.ExpectedRevisionId, ExpectedBody: m.ExpectedBody, ExpectedIntentVersion: m.ExpectedIntentVersion, IdempotencyKey: m.IdempotencyKey})
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("publication intention not saved: %w", err))
	}
	return connect.NewResponse(&intentv1.SetPublicationIntentResponse{Intent: message(item)}), nil
}
func message(x internalintents.PublicationIntent) *intentv1.PublicationIntent {
	return &intentv1.PublicationIntent{Id: x.ID, DraftId: x.DraftID, Version: x.Version, SourceRevisionId: x.SourceRevisionID, BodySha256: x.BodySHA256, Destination: x.Destination, DesiredLocalDate: x.DesiredLocalDate, TimeZone: x.TimeZone, Daypart: x.Daypart, Status: x.Status, CreatedAt: x.CreatedAt.Format(time.RFC3339Nano)}
}

type saveWorkIntentRequest struct {
	ID                     string                        `json:"id"`
	DraftID                string                        `json:"draft_id"`
	ExpectedWorkRevision   int64                         `json:"expected_work_revision"`
	ExpectedSourceRevision string                        `json:"expected_source_revision_id"`
	SemanticType           string                        `json:"semantic_type"`
	WantedByDate           string                        `json:"wanted_by_date,omitempty"`
	TimeZone               string                        `json:"time_zone,omitempty"`
	RemainingEffortMinutes *int32                        `json:"remaining_effort_minutes,omitempty"`
	PortfolioRef           *internalintents.PortfolioRef `json:"portfolio_ref,omitempty"`
	IdempotencyKey         string                        `json:"idempotency_key"`
}

func (h handler) workSnapshot(w http.ResponseWriter, r *http.Request) {
	if !requireWorkCapability(w, r, WorkIntentReadCapability, "work-intent read requires a verified principal with content-desk:read") {
		return
	}
	snapshot, err := h.work.WorkIntentSnapshot(r.Context())
	if err != nil {
		writeWorkError(w, http.StatusServiceUnavailable, "work_intent_unavailable", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(snapshot)
}

func (h handler) saveWorkIntent(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var req saveWorkIntentRequest
	if err := decoder.Decode(&req); err != nil {
		writeWorkError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeWorkError(w, http.StatusBadRequest, "invalid_request", "request must contain one JSON object")
		return
	}
	if !validWorkIntentID(req.ID) {
		writeWorkError(w, http.StatusBadRequest, "invalid_request", "id must be a non-empty work-intent id without path separators")
		return
	}
	if !requireWorkOperation(w, r, workIntentSaveOperation, req.ID) {
		return
	}
	item, err := h.work.SaveWorkIntent(r.Context(), internalintents.WorkIntentInput{
		ID: req.ID, DraftID: req.DraftID, ExpectedWorkRevision: req.ExpectedWorkRevision,
		ExpectedSourceRevision: req.ExpectedSourceRevision, SemanticType: req.SemanticType,
		WantedByDate: req.WantedByDate, TimeZone: req.TimeZone,
		RemainingEffortMinutes: req.RemainingEffortMinutes, PortfolioRef: req.PortfolioRef,
		IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		writeWorkError(w, http.StatusConflict, "work_intent_conflict", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(internalintents.ProjectWorkIntent(item))
}

func (h handler) withdrawWorkIntent(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if !validWorkIntentID(id) {
		writeWorkError(w, http.StatusBadRequest, "invalid_request", "id must be a non-empty work-intent id without path separators")
		return
	}
	if !requireWorkOperation(w, r, workIntentWithdrawOperation, id) {
		return
	}
	revision, err := strconv.ParseInt(r.URL.Query().Get("expected_revision"), 10, 64)
	if err != nil {
		writeWorkError(w, http.StatusBadRequest, "invalid_request", "expected_revision must be an integer")
		return
	}
	item, err := h.work.WithdrawWorkIntent(r.Context(), id, revision, r.URL.Query().Get("idempotency_key"))
	if err != nil {
		writeWorkError(w, http.StatusConflict, "work_intent_conflict", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(internalintents.ProjectWorkIntent(item))
}

func requireWorkCapability(w http.ResponseWriter, r *http.Request, capability, message string) bool {
	if _, ok := identity.PrincipalFromContext(r.Context()); !ok {
		writeWorkError(w, http.StatusUnauthorized, "authentication_required", "a verified Content Desk principal is required")
		return false
	}
	if _, err := authn.RequireCapability(r.Context(), capability); err != nil {
		writeWorkError(w, http.StatusForbidden, "capability_required", message)
		return false
	}
	return true
}

func requireWorkOperation(w http.ResponseWriter, r *http.Request, operation, id string) bool {
	if _, ok := identity.PrincipalFromContext(r.Context()); !ok {
		writeWorkError(w, http.StatusUnauthorized, "authentication_required", "a verified Content Desk principal is required")
		return false
	}
	if _, err := authn.RequireCapability(r.Context(), WorkIntentWriteCapability); err != nil {
		writeWorkError(w, http.StatusForbidden, "capability_required", "a verified principal with content-desk:write is required")
		return false
	}
	target := "content-desk:work-intent/" + id
	if _, err := authn.RequireOperation(r.Context(), WorkIntentWriteCapability, operation, target); err != nil {
		writeWorkError(w, http.StatusForbidden, "operation_not_authorized", "the principal cannot perform this operation on this work intent")
		return false
	}
	return true
}

func validWorkIntentID(id string) bool {
	id = strings.TrimSpace(id)
	return id != "" && !strings.ContainsAny(id, "/\\\x00")
}

func writeWorkError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "message": message})
}

func Module(db *database.RoutedDB, authConfigs ...authn.Config) module.Module {
	var authConfig authn.Config
	if len(authConfigs) > 0 {
		authConfig = authConfigs[0]
	}
	revisions := revisionSource{repo: internalartifacts.NewSQLiteRepository(db)}
	service := handler{service: internalintents.NewService(db, revisions), work: internalintents.NewWorkIntentService(db, revisions)}
	path, h := intentconnect.NewPublicationIntentServiceHandler(service)
	return module.Module{Name: "intents", Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: h})
		workAuth := authn.Middleware(authConfig)
		r.Handle("/api/v1/marketing/work-intents", workAuth(http.HandlerFunc(service.workSnapshot))).Methods(http.MethodGet)
		r.Handle("/api/v1/marketing/work-intents", workAuth(http.HandlerFunc(service.saveWorkIntent))).Methods(http.MethodPost)
		r.Handle("/api/v1/marketing/work-intents/{id}", workAuth(http.HandlerFunc(service.withdrawWorkIntent))).Methods(http.MethodDelete)
	}, Endpoints: Endpoints}
}
func Schema() string { return internalintents.Schema() }

var Endpoints = []module.EndpointDescriptor{
	{ID: "intent_list", Path: intentconnect.PublicationIntentServiceListPublicationIntentsProcedure, Method: "POST", Summary: "List desired date and daypart intentions", Category: "plan"},
	{ID: "intent_set", Path: intentconnect.PublicationIntentServiceSetPublicationIntentProcedure, Method: "POST", Summary: "Record revision-guarded editorial timing intention", Category: "plan"},
	workIntentEndpoint("marketing_work_intent_snapshot", "GET", "/api/v1/marketing/work-intents", "Read Content Desk's versioned editorial work-intent snapshot"),
	workIntentEndpoint("marketing_work_intent_save", "POST", "/api/v1/marketing/work-intents", "Save revision-guarded editorial preparation work"),
	workIntentEndpoint("marketing_work_intent_withdraw", "DELETE", "/api/v1/marketing/work-intents/{id}", "Withdraw editorial preparation work with an explicit tombstone"),
}

func workIntentEndpoint(id, method, path, summary string) module.EndpointDescriptor {
	return module.EndpointDescriptor{
		ID: id, Method: method, Path: path, Summary: summary,
		Description: "Owner-native marketing.work-intent v1; GET requires verified content-desk:read, writes require verified content-desk:write and an exact operation/object check. Publication timing, provider release, and accepted human allocation remain separate facts.",
		Category:    "plan",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonBrowserSurface,
			Note:   "Content Desk owner read/write surface for versioned editorial work intent; route-scoped authn middleware requires content-desk:read for GET and content-desk:write plus exact operation authority for writes. It is independent of Personal Planner availability.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Error:    module.RESTPayload{Transport: "json", Conformance: "external_shape"},
			},
		},
		Response: &module.Schema{Type: "object"},
	}
}
