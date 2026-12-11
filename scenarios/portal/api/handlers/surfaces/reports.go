package surfaces

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/module"
	nhwire "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"
	nhRPC "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications/notifications_v1connect"
	appwire "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/appreports"
	appRPC "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/appreports/appreportsv1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
	"portal/internal/appreports"
	"portal/internal/chat"
	"portal/internal/chatauth"
	"portal/internal/surfaces"
)

var ApplicationReportEndpoints = []module.EndpointDescriptor{
	{ID: "application_report_submit", Path: appRPC.ApplicationReportServiceSubmitProcedure, Method: "POST", Summary: "Submit an app report", Description: "Store an owner-scoped report and deliver it to Notification Hub with an idempotency key.", Category: "surfaces"},
	{ID: "application_report_get", Path: appRPC.ApplicationReportServiceGetProcedure, Method: "POST", Summary: "Read an app report receipt", Description: "Read a caller-owned durable report receipt.", Category: "surfaces"},
	{ID: "application_report_reconcile", Path: appRPC.ApplicationReportServiceReconcileProcedure, Method: "POST", Summary: "Reconcile an app report", Description: "Retry an uncertain Notification Hub submission with the same idempotency key.", Category: "surfaces"},
	{ID: "application_report_screenshot", Path: "/api/v1/application-reports/{report_id}/screenshot", Method: "GET", Summary: "Read a report screenshot", Description: "Read a stored PNG using its random, scoped capability URL.", Category: "surfaces", RESTException: &module.RESTException{Reason: module.RESTReasonThirdPartyShape, Note: "Browser-native PNG screenshot is consumed directly from the Notification Hub report link."}},
	{ID: "application_fix_prepare", Path: "/api/v1/application-fixes/prepare", Method: "POST", Summary: "Prepare a fix intent", Description: "Sanitize diagnostics and compute the immutable intent digest without creating an owner item.", Category: "surfaces"},
	{ID: "application_fix_submit", Path: "/api/v1/application-fixes", Method: "POST", Summary: "Submit an owner-authorized Swarm fix", Description: "Forward a caller-authenticated fix and bounded owner diagnostics to Swarm Manager; the Swarm owner enforces its human write capability.", Category: "surfaces"},
}

type appReportHandler struct{ service *appreports.Service }

func ApplicationReportsModule(repository appreports.Repository, catalog *surfaces.Applications) module.Module {
	service := appreports.NewService(appreports.Config{
		Repository:    repository,
		Notifications: notificationHubSender{resolve: discovery.ResolveScenarioURLDefault},
		ResolveOwnerURL: func(ctx context.Context, scenario, variant string) (string, error) {
			_, address, _, err := catalog.ResolveInstance(ctx, scenario, discovery.ExternalHostFromContext(ctx), variant)
			return address, err
		},
		BuildScreenshotURL: func(ctx context.Context, id, capability string) (string, error) {
			port, err := discovery.ResolveScenarioPort(ctx, "portal", "API_PORT")
			if err != nil {
				return "", err
			}
			return discovery.BrowserURLForHost(discovery.ExternalHostFromContext(ctx), "portal", port) + "/api/v1/application-reports/" + id + "/screenshot?cap=" + capability, nil
		},
	})
	fixes := &appreports.SwarmFixService{
		ResolveSwarmURL: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "swarm-manager")
		},
		ResolveOwnerURL: func(ctx context.Context, scenario, variant string) (string, error) {
			_, address, _, err := catalog.ResolveInstance(ctx, scenario, discovery.ExternalHostFromContext(ctx), variant)
			return address, err
		},
	}
	fixHandler := &swarmFixHandler{}
	return applicationReportsModule(service, fixes, authn.NewScenarioAuthenticatorProvider(authn.JWTConfig{Audience: strings.TrimSpace(os.Getenv("VROOLI_AUTH_SCENARIO_AUDIENCE"))}), fixHandler)
}

