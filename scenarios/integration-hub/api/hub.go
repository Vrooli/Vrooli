package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/keycatalog"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	commonv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
)

const (
	openRouterConnector = "openrouter"

	credentialField = "api-key"
)

var (
	errUnauthenticated = errors.New("authenticated identity is required")
	errNotFound        = errors.New("connection not found")
)

// CredentialStore is the narrow secret-authority seam. The hub can test its
// lifecycle without importing or persisting provider values. The Hub is a
// control-plane-adjacent owner and production wiring uses the direct
// credential-authority-go boundary; scenario consumers use credentialclient-go.
type CredentialStore interface {
	Provision(context.Context, CredentialProvisionRequest) error
	Status(context.Context, string, string) (CredentialStatus, error)
	Delete(context.Context, string, string) error
}

type CredentialProvisionRequest struct {
	Identity string
	Field    string
	Value    string
}

type CredentialStatus struct {
	Configured    bool   `json:"configured"`
	ProviderState string `json:"provider_state"`
	Version       string `json:"version,omitempty"`
}

// ConnectionRecord is the durable metadata projection. Secret values are
// deliberately absent; CredentialAuthorityRef is only an opaque address.
type ConnectionRecord struct {
	ProviderCheck          *providerCheck                `json:"provider_check,omitempty"`
	ID                     string                        `json:"id"`
	Owner                  string                        `json:"owner"`
	ConnectorID            string                        `json:"connector_id"`
	DisplayName            string                        `json:"display_name"`
	AccountLabel           string                        `json:"account_label"`
	AccountIdentity        string                        `json:"account_identity"`
	Status                 commonv1.ConnectionStatus     `json:"status"`
	Scopes                 []*commonv1.ConnectionScope   `json:"scopes"`
	Bindings               []*commonv1.ConnectionBinding `json:"bindings"`
	LastVerifiedAt         string                        `json:"last_verified_at,omitempty"`
	ReasonCode             string                        `json:"reason_code,omitempty"`
	NextAction             string                        `json:"next_action,omitempty"`
	CredentialAuthorityRef string                        `json:"credential_authority_ref"`
	CredentialVersion      string                        `json:"credential_version,omitempty"`
	GoogleCandidateID      string                        `json:"google_candidate_id,omitempty"`
	GoogleProfileID        string                        `json:"google_profile_id,omitempty"`
	BrowserGrantID         string                        `json:"browser_grant_id,omitempty"`
	MailBindingID          string                        `json:"mail_binding_id,omitempty"`
}

type Hub struct {
	commonv1connect.UnimplementedConnectionServiceHandler
	providerChecks checkSlots
	scrapeChecks   checkSlots
	store          *Store
	credentials    CredentialStore
	now            func() time.Time
}

func NewHub(store *Store, credentials CredentialStore) *Hub {
	return &Hub{store: store, credentials: credentials, now: time.Now}
}

func (h *Hub) identity(ctx context.Context) (string, error) {
	principal, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !principal.IsHuman() || strings.TrimSpace(principal.Subject) == "" {
		return "", errUnauthenticated
	}
	if canonical := strings.TrimSpace(principal.CanonicalSubject); canonical != "" {
		return canonical, nil
	}
	return principal.Subject, nil
}

// connectionReader permits a verified agent to inspect only its owner's
// connection metadata under the shared, revocable operation grant. Mutations
// continue to use identity and require an independent human.
func (h *Hub) connectionReader(ctx context.Context) (string, bool, error) {
	if owner, err := h.identity(ctx); err == nil {
		return owner, false, nil
	}
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || principal.Kind != identity.ActorAgent || !principal.IsVerified() || principal.Source != identity.SourceAgentProvenance || strings.TrimSpace(principal.OwnerSubject()) == "" {
		return "", false, errUnauthenticated
	}
	principal, grant, err := authn.AdmitOperation(ctx, "integration-hub:read", "integration.connection.read", "integration-hub:connections/self")
	if err != nil {
		return "", false, err
	}
	if grant == nil || strings.TrimSpace(grant.Approver) != principal.OwnerSubject() {
		return "", false, authn.ErrOperation
	}
	return principal.OwnerSubject(), true, nil
}

