package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"connectrpc.com/connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func (h *Hub) BindConnection(ctx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	return h.bind(ctx, req, true)
}

func (h *Hub) UnbindConnection(ctx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	return h.bind(ctx, req, false)
}

func (h *Hub) bind(ctx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest], add bool) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	identity, slug, err := h.bindingInput(ctx, req)
	if err != nil {
		return nil, err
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
	prepared, err := h.prepareBinding(ctx, req, identity, record, slug, add)
	if err != nil || prepared.response != nil {
		return prepared.response, err
	}
	if record.ConnectorID == "browserbase" {
		if err := h.prepareBrowserGrant(ctx, &record, req.Msg, add); err != nil {
			return nil, err
		}
	}
	if err := applyConnectionBinding(&record, slug, req.Msg.GetBindingContext(), req.Msg.GetRequiredScopes(), add); err != nil {
		return nil, err
	}
	if err := h.persistLocked(ctx, record, false, prepared.requestKey, prepared.fingerprint); err != nil {
		return nil, err
	}
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: h.toProto(record), RequestId: requestID(req.Msg)}), nil
}

func (h *Hub) bindingInput(ctx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (string, string, error) {
	identity, err := h.identity(ctx)
	if err != nil {
		return "", "", connect.NewError(connect.CodeUnauthenticated, err)
	}
	slug := strings.Trim(strings.TrimSpace(req.Msg.GetBindingScenarioSlug()), "/")
	if slug == "" {
		return "", "", connect.NewError(connect.CodeInvalidArgument, errors.New("binding scenario slug is required"))
	}
	return identity, slug, nil
}

type preparedBinding struct {
	requestKey, fingerprint string
	response                *connect.Response[commonv1.ConnectionMutationResponse]
}

func (h *Hub) prepareBinding(ctx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest], identity string, record ConnectionRecord, slug string, add bool) (preparedBinding, error) {
	if record.ConnectorID == "gmail" {
		return h.prepareGmailBinding(ctx, req, identity, record, slug, add)
	}
	operation := bindingOperation(add)
	key := retryKey(identity, operation, req.Msg)
	response, err := h.replayLocked(req.Msg, identity, key)
	if response != nil || err != nil {
		return preparedBinding{response: response}, err
	}
	if add && record.Status != commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED {
		return preparedBinding{}, connect.NewError(connect.CodeFailedPrecondition, errors.New("reconnect before binding"))
	}
	return preparedBinding{requestKey: key, fingerprint: record.ID}, nil
}

func (h *Hub) prepareGmailBinding(ctx context.Context, req *connect.Request[commonv1.ConnectionMutationRequest], identity string, record ConnectionRecord, slug string, add bool) (preparedBinding, error) {
	owner, err := googleProfileOwner(ctx)
	if err != nil || owner != identity {
		return preparedBinding{}, connect.NewError(connect.CodePermissionDenied, errors.New("verified owner required"))
	}
	if err := validateGmailBindingTarget(req.Msg, slug); err != nil {
		return preparedBinding{}, err
	}
	key, fingerprint := gmailBindingRequest(identity, req.Msg, record, slug, add)
	if prior, exists := h.store.data.Requests[key]; exists {
		if prior != fingerprint {
			return preparedBinding{}, connect.NewError(connect.CodeAlreadyExists, errors.New("binding request id reused with different terms"))
		}
		return preparedBinding{response: bindingReplayResponse(h, record, req.Msg)}, nil
	}
	if !add {
		return preparedBinding{requestKey: key, fingerprint: fingerprint}, nil
	}
	if err := h.validateGmailAccountNotBound(record, identity); err != nil {
		return preparedBinding{}, err
	}
	if record.Status == commonv1.ConnectionStatus_CONNECTION_STATUS_REVOKED {
		return preparedBinding{response: bindingReplayResponse(h, record, req.Msg)}, nil
	}
	if err := h.validateGmailBinding(ctx, record); err != nil {
		return preparedBinding{}, err
	}
	return preparedBinding{requestKey: key, fingerprint: fingerprint}, nil
}

func validateGmailBindingTarget(req *commonv1.ConnectionMutationRequest, slug string) error {
	if slug == "vrooli-mail" && strings.TrimSpace(req.GetBindingContext()) == "mailbox" && requestID(req) != "" && len(requestID(req)) <= 128 && req.GetCredentialValue() == "" {
		return nil
	}
	return connect.NewError(connect.CodeInvalidArgument, errors.New("Gmail binding requires the Mail mailbox target and request id"))
}