func applicationReportsModule(service *appreports.Service, fixes *appreports.SwarmFixService, verifier authn.TokenVerifier, fixHandler *swarmFixHandler) module.Module {
	fixHandler.service, fixHandler.verifier = fixes, verifier
	path, handler := appRPC.NewApplicationReportServiceHandler(&appReportHandler{service: service}, connect.WithReadMaxBytes(1<<20), connect.WithInterceptors(chatauth.FromEnvironment(nil)))
	return module.Module{Name: "application-reports", Endpoints: ApplicationReportEndpoints, Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: discovery.ExternalHostMiddleware(handler)})
		r.HandleFunc("/api/v1/application-reports/{report_id}/screenshot", func(w http.ResponseWriter, req *http.Request) {
			data, err := service.Screenshot(req.Context(), mux.Vars(req)["report_id"], req.URL.Query().Get("cap"))
			if err != nil {
				http.NotFound(w, req)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = w.Write(data)
		}).Methods(http.MethodGet)
		r.Handle("/api/v1/application-fixes", discovery.ExternalHostMiddleware(http.HandlerFunc(fixHandler.Submit))).Methods(http.MethodPost)
		r.Handle("/api/v1/application-fixes/prepare", discovery.ExternalHostMiddleware(http.HandlerFunc(fixHandler.Prepare))).Methods(http.MethodPost)
	}}
}

type swarmFixHandler struct {
	service  *appreports.SwarmFixService
	verifier authn.TokenVerifier
}

func (h *swarmFixHandler) Submit(w http.ResponseWriter, req *http.Request) {
	input, token, ok := h.decodeAuthenticated(w, req)
	if !ok {
		return
	}
	receipt, err := h.service.Submit(req.Context(), token, input)
	if err != nil {
		status, message := http.StatusServiceUnavailable, "Swarm fix report outcome unavailable"
		switch {
		case errors.Is(err, appreports.ErrInvalidFix):
			status, message = http.StatusBadRequest, "invalid fix report"
		case errors.Is(err, appreports.ErrFixUnauthorized):
			status, message = http.StatusUnauthorized, "Swarm Manager rejected the caller identity"
		case errors.Is(err, appreports.ErrFixForbidden):
			status, message = http.StatusForbidden, "Swarm Manager requires the swarm-manager:write capability"
		case errors.Is(err, appreports.ErrFixConflict):
			status, message = http.StatusConflict, "fix report identity conflicts with another backlog item"
		}
		http.Error(w, message, status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(receipt)
}

func (h *swarmFixHandler) Prepare(w http.ResponseWriter, req *http.Request) {
	input, token, ok := h.decodeAuthenticated(w, req)
	if !ok {
		return
	}
	digest, err := h.service.Prepare(req.Context(), token, input)
	if err != nil {
		status := http.StatusBadRequest
		if !errors.Is(err, appreports.ErrInvalidFix) {
			status = http.StatusServiceUnavailable
		}
		http.Error(w, "fix intent unavailable", status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]string{"intent_digest": digest})
}

func (h *swarmFixHandler) decodeAuthenticated(w http.ResponseWriter, req *http.Request) (appreports.FixSubmission, string, bool) {
	values := req.Header.Values("Authorization")
	if len(values) != 1 {
		http.Error(w, "Portal account authentication required", http.StatusUnauthorized)
		return appreports.FixSubmission{}, "", false
	}
	token, ok := strings.CutPrefix(values[0], "Bearer ")
	if !ok || token == "" || len(token) > 16384 || strings.ContainsAny(token, " \t\r\n") || h.verifier == nil {
		http.Error(w, "Portal account authentication required", http.StatusUnauthorized)
		return appreports.FixSubmission{}, "", false
	}
	principal, err := h.verifier.Verify(req.Context(), token)
	if err != nil || !principal.Verified || principal.Kind != identity.ActorHuman || strings.TrimSpace(principal.Subject) == "" || !principal.ExpiresAt.After(time.Now()) {
		http.Error(w, "Portal account authentication required", http.StatusUnauthorized)
		return appreports.FixSubmission{}, "", false
	}
	if req.ContentLength > 1<<20 {
		http.Error(w, "invalid fix report", http.StatusBadRequest)
		return appreports.FixSubmission{}, "", false
	}
	var input appreports.FixSubmission
	decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "invalid fix report", http.StatusBadRequest)
		return appreports.FixSubmission{}, "", false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		http.Error(w, "invalid fix report", http.StatusBadRequest)
		return appreports.FixSubmission{}, "", false
	}
	return input, token, true
}