func connectionReadError(err error) error {
	if errors.Is(err, authn.ErrOperation) || errors.Is(err, authn.ErrCapability) {
		return connect.NewError(connect.CodePermissionDenied, err)
	}
	return connect.NewError(connect.CodeUnauthenticated, errUnauthenticated)
}

func accountIdentity(owner string) string { return owner }

func connector(id string) bool { _, ok := keycatalog.Lookup(id); return ok }

func scopedDigest(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:16])
}

func connectionStoreKey(owner, id string) string {
	return scopedDigest(owner + "\x00" + id)
}

func authorityRef(owner, id string) string {
	return "vrooli/integration-hub/owners/" + scopedDigest(owner) + "/connections/" + scopedDigest(id)
}

func (h *Hub) toProto(record ConnectionRecord) *commonv1.Connection {
	actions := []commonv1.ConnectionActionKind{
		commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_TEST,
		commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_REFRESH,
		commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_ROTATE,
		commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_BIND,
		commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_UNBIND,
		commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_REVOKE,
		commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_DELETE,
	}
	if record.Status == commonv1.ConnectionStatus_CONNECTION_STATUS_REVOKED || record.Status == commonv1.ConnectionStatus_CONNECTION_STATUS_DISCONNECTED {
		actions = []commonv1.ConnectionActionKind{
			commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_ROTATE,
			commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_UNBIND,
			commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_DELETE,
		}
		if record.Status == commonv1.ConnectionStatus_CONNECTION_STATUS_DISCONNECTED && !removalPending(record) {
			actions = append(actions, commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_TEST)
		}
	}
	spec, _ := keycatalog.Lookup(record.ConnectorID)
	connectorName := spec.Name
	if _, ok := keycatalog.CheckFor(record.ConnectorID); ok && record.Status == commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED {
		now := h.now()
		record.NextAction = providerGuidance(record.ProviderCheck, now)
		record.ReasonCode = "provider_" + observedProviderState(record.ProviderCheck, now)
	}
	if record.ConnectorID == "gmail" {
		connectorName = "Gmail"
		actions = []commonv1.ConnectionActionKind{commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_BIND, commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_UNBIND}
	}
	return &commonv1.Connection{
		Id: record.ID, ConnectorId: record.ConnectorID, ConnectorName: connectorName,
		DisplayName: record.DisplayName, AccountLabel: record.AccountLabel, AccountIdentity: accountIdentity(record.AccountIdentity),
		Status: record.Status, Scopes: record.Scopes, Bindings: record.Bindings,
		LastVerifiedAt: record.LastVerifiedAt, Freshness: connectionFreshness(record.ConnectorID, record.LastVerifiedAt, h.now()),
		ReasonCode: record.ReasonCode, NextAction: record.NextAction, SupportedActions: actions,
		CredentialAuthorityRef: record.CredentialAuthorityRef,
		ProviderCheckedAt:      providerCheckedAt(record.ProviderCheck),
	}
}

func providerCheckedAt(check *providerCheck) string {
	if check == nil || check.CheckedAt.IsZero() {
		return ""
	}
	return check.CheckedAt.UTC().Format(time.RFC3339)
}

func connectionFreshness(connectorID, verified string, now time.Time) string {
	if connectorID == "gmail" {
		return "not_applicable"
	}
	return freshness(verified, now)
}

func freshness(verified string, now time.Time) string {
	if verified == "" {
		return "never"
	}
	t, err := time.Parse(time.RFC3339, verified)
	if err != nil || t.After(now) || now.Sub(t) > 24*time.Hour {
		return "stale"
	}
	return "fresh"
}

func (h *Hub) authorizedRecord(identity, id string) (ConnectionRecord, error) {
	record, ok := h.store.data.Connections[connectionStoreKey(identity, id)]
	if !ok || record.Owner != identity {
		return ConnectionRecord{}, errNotFound
	}
	return record, nil
}

