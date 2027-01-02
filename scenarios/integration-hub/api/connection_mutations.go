package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/browserbase"
	"github.com/vrooli/cli-core/keycatalog"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func (h *Hub) CreateConnection(ctx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	identity, err := h.identity(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err)
	}
	spec, err := createConnector(req.Msg)
	if err != nil {
		return nil, err
	}
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	key := retryKey(identity, "create", req.Msg)
	if response, err := h.replayLocked(req.Msg, identity, key); response != nil || err != nil {
		return response, err
	}
	id := connectionID(req.Msg.GetConnectionId(), spec.ID, h.now())
	storeKey := connectionStoreKey(identity, id)
	if _, exists := h.store.data.Connections[storeKey]; exists {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("connection id already exists"))
	}
	record := newAPIKeyConnection(identity, id, spec, strings.TrimSpace(req.Msg.GetDisplayName()), h.now())
	if err := h.stageKeyChangeLocked(ctx, record, "provision"); err != nil {
		return nil, err
	}
	if err := h.credentials.Provision(ctx, CredentialProvisionRequest{Identity: record.CredentialAuthorityRef, Field: credentialField, Value: req.Msg.GetCredentialValue()}); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("credential authority unavailable"))
	}
	if err := h.persistLocked(ctx, record, false, key, record.ID); err != nil {
		return nil, err
	}
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: h.toProto(record), RequestId: requestID(req.Msg)}), nil
}

func createConnector(request *commonv1.ConnectionMutationRequest) (keycatalog.Connector, error) {
	spec, ok := keycatalog.Lookup(strings.TrimSpace(request.GetConnectorId()))
	if !ok {
		return keycatalog.Connector{}, connect.NewError(connect.CodeInvalidArgument, errors.New("unsupported connector"))
	}
	if spec.ID == "browserbase" && request.GetConnectionId() != "" && !(browserbase.Request{ConnectionID: request.GetConnectionId()}).Valid() {
		return keycatalog.Connector{}, connect.NewError(connect.CodeInvalidArgument, errors.New("a short Browserbase connection ID is required"))
	}
	if strings.TrimSpace(request.GetCredentialValue()) == "" {
		return keycatalog.Connector{}, connect.NewError(connect.CodeInvalidArgument, errors.New("write-only credential value is required"))
	}
	return spec, nil
}

func connectionID(requested, connectorID string, now time.Time) string {
	if id := strings.TrimSpace(requested); id != "" {
		return id
	}
	return fmt.Sprintf("%s-%d", connectorID, now.UnixNano())
}

func newAPIKeyConnection(owner, id string, spec keycatalog.Connector, displayName string, now time.Time) ConnectionRecord {
	if displayName == "" {
		displayName = spec.Name + " connection"
	}
	return ConnectionRecord{
		ID: id, Owner: owner, ConnectorID: spec.ID, DisplayName: displayName,
		AccountLabel: spec.Name, AccountIdentity: owner, Status: commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED,
		Scopes:   []*commonv1.ConnectionScope{{Name: spec.Scope, Purpose: spec.Purpose, Granted: true}},
		Bindings: []*commonv1.ConnectionBinding{}, LastVerifiedAt: now.UTC().Format(time.RFC3339),
		NextAction: "Check stored key", CredentialAuthorityRef: authorityRef(owner, id),
	}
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
	if err := h.stageKeyChangeLocked(ctx, record, "rotate"); err != nil {
		return nil, err
	}
	if err := h.credentials.Provision(ctx, CredentialProvisionRequest{Identity: record.CredentialAuthorityRef, Field: credentialField, Value: secret}); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("credential authority unavailable"))
	}
	return h.commitRotation(ctx, record, key, req.Msg)
}

func (h *Hub) commitRotation(ctx context.Context, record ConnectionRecord, key string, request *commonv1.ConnectionMutationRequest) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	clearBrowserGrant(&record)
	record.Status = commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED
	record.ReasonCode = ""
	record.ProviderCheck = nil
	record.CredentialVersion = ""
	record.NextAction = "Check stored key"
	record.LastVerifiedAt = h.now().UTC().Format(time.RFC3339)
	if err := h.persistLocked(ctx, record, false, key, record.ID); err != nil {
		return nil, err
	}
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: h.toProto(record), RequestId: requestID(request)}), nil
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
	applyCredentialStatus(&record, status, statusErr, h.now())
	if err := h.persistLocked(ctx, record, false, "", ""); err != nil {
		return nil, err
	}
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: h.toProto(record), RequestId: requestID(req.Msg)}), nil
}

func applyCredentialStatus(record *ConnectionRecord, status CredentialStatus, statusErr error, now time.Time) {
	if statusErr != nil || status.ProviderState != "available" || !status.Configured || status.Version != record.CredentialVersion {
		clearBrowserGrant(record)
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
		record.LastVerifiedAt = now.UTC().Format(time.RFC3339)
	}
}
