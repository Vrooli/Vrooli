package notifications

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"notification-hub/internal/hub"
	identity "notification-hub/internal/identity"
	"notification-hub/internal/module"
	"notification-hub/internal/permissionpolicy"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"
	connectv1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications/notifications_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/shared"
)

type handler struct {
	service     *hub.Service
	verifier    identity.Verifier
	permissions interface {
		IsAllowed(context.Context, string, string, string) (bool, error)
	}
	// services verifies the service-principal roles; Senders admits a notification
	// sender as its own scenario. A nil verifier turns its role off.
	services identity.ServiceVerifiers
}

func Module(service *hub.Service) module.Module {
	return ModuleWithVerifier(service, nil)
}

func ModuleWithVerifier(service *hub.Service, verifier identity.Verifier) module.Module {
	return ModuleWithIdentities(service, verifier, identity.ServiceVerifiers{})
}

// ModuleWithIdentities is ModuleWithVerifier plus the verifiers of the service
// roles (hubsender.NewVerifier admits a scenario sending as itself).
func ModuleWithIdentities(service *hub.Service, verifier identity.Verifier, services identity.ServiceVerifiers) module.Module {
	return ModuleWithPolicy(service, verifier, services, nil)
}

func ModuleWithPolicy(service *hub.Service, verifier identity.Verifier, services identity.ServiceVerifiers, policy interface {
	IsAllowed(context.Context, string, string, string) (bool, error)
}) module.Module {
	h := &handler{service: service, verifier: verifier, services: services, permissions: policy}
	return module.Module{Name: "notifications", Mount: func(r *mux.Router) {
		path, svc := connectv1.NewNotificationsServiceHandler(h)
		r.PathPrefix(path).Handler(svc)
		r.HandleFunc("/api/v1/notifications/{id}/attempts", h.readAttempts).Methods(http.MethodGet)
	}, Endpoints: Endpoints}
}

func (h *handler) readPermission(ctx context.Context, headers http.Header, peerAddr string) error {
	if h.permissions == nil {
		return nil
	}
	audience, err := identity.ReaderForPeer(ctx, headers, h.verifier, h.services, peerAddr)
	if err != nil {
		return connect.NewError(connect.CodeUnauthenticated, errors.New("verified owner or agent identity, or a direct loopback request, is required to read notifications"))
	}
	actor := ""
	switch {
	case audience.Owner:
		subject, subjectErr := identity.ReadSubject(ctx, headers, h.verifier)
		recipient := strings.TrimSpace(h.service.ResolveRecipient(ctx))
		if subjectErr != nil || recipient == "" || subject != recipient {
			return connect.NewError(connect.CodePermissionDenied, errors.New("notification identity is not the configured recipient"))
		}
		actor = permissionpolicy.OwnerActor
	case strings.HasPrefix(audience.CreatedBy, "run:"):
		actor = permissionpolicy.AgentActor
	case audience.All:
		actor = permissionpolicy.AgentActor
	default:
		return connect.NewError(connect.CodePermissionDenied, errors.New("notification reads are limited to the configured owner and verified agent runs"))
	}
	allowed, err := h.permissions.IsAllowed(ctx, actor, "notifications", "read")
	if err != nil {
		failure := connect.NewError(connect.CodeUnavailable, errors.New("Notification Hub permission policy is unavailable; no notification data was returned"))
		failure.Meta().Set("Hub-Permission-Error-Reason", "policy_unavailable")
		return failure
	}
	if !allowed {
		denied := connect.NewError(connect.CodePermissionDenied, errors.New("notification reads are disabled by the active permission policy"))
		denied.Meta().Set("Hub-Permission-Error-Reason", "permission_disabled")
		denied.Meta().Set("Hub-Permission-Resource", "notifications")
		denied.Meta().Set("Hub-Permission-Action", "read")
		return denied
	}
	return nil
}

type attemptsReadResponse struct {
	Attempts  []hub.RecipientDeliveryAttempt `json:"attempts"`
	Truncated bool                           `json:"truncated"`
}

func (h *handler) readAttempts(w http.ResponseWriter, r *http.Request) {
	if err := h.readPermission(r.Context(), r.Header, r.RemoteAddr); err != nil {
		status := http.StatusInternalServerError
		switch connect.CodeOf(err) {
		case connect.CodeUnauthenticated:
			status = http.StatusUnauthorized
		case connect.CodePermissionDenied:
			status = http.StatusForbidden
		case connect.CodeUnavailable:
			status = http.StatusServiceUnavailable
		}
		http.Error(w, err.Error(), status)
		return
	}
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			http.Error(w, "invalid limit", http.StatusBadRequest)
			return
		}
		limit = parsed
	}
	items, truncated, err := h.service.ListDeliveryAttemptsForRecipient(r.Context(), mux.Vars(r)["id"], h.service.ResolveRecipient(r.Context()), limit)
	if errors.Is(err, hub.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "delivery attempts unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(attemptsReadResponse{Attempts: items, Truncated: truncated})
}