// A client that knows the expected connector can pin the operation to it.
// Check under the store lock so reusing a deleted ID cannot retarget a key.
func checkConnector(req *commonv1.ConnectionMutationRequest, record ConnectionRecord) error {
	if id := req.GetConnectorId(); id != "" && id != record.ConnectorID {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("connection belongs to a different connector"))
	}
	return nil
}

func requestID(req *commonv1.ConnectionMutationRequest) string {
	return strings.TrimSpace(req.GetRequestId())
}

// Scope retries to the operation and its non-secret target. Never hash or
// persist the credential itself. Probe and refresh always read current state.
func retryKey(identity, operation string, req *commonv1.ConnectionMutationRequest) string {
	if requestID(req) == "" {
		return ""
	}
	parts := []string{identity, operation, requestID(req), req.GetConnectionId(), req.GetConnectorId(), req.GetBindingScenarioSlug(), req.GetBindingContext()}
	encoded, _ := json.Marshal(append(parts, req.GetRequiredScopes()...))
	return "key/" + scopedDigest(string(encoded))
}

func (h *Hub) replayLocked(req *commonv1.ConnectionMutationRequest, identity, key string) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	if key == "" {
		return nil, nil
	}
	id, ok := h.store.data.Requests[key]
	if !ok {
		// Legacy receipts lack an operation. Do not silently replay a different action.
		if _, legacy := h.store.data.Requests[identity+":"+requestID(req)]; legacy {
			return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("legacy request ID, check connection state and use a new request ID"))
		}
		return nil, nil
	}
	record, err := h.authorizedRecord(identity, id)
	if err != nil {
		return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: &commonv1.Connection{Id: id}, RequestId: requestID(req)}), nil
	}
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: h.toProto(record), RequestId: requestID(req)}), nil
}

// Persist the receipt with the metadata. Failed writes must not leave a
// successful replay or a phantom connection visible in this process.
func (h *Hub) persistLocked(ctx context.Context, record ConnectionRecord, remove bool, key, receipt string) error {
	data := &h.store.data
	storeKey := connectionStoreKey(record.Owner, record.ID)
	previous, exists := data.Connections[storeKey]
	if remove {
		delete(data.Connections, storeKey)
	} else {
		data.Connections[storeKey] = record
	}
	if key != "" {
		data.Requests[key] = receipt
	}
	if err := h.store.saveLocked(ctx); err != nil {
		if exists {
			data.Connections[storeKey] = previous
		} else {
			delete(data.Connections, storeKey)
		}
		delete(data.Requests, key)
		return connect.NewError(connect.CodeInternal, errors.New("persist connection metadata"))
	}
	return nil
}

func mutationResponse(record ConnectionRecord, request string) *connect.Response[commonv1.ConnectionMutationResponse] {
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: &commonv1.Connection{Id: record.ID}, RequestId: request})
}

func (h *Hub) ListConnections(ctx context.Context, req *connect.Request[commonv1.ListConnectionsRequest]) (*connect.Response[commonv1.ListConnectionsResponse], error) {
	identity, agent, err := h.connectionReader(ctx)
	if err != nil {
		return nil, connectionReadError(err)
	}
	h.store.mu.Lock()
	response := &commonv1.ListConnectionsResponse{Connections: []*commonv1.Connection{}, GeneratedAt: h.now().UTC().Format(time.RFC3339)}
	for _, record := range h.store.data.Connections {
		if record.Owner == identity && (req.Msg.GetConnectorId() == "" || record.ConnectorID == req.Msg.GetConnectorId()) {
			item := h.toProto(record)
			if agent {
				item.CredentialAuthorityRef = ""
				item.SupportedActions = nil
			}
			response.Connections = append(response.Connections, item)
		}
	}
	h.store.mu.Unlock()
	if owner, isAgent, err := h.connectionReader(ctx); err != nil || owner != identity || isAgent != agent {
		return nil, connectionReadError(errUnauthenticated)
	}
	sort.Slice(response.Connections, func(i, j int) bool { return response.Connections[i].Id < response.Connections[j].Id })
	return connect.NewResponse(response), nil
}