func gmailBindingRequest(identity string, req *commonv1.ConnectionMutationRequest, record ConnectionRecord, slug string, add bool) (string, string) {
	keyBytes, _ := json.Marshal([]string{identity, requestID(req)})
	terms, _ := json.Marshal(struct {
		ConnectionID, Operation, Slug, Context string
		Scopes                                 []string
	}{record.ID, bindingOperation(add), slug, "mailbox", req.GetRequiredScopes()})
	return "gmail-binding:" + scopedDigest(string(keyBytes)), scopedDigest(string(terms))
}

func (h *Hub) validateGmailBinding(ctx context.Context, record ConnectionRecord) error {
	status, err := h.credentials.Status(ctx, record.CredentialAuthorityRef, googleRefreshField)
	if err != nil || !status.Configured || status.ProviderState != "available" || status.Version == "" || status.Version != record.CredentialVersion || record.Status != commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("Gmail credential unavailable or changed"))
	}
	if !hasGrantedScope(record, gmailReadScope) {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("Gmail read scope required"))
	}
	return nil
}

func (h *Hub) validateGmailAccountNotBound(record ConnectionRecord, identity string) error {
	for _, other := range h.store.data.Connections {
		if other.ID != record.ID && other.Owner == identity && other.ConnectorID == "gmail" && other.AccountIdentity == record.AccountIdentity && len(other.Bindings) != 0 {
			return connect.NewError(connect.CodeFailedPrecondition, errors.New("another connection for this Gmail account is bound"))
		}
	}
	return nil
}

func bindingOperation(add bool) string {
	if add {
		return "bind"
	}
	return "unbind"
}

func validateRequiredScopes(record ConnectionRecord, requiredScopes []string, add bool) error {
	if !add {
		return nil
	}
	granted := make(map[string]bool, len(record.Scopes))
	for _, scope := range record.Scopes {
		if scope.GetGranted() {
			granted[scope.GetName()] = true
		}
	}
	for _, required := range requiredScopes {
		if !granted[strings.TrimSpace(required)] {
			return connect.NewError(connect.CodeFailedPrecondition, errors.New("connection lacks required scope"))
		}
	}
	return nil
}

func applyConnectionBinding(record *ConnectionRecord, slug, context string, requiredScopes []string, add bool) error {
	if err := validateRequiredScopes(*record, requiredScopes, add); err != nil {
		return err
	}
	binding := &commonv1.ConnectionBinding{ScenarioSlug: slug, ScenarioName: slug, Context: strings.TrimSpace(context)}
	var found bool
	record.Bindings, found = applyBinding(record.Bindings, binding, add)
	if record.ConnectorID == "gmail" {
		return updateGmailBinding(record, found, add)
	}
	return nil
}

func applyBinding(existing []*commonv1.ConnectionBinding, binding *commonv1.ConnectionBinding, add bool) ([]*commonv1.ConnectionBinding, bool) {
	found := false
	filtered := make([]*commonv1.ConnectionBinding, 0, len(existing)+1)
	for _, item := range existing {
		if item.GetScenarioSlug() == binding.GetScenarioSlug() && item.GetContext() == binding.GetContext() {
			found = true
			if !add {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	if add && !found {
		filtered = append(filtered, binding)
	}
	return filtered, found
}

func updateGmailBinding(record *ConnectionRecord, found, add bool) error {
	if add && !found {
		var value [32]byte
		if _, err := rand.Read(value[:]); err != nil {
			return connect.NewError(connect.CodeInternal, errors.New("binding identity unavailable"))
		}
		record.MailBindingID = "mb-" + base64.RawURLEncoding.EncodeToString(value[:])
	} else if add && record.MailBindingID == "" {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("binding identity requires recovery"))
	} else if !add {
		record.MailBindingID = ""
	}
	record.ReasonCode = "mailbox_sync_unavailable"
	record.NextAction = "Mailbox synchronization is not yet available"
	if !add {
		record.NextAction = "Bind to Vrooli Mail"
	}
	return nil
}

func bindingReplayResponse(h *Hub, record ConnectionRecord, req *commonv1.ConnectionMutationRequest) *connect.Response[commonv1.ConnectionMutationResponse] {
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: h.toProto(record), RequestId: requestID(req)})
}
