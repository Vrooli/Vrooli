package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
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
	MailBindingID          string                        `json:"mail_binding_id,omitempty"`
}

type durableState struct {
	Connections      map[string]ConnectionRecord    `json:"connections"`
	Requests         map[string]string              `json:"requests"`
	GoogleCandidates map[string]googleCandidate     `json:"google_candidates,omitempty"`
	GoogleProfiles   map[string]googleProfileRecord `json:"google_profiles,omitempty"`
}

type Store struct {
	mu   sync.Mutex
	path string
	data durableState
}

func NewStore(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("connection state path is required")
	}
	s := &Store{path: path, data: durableState{Connections: map[string]ConnectionRecord{}, Requests: map[string]string{}}}
	contents, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read connection state: %w", err)
	}
	if err := json.Unmarshal(contents, &s.data); err != nil {
		return nil, fmt.Errorf("decode connection state: %w", err)
	}
	if s.data.Connections == nil {
		s.data.Connections = map[string]ConnectionRecord{}
	}
	if s.data.Requests == nil {
		s.data.Requests = map[string]string{}
	}
	if s.data.GoogleCandidates == nil {
		s.data.GoogleCandidates = map[string]googleCandidate{}
	}
	if s.data.GoogleProfiles == nil {
		s.data.GoogleProfiles = map[string]googleProfileRecord{}
	}
	// Older pilot records used caller-supplied owner headers and globally
	// addressed credential identities. Their owner attribution is not trusted
	// after the authentication boundary changes, so quarantine them instead of
	// silently assigning the old secret to a verified account.
	normalized := make(map[string]ConnectionRecord, len(s.data.Connections))
	legacyOwnershipFound := false
	for key, record := range s.data.Connections {
		if strings.TrimSpace(record.ID) == "" {
			record.ID = key
		}
		validCredentialRef := record.CredentialAuthorityRef == authorityRef(record.Owner, record.ID) || (record.ConnectorID == "gmail" && validAttemptID(record.GoogleCandidateID) && record.ID == googleConnectionID(record.GoogleCandidateID) && record.CredentialAuthorityRef == googleCandidateCredential(record.Owner, record.GoogleCandidateID))
		if record.Owner == "" || !validCredentialRef {
			legacyOwnershipFound = true
			record.Owner = ""
			record.Status = commonv1.ConnectionStatus_CONNECTION_STATUS_DISCONNECTED
			record.ReasonCode = "legacy_unverified_owner"
			record.NextAction = "Reconnect this account under verified sign-in"
		}
		normalized[connectionStoreKey(record.Owner, record.ID)] = record
	}
	s.data.Connections = normalized
	if legacyOwnershipFound {
		// Idempotency keys from the pilot were partitioned by an unverified
		// caller string. They cannot be safely rebound to verified principals.
		s.data.Requests = map[string]string{}
	}
	return s, nil
}

func (s *Store) snapshot() durableState {
	return durableState{Connections: s.data.Connections, Requests: s.data.Requests, GoogleCandidates: s.data.GoogleCandidates, GoogleProfiles: s.data.GoogleProfiles}
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("create connection state directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".connections-*.tmp")
	if err != nil {
		return fmt.Errorf("create connection state temporary file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("protect connection state temporary file: %w", err)
	}
	encoded, err := json.MarshalIndent(s.snapshot(), "", "  ")
	if err != nil {
		tmp.Close()
		return fmt.Errorf("encode connection state: %w", err)
	}
	if _, err := tmp.Write(append(encoded, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("write connection state: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync connection state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close connection state: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("commit connection state: %w", err)
	}
	return nil
}

type Hub struct {
	commonv1connect.UnimplementedConnectionServiceHandler
	providerChecks checkSlots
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
		LastVerifiedAt: record.LastVerifiedAt, Freshness: freshness(record.LastVerifiedAt, h.now()),
		ReasonCode: record.ReasonCode, NextAction: record.NextAction, SupportedActions: actions,
		CredentialAuthorityRef: record.CredentialAuthorityRef,
	}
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
func (h *Hub) persistLocked(record ConnectionRecord, remove bool, key, receipt string) error {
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
	if err := h.store.saveLocked(); err != nil {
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
func (h *Hub) stageKeyChangeLocked(record ConnectionRecord, operation string) error {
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
	return h.persistLocked(record, false, "", "")
}

func removalPending(record ConnectionRecord) bool {
	return record.ReasonCode == "revoke_pending" || record.ReasonCode == "delete_pending"
}

func (h *Hub) CreateConnection(ctx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	identity, err := h.identity(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err)
	}
	spec, ok := keycatalog.Lookup(strings.TrimSpace(req.Msg.GetConnectorId()))
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unsupported connector"))
	}
	if strings.TrimSpace(req.Msg.GetCredentialValue()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("write-only credential value is required"))
	}
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	key := retryKey(identity, "create", req.Msg)
	if response, err := h.replayLocked(req.Msg, identity, key); response != nil || err != nil {
		return response, err
	}
	id := strings.TrimSpace(req.Msg.GetConnectionId())
	if id == "" {
		id = fmt.Sprintf("%s-%d", spec.ID, h.now().UnixNano())
	}
	storeKey := connectionStoreKey(identity, id)
	if _, exists := h.store.data.Connections[storeKey]; exists {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("connection id already exists"))
	}
	ref := authorityRef(identity, id)
	record := ConnectionRecord{
		ID: id, Owner: identity, ConnectorID: spec.ID,
		DisplayName:  strings.TrimSpace(req.Msg.GetDisplayName()),
		AccountLabel: spec.Name, AccountIdentity: identity,
		Status:         commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED,
		Scopes:         []*commonv1.ConnectionScope{{Name: spec.Scope, Purpose: spec.Purpose, Granted: true}},
		Bindings:       []*commonv1.ConnectionBinding{},
		LastVerifiedAt: h.now().UTC().Format(time.RFC3339),
		NextAction:     "Check stored key", CredentialAuthorityRef: ref,
	}
	if record.DisplayName == "" {
		record.DisplayName = spec.Name + " connection"
	}
	if err := h.stageKeyChangeLocked(record, "provision"); err != nil {
		return nil, err
	}
	if err := h.credentials.Provision(ctx, CredentialProvisionRequest{Identity: ref, Field: credentialField, Value: req.Msg.GetCredentialValue()}); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("credential authority unavailable"))
	}
	if err := h.persistLocked(record, false, key, record.ID); err != nil {
		return nil, err
	}
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: h.toProto(record), RequestId: requestID(req.Msg)}), nil
}