func (h *Hub) GetConnection(ctx context.Context, req *connect.Request[commonv1.GetConnectionRequest]) (*connect.Response[commonv1.GetConnectionResponse], error) {
	identity, agent, err := h.connectionReader(ctx)
	if err != nil {
		return nil, connectionReadError(err)
	}
	h.store.mu.Lock()
	record, err := h.authorizedRecord(identity, req.Msg.GetConnectionId())
	var item *commonv1.Connection
	if err == nil {
		item = h.toProto(record)
		if agent {
			item.CredentialAuthorityRef = ""
			item.SupportedActions = nil
		}
	}
	h.store.mu.Unlock()
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if owner, isAgent, err := h.connectionReader(ctx); err != nil || owner != identity || isAgent != agent {
		return nil, connectionReadError(errUnauthenticated)
	}
	return connect.NewResponse(&commonv1.GetConnectionResponse{Connection: item}), nil
}

// Invalidate the previous health receipt durably before touching a separate
// credential store. A timeout may follow a successful write. Only persist the
// operation receipt after both writes succeed.
func (h *Hub) stageKeyChangeLocked(ctx context.Context, record ConnectionRecord, operation string) error {
	clearBrowserGrant(&record)
	record.Status = commonv1.ConnectionStatus_CONNECTION_STATUS_DISCONNECTED
	record.ProviderCheck = nil
	record.CredentialVersion = ""
	record.LastVerifiedAt = ""
	record.ReasonCode = operation + "_pending"
	record.NextAction = "Check storage or replace the key to reconnect"
	switch operation {
	case "revoke":
		record.NextAction = "Retry revocation to confirm key removal"
	case "delete":
		record.NextAction = "Retry deletion to confirm key removal"
	}
	return h.persistLocked(ctx, record, false, "", "")
}

func removalPending(record ConnectionRecord) bool {
	return record.ReasonCode == "revoke_pending" || record.ReasonCode == "delete_pending"
}

func (h *Hub) RevokeConnection(ctx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	identity, err := h.identity(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err)
	}
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	key := retryKey(identity, "revoke", req.Msg)
	if response, err := h.replayLocked(req.Msg, identity, key); response != nil || err != nil {
		return response, err
	}
	record, err := h.authorizedRecord(identity, req.Msg.GetConnectionId())
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if err := checkConnector(req.Msg, record); err != nil {
		return nil, err
	}
	if !connector(record.ConnectorID) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("connector operation not yet supported"))
	}
	if err := h.stageKeyChangeLocked(ctx, record, "revoke"); err != nil {
		return nil, err
	}
	if err := h.credentials.Delete(ctx, record.CredentialAuthorityRef, credentialField); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("credential authority unavailable"))
	}
	record.ProviderCheck = nil
	record.CredentialVersion = ""
	record.Status = commonv1.ConnectionStatus_CONNECTION_STATUS_REVOKED
	record.ReasonCode = "revoked_by_user"
	record.NextAction = "Reconnect or delete"
	if err := h.persistLocked(ctx, record, false, key, record.ID); err != nil {
		return nil, err
	}
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: h.toProto(record), RequestId: requestID(req.Msg)}), nil
}

func (h *Hub) DeleteConnection(ctx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	identity, err := h.identity(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err)
	}
	if response, handled, err := h.deleteGoogleConnection(ctx, identity, req.Msg); handled {
		return response, err
	}
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	return h.deleteConnectionLocked(ctx, identity, req)
}

func (h *Hub) deleteConnectionLocked(ctx context.Context, identity string, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	key := retryKey(identity, "delete", req.Msg)
	if response, err := h.replayLocked(req.Msg, identity, key); response != nil || err != nil {
		return response, err
	}
	record, err := h.authorizedRecord(identity, req.Msg.GetConnectionId())
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if err := checkConnector(req.Msg, record); err != nil {
		return nil, err
	}
	if !connector(record.ConnectorID) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("connector operation not yet supported"))
	}
	if err := h.stageKeyChangeLocked(ctx, record, "delete"); err != nil {
		return nil, err
	}
	if err := h.credentials.Delete(ctx, record.CredentialAuthorityRef, credentialField); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("credential authority unavailable"))
	}
	if err := h.persistLocked(ctx, record, true, key, record.ID); err != nil {
		return nil, err
	}
	return mutationResponse(record, requestID(req.Msg)), nil
}