func (h *appReportHandler) Submit(ctx context.Context, req *connect.Request[appwire.SubmitRequest]) (*connect.Response[appwire.ReportReceipt], error) {
	owner := chat.RequestOwner(ctx)
	if owner == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("account authentication required"))
	}
	in := req.Msg
	logs := make([]appreports.LogEntry, 0, len(in.GetLogs()))
	for _, item := range in.GetLogs() {
		if item != nil {
			logs = append(logs, appreports.LogEntry{Level: item.GetLevel(), Message: item.GetMessage(), Timestamp: item.GetTimestamp()})
		}
	}
	inspect := appreports.InspectElement{}
	if item := in.GetSelectedElement(); item != nil {
		inspect = appreports.InspectElement{Selector: item.GetSelector(), Tag: item.GetTag(), Text: item.GetText(), Width: item.GetWidth(), Height: item.GetHeight(), FontFamily: item.GetFontFamily(), FontSize: item.GetFontSize(), FontWeight: item.GetFontWeight(), Color: item.GetColor(), BackgroundColor: item.GetBackgroundColor()}
	}
	record, err := h.service.Submit(ctx, appreports.Submission{ID: in.GetReportId(), Owner: owner, Scenario: in.GetScenario(), OwnerURL: in.GetOwnerUrl(), Variant: in.GetInstanceVariant(), Severity: in.GetSeverity(), Title: in.GetTitle(), Description: in.GetDescription(), ScreenshotPNG: in.GetScreenshotPng(), Logs: logs, Inspect: inspect})
	return reportResponse(record, err)
}

func (h *appReportHandler) Get(ctx context.Context, req *connect.Request[appwire.GetRequest]) (*connect.Response[appwire.ReportReceipt], error) {
	if reportOwner(ctx) == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("account authentication required"))
	}
	return reportResponse(h.service.Get(ctx, reportOwner(ctx), req.Msg.GetReportId()))
}

func (h *appReportHandler) Reconcile(ctx context.Context, req *connect.Request[appwire.ReconcileRequest]) (*connect.Response[appwire.ReportReceipt], error) {
	if reportOwner(ctx) == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("account authentication required"))
	}
	return reportResponse(h.service.Reconcile(ctx, reportOwner(ctx), req.Msg.GetReportId()))
}

func reportOwner(ctx context.Context) string {
	return chat.RequestOwner(ctx)
}
func reportResponse(record appreports.Record, err error) (*connect.Response[appwire.ReportReceipt], error) {
	if err != nil {
		if errors.Is(err, appreports.ErrInvalidReport) {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid app report"))
		}
		if errors.Is(err, appreports.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, errors.New("report not found"))
		}
		if errors.Is(err, appreports.ErrConflict) {
			return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("report id conflicts with existing content"))
		}
		if errors.Is(err, appreports.ErrClosed) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("report request was closed during recovery"))
		}
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("report status unavailable"))
	}
	return connect.NewResponse(&appwire.ReportReceipt{ReportId: record.ID, NotificationId: record.NotificationID, Status: record.Status, Scenario: record.Scenario, InstanceVariant: record.Variant, ScreenshotUrl: record.ScreenshotURL, ObservedAt: timestamppb.New(record.UpdatedAt)}), nil
}

type notificationHubSender struct {
	resolve func(context.Context, string) (string, error)
}

func (s notificationHubSender) Send(ctx context.Context, title, body, urgency, sensitivity, key, contextURL string) (appreports.Notification, error) {
	base, err := s.resolve(ctx, "notification-hub")
	if err != nil {
		return appreports.Notification{}, err
	}
	client := nhRPC.NewNotificationsServiceClient(&http.Client{Timeout: 8 * time.Second}, strings.TrimRight(base, "/"))
	response, err := client.Send(ctx, connect.NewRequest(&nhwire.SendRequest{Title: title, Body: body, Urgency: urgency, SensitivityLabel: sensitivity, IdempotencyKey: key, ContextUrl: contextURL}))
	if err != nil || response == nil || response.Msg == nil || response.Msg.Notification == nil {
		return appreports.Notification{}, errors.New("notification hub outcome uncertain")
	}
	return appreports.Notification{ID: response.Msg.Notification.GetId()}, nil
}

func ApplicationReportsSchema() string { return appreports.Schema() }