func (h *handler) Send(ctx context.Context, req *connect.Request[v1.SendRequest]) (*connect.Response[v1.SendResponse], error) {
	producer, err := h.producer(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	if req.Msg.GetSensitivityLabel() == "" || req.Msg.GetIdempotencyKey() == "" || req.Msg.GetBody() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("body, sensitivity_label, and idempotency_key are required"))
	}
	if strings.Contains(req.Msg.GetIdempotencyKey(), scopedKeySeparator) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a scoped notice key requires SendScoped"))
	}
	var scheduled time.Time
	if value := req.Msg.GetScheduledAt(); value != "" {
		scheduled, err = time.Parse(time.RFC3339, value)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("scheduled_at must be RFC3339"))
		}
	}
	if err := hub.ValidateContextURL(req.Msg.GetContextUrl()); err != nil {
		return nil, SendError(err)
	}
	n, err := h.service.SendFrom(ctx, producer.Key, hub.SendInput{RequestedBy: producer.Recipient, Title: req.Msg.GetTitle(), Body: req.Msg.GetBody(), Urgency: req.Msg.GetUrgency(), SensitivityLabel: req.Msg.GetSensitivityLabel(), IdempotencyKey: req.Msg.GetIdempotencyKey(), DedupeKey: req.Msg.GetDedupeKey(), ContextURL: strings.TrimSpace(req.Msg.GetContextUrl()), SourceScenario: producer.Source, ScheduledAt: scheduled, DigestWindow: time.Duration(req.Msg.GetDigestWindowSeconds()) * time.Second})
	if err != nil {
		return nil, SendError(err)
	}
	return connect.NewResponse(&v1.SendResponse{Notification: ToProto(n)}), nil
}

type relayPayload struct {
	Title            string `json:"title"`
	Body             string `json:"body"`
	Urgency          string `json:"urgency"`
	SensitivityLabel string `json:"sensitivity_label"`
	IdempotencyKey   string `json:"idempotency_key"`
	DedupeKey        string `json:"dedupe_key"`
	DedupeWindowSecs int64  `json:"dedupe_window_seconds"`
	ContextURL       string `json:"context_url"`
}

// Relay is the bridge-safe ingress. The payload is one base64 token so the
// typed bridge argv path never has to carry shell-significant notification
// content. The remote node authenticates the request and resolves its local
// recipient projection before accepting the durable notification.
func (h *handler) Relay(ctx context.Context, req *connect.Request[v1.RelayRequest]) (*connect.Response[v1.RelayResponse], error) {
	producer, err := h.producer(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	raw, err := base64.RawStdEncoding.DecodeString(req.Msg.GetPayloadBase64())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("payload_base64 is invalid"))
	}
	var payload relayPayload
	if err := json.Unmarshal(raw, &payload); err != nil || payload.Body == "" || payload.SensitivityLabel == "" || payload.IdempotencyKey == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("relay payload is invalid"))
	}
	if strings.Contains(payload.IdempotencyKey, scopedKeySeparator) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a scoped notice key requires SendScoped"))
	}
	if err := hub.ValidateContextURL(payload.ContextURL); err != nil {
		return nil, SendError(err)
	}
	n, err := h.service.SendFrom(ctx, producer.Key, hub.SendInput{RequestedBy: producer.Recipient, Title: payload.Title, Body: payload.Body, Urgency: payload.Urgency, SensitivityLabel: payload.SensitivityLabel, IdempotencyKey: payload.IdempotencyKey, DedupeKey: payload.DedupeKey, ContextURL: strings.TrimSpace(payload.ContextURL), SourceScenario: producer.Source, DedupeWindow: time.Duration(payload.DedupeWindowSecs) * time.Second})
	if err != nil {
		return nil, SendError(err)
	}
	return connect.NewResponse(&v1.RelayResponse{Notification: ToProto(n)}), nil
}

func (h *handler) producer(ctx context.Context, headers http.Header) (identity.Producer, error) {
	return identity.ResolveDirectProducer(ctx, headers, h.verifier, h.services, h.service.ResolveRecipient(ctx))
}

// SendError maps a rejected notification payload. Push budgets never reject
// accepted sends.
func SendError(err error) error {
	return connect.NewError(connect.CodeInvalidArgument, err)
}

func (h *handler) Get(ctx context.Context, req *connect.Request[v1.GetRequest]) (*connect.Response[v1.GetResponse], error) {
	if err := h.readPermission(ctx, req.Header(), req.Peer().Addr); err != nil {
		return nil, err
	}
	recipient := h.service.ResolveRecipient(ctx)
	n, receipts, err := h.service.GetForRecipient(ctx, req.Msg.GetId(), recipient)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	out := &v1.GetResponse{Notification: ToRecipientReadProto(n), NativeConsentReviewUrl: n.NativeConsentReviewURL()}
	for _, receipt := range receipts {
		out.Receipts = append(out.Receipts, ToRecipientReceiptProto(receipt))
	}
	return connect.NewResponse(out), nil
}