func (h *Hub) ProbeConnection(ctx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	return h.checkConnection(ctx, req)
}

func (h *Hub) RefreshConnection(ctx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	return h.checkConnection(ctx, req)
}

func (h *Hub) RotateConnection(ctx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	identity, err := h.identity(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err)
	}
	secret := strings.TrimSpace(req.Msg.GetCredentialValue())
	if secret == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("write-only credential value is required"))
	}
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	key := retryKey(identity, "rotate", req.Msg)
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
	if err := h.stageKeyChangeLocked(record, "rotate"); err != nil {
		return nil, err
	}
	if err := h.credentials.Provision(ctx, CredentialProvisionRequest{Identity: record.CredentialAuthorityRef, Field: credentialField, Value: secret}); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("credential authority unavailable"))
	}
	record.Status = commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED
	record.ReasonCode = ""
	record.ProviderCheck = nil
	record.CredentialVersion = ""
	record.NextAction = "Check stored key"
	record.LastVerifiedAt = h.now().UTC().Format(time.RFC3339)
	if err := h.persistLocked(record, false, key, record.ID); err != nil {
		return nil, err
	}
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: h.toProto(record), RequestId: requestID(req.Msg)}), nil
}

func (h *Hub) checkConnection(ctx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	identity, err := h.identity(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err)
	}
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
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
	if record.Status == commonv1.ConnectionStatus_CONNECTION_STATUS_REVOKED || removalPending(record) {
		return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: h.toProto(record), RequestId: requestID(req.Msg)}), nil
	}
	status, statusErr := h.credentials.Status(ctx, record.CredentialAuthorityRef, credentialField)
	if statusErr != nil || status.ProviderState != "available" || !status.Configured || status.Version != record.CredentialVersion {
		record.ProviderCheck = nil
		record.CredentialVersion = ""
	}
	if statusErr != nil || status.ProviderState != "available" {
		record.Status = commonv1.ConnectionStatus_CONNECTION_STATUS_PROVIDER_UNAVAILABLE
		record.ReasonCode = "credential_authority_unavailable"
		record.NextAction = "Retry connection check"
	} else if !status.Configured {
		record.Status = commonv1.ConnectionStatus_CONNECTION_STATUS_DISCONNECTED
		record.ReasonCode = "credential_missing"
		record.NextAction = "Reconnect"
	} else {
		record.Status = commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED
		record.ReasonCode = ""
		record.NextAction = "Check stored key"
		record.LastVerifiedAt = h.now().UTC().Format(time.RFC3339)
	}
	if err := h.persistLocked(record, false, "", ""); err != nil {
		return nil, err
	}
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: h.toProto(record), RequestId: requestID(req.Msg)}), nil
}

func (h *Hub) BindConnection(ctx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	return h.bind(ctx, req, true)
}

func (h *Hub) UnbindConnection(ctx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	return h.bind(ctx, req, false)
}