func (h *handler) List(ctx context.Context, req *connect.Request[v1.ListRequest]) (*connect.Response[v1.ListResponse], error) {
	if err := h.readPermission(ctx, req.Header(), req.Peer().Addr); err != nil {
		return nil, err
	}
	recipient := h.service.ResolveRecipient(ctx)
	items, err := h.service.ListForRecipient(ctx, recipient, int(req.Msg.GetLimit()))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := &v1.ListResponse{}
	for _, item := range items {
		out.Notifications = append(out.Notifications, ToRecipientReadProto(item))
	}
	return connect.NewResponse(out), nil
}

func ToProto(n hub.Notification) *shared.Notification {
	return &shared.Notification{Id: n.ID, RequestedBy: n.RequestedBy, Title: n.Title, Body: n.Body, Urgency: n.Urgency, SensitivityLabel: n.SensitivityLabel, IdempotencyKey: n.IdempotencyKey, DedupeKey: n.DedupeKey, State: StateProto(n.State), Reason: n.Reason, CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt, ContextUrl: n.ContextURL}
}

func ToRecipientReadProto(n hub.Notification) *shared.Notification {
	// State event reasons can contain raw adapter errors. Recipient reads have
	// localized state meanings for explanation, so do not expose that raw text.
	projection := ToProto(n)
	projection.Reason = ""
	return projection
}

func StateProto(state string) shared.NotificationState {
	switch state {
	case "pending":
		return shared.NotificationState_NOTIFICATION_STATE_PENDING
	case "held":
		return shared.NotificationState_NOTIFICATION_STATE_HELD
	case "routed":
		return shared.NotificationState_NOTIFICATION_STATE_ROUTED
	case "delivered":
		return shared.NotificationState_NOTIFICATION_STATE_DELIVERED
	case "failed":
		return shared.NotificationState_NOTIFICATION_STATE_FAILED
	case "unroutable":
		return shared.NotificationState_NOTIFICATION_STATE_UNROUTABLE
	case "suppressed":
		return shared.NotificationState_NOTIFICATION_STATE_SUPPRESSED
	default:
		return shared.NotificationState_NOTIFICATION_STATE_UNSPECIFIED
	}
}

func ToRecipientReceiptProto(r hub.Receipt) *shared.DeliveryReceipt {
	// Provider IDs may be web-push endpoint URLs and machine IDs reveal
	// recipient infrastructure. The configured-recipient projection exposes
	// neither identifier, regardless of request identity.
	return &shared.DeliveryReceipt{Id: r.ID, NotificationId: r.NotificationID, Channel: r.Channel, DeliveredAt: r.DeliveredAt}
}

var Endpoints = []module.EndpointDescriptor{{ID: "notifications_send", Path: connectv1.NotificationsServiceSendProcedure, Method: http.MethodPost, Summary: "Accept a notification and return its durable id", Category: "notifications"}, {ID: "notifications_send_scoped", Path: connectv1.NotificationsServiceSendScopedProcedure, Method: http.MethodPost, Summary: "Accept an expiring notification for the asserted recipient", Category: "notifications"}, {ID: "notifications_relay", Path: connectv1.NotificationsServiceRelayProcedure, Method: http.MethodPost, Summary: "Accept a bridge-safe base64 notification payload", Category: "notifications"}, {ID: "notifications_get", Path: connectv1.NotificationsServiceGetProcedure, Method: http.MethodPost, Summary: "Read notification state and receipts", Category: "notifications"}, {ID: "notifications_list", Path: connectv1.NotificationsServiceListProcedure, Method: http.MethodPost, Summary: "List the delivery timeline", Category: "notifications"}, {ID: "notifications_delivery_attempts", Path: "/api/v1/notifications/{id}/attempts", Method: http.MethodGet, Summary: "Read bounded recipient-scoped delivery attempts", Description: "Returns up to `limit` (1-100, default 100) delivery attempts of one notification for the configured recipient, plus truncated. Unknown or foreign notifications are 404.", Category: "notifications", RESTException: &module.RESTException{Reason: module.RESTReasonBrowserSurface, Note: "Browser UI JSON read of the delivery timeline with a bounded limit and plain 404/400/500 statuses; it has no generated Connect procedure or proto payload counterpart. The response is {attempts, truncated}; errors are plain-text HTTP statuses.", ProtoPayloads: &module.RESTProtoPayloads{Request: module.RESTPayload{Transport: "none", Conformance: "none"}, Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"}, Error: module.RESTPayload{Transport: "none", Conformance: "none"}}}}}