func (h *Hub) bind(reqCtx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest], add bool) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	identity, err := h.identity(reqCtx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err)
	}
	slug := strings.Trim(strings.TrimSpace(req.Msg.GetBindingScenarioSlug()), "/")
	if slug == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("binding scenario slug is required"))
	}
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	record, err := h.authorizedRecord(identity, req.Msg.GetConnectionId())
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if err := checkConnector(req.Msg, record); err != nil {
		return nil, err
	}
	if !connector(record.ConnectorID) && record.ConnectorID != "gmail" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("connector operation not yet supported"))
	}
	requestKey, fingerprint := "", ""
	if record.ConnectorID == "gmail" {
		owner, ownerErr := googleProfileOwner(reqCtx)
		if ownerErr != nil || owner != identity {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("verified owner required"))
		}
		if slug != "vrooli-mail" || strings.TrimSpace(req.Msg.GetBindingContext()) != "mailbox" || requestID(req.Msg) == "" || len(requestID(req.Msg)) > 128 || req.Msg.GetCredentialValue() != "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("Gmail binding requires the Mail mailbox target and request id"))
		}
		operation := "unbind"
		if add {
			operation = "bind"
		}
		keyBytes, _ := json.Marshal([]string{identity, requestID(req.Msg)})
		terms, _ := json.Marshal(struct {
			ConnectionID, Operation, Slug, Context string
			Scopes                                 []string
		}{record.ID, operation, slug, "mailbox", req.Msg.GetRequiredScopes()})
		requestKey = "gmail-binding:" + scopedDigest(string(keyBytes))
		fingerprint = scopedDigest(string(terms))
		if prior, exists := h.store.data.Requests[requestKey]; exists {
			if prior != fingerprint {
				return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("binding request id reused with different terms"))
			}
			return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: h.toProto(record), RequestId: requestID(req.Msg)}), nil
		}
		if add {
			// Multiple unbound connections can represent fresh consent for the
			// same account. Only one may be attached to Mail at a time.
			for _, other := range h.store.data.Connections {
				if other.ID != record.ID && other.Owner == identity && other.ConnectorID == "gmail" && other.AccountIdentity == record.AccountIdentity && len(other.Bindings) != 0 {
					return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("another connection for this Gmail account is bound"))
				}
			}
			if record.Status == commonv1.ConnectionStatus_CONNECTION_STATUS_REVOKED {
				return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: h.toProto(record), RequestId: requestID(req.Msg)}), nil
			}
			status, statusErr := h.credentials.Status(reqCtx, record.CredentialAuthorityRef, googleRefreshField)
			if statusErr != nil || !status.Configured || status.ProviderState != "available" || status.Version == "" || status.Version != record.CredentialVersion || record.Status != commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED {
				return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("Gmail credential unavailable or changed"))
			}
			if !hasGrantedScope(record, gmailReadScope) {
				return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("Gmail read scope required"))
			}
		}
	} else {
		operation := "unbind"
		if add {
			operation = "bind"
		}
		requestKey = retryKey(identity, operation, req.Msg)
		fingerprint = record.ID
		if response, err := h.replayLocked(req.Msg, identity, requestKey); response != nil || err != nil {
			return response, err
		}
		if add && record.Status != commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("reconnect before binding"))
		}
	}
	if add {
		granted := make(map[string]bool, len(record.Scopes))
		for _, scope := range record.Scopes {
			if scope.GetGranted() {
				granted[scope.GetName()] = true
			}
		}
		for _, required := range req.Msg.GetRequiredScopes() {
			if !granted[strings.TrimSpace(required)] {
				return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("connection lacks required scope"))
			}
		}
	}
	binding := &commonv1.ConnectionBinding{ScenarioSlug: slug, ScenarioName: slug, Context: strings.TrimSpace(req.Msg.GetBindingContext())}
	found := false
	filtered := make([]*commonv1.ConnectionBinding, 0, len(record.Bindings)+1)
	for _, existing := range record.Bindings {
		if existing.GetScenarioSlug() == slug && existing.GetContext() == binding.GetContext() {
			found = true
			if add {
				filtered = append(filtered, existing)
			}
			continue
		}
		filtered = append(filtered, existing)
	}
	if add && !found {
		filtered = append(filtered, binding)
	}

	record.Bindings = filtered
	if record.ConnectorID == "gmail" {
		if add && !found {
			var value [32]byte
			if _, err := rand.Read(value[:]); err != nil {
				return nil, connect.NewError(connect.CodeInternal, errors.New("binding identity unavailable"))
			}
			record.MailBindingID = "mb-" + base64.RawURLEncoding.EncodeToString(value[:])
		} else if add && record.MailBindingID == "" {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("binding identity requires recovery"))
		} else if !add {
			record.MailBindingID = ""
		}
		record.ReasonCode = "mailbox_sync_unavailable"
		record.NextAction = "Mailbox synchronization is not yet available"
		if !add {
			record.NextAction = "Bind to Vrooli Mail"
		}
	}
	if err := h.persistLocked(record, false, requestKey, fingerprint); err != nil {
		return nil, err
	}
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: h.toProto(record), RequestId: requestID(req.Msg)}), nil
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
	if err := h.stageKeyChangeLocked(record, "revoke"); err != nil {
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
	if err := h.persistLocked(record, false, key, record.ID); err != nil {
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
	if err := h.stageKeyChangeLocked(record, "delete"); err != nil {
		return nil, err
	}
	if err := h.credentials.Delete(ctx, record.CredentialAuthorityRef, credentialField); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("credential authority unavailable"))
	}
	if err := h.persistLocked(record, true, key, record.ID); err != nil {
		return nil, err
	}
	return mutationResponse(record, requestID(req.Msg)), nil
}
