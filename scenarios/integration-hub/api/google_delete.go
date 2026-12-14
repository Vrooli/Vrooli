package main

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

type expectedCredentialDeleter interface {
	DeleteExpected(context.Context, string, string, string) error
}

// deleteGoogleConnection retires only an explicitly unbound connection. Its
// exact version is deleted before metadata; retrying the same request is safe
// if the credential backend or metadata write was interrupted.
func (h *Hub) deleteGoogleConnection(ctx context.Context, owner string, req *commonv1.ConnectionMutationRequest) (*connect.Response[commonv1.ConnectionMutationResponse], bool, error) {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	id := strings.TrimSpace(req.GetRequestId())
	key := "gmail-delete:" + scopedDigest(owner+"\x00"+id)
	previous, replay := h.store.data.Requests[key]
	record, exists := h.store.data.Connections[connectionStoreKey(owner, req.GetConnectionId())]
	if !googleDeleteTargetExists(replay, exists, record) {
		return nil, false, nil
	}
	if err := validateGoogleDeleteConnector(req); err != nil {
		return nil, true, err
	}
	if err := verifyGoogleDeleteOwner(ctx, owner); err != nil {
		return nil, true, err
	}
	if err := validateGoogleDeleteRequest(id, req); err != nil {
		return nil, true, err
	}
	if replay {
		return googleDeleteReplay(previous, req.GetConnectionId(), id)
	}
	if err := validateGoogleDeleteRecord(owner, record); err != nil {
		return nil, true, err
	}
	candidateKey, candidate, err := h.googleDeleteCandidate(owner, record)
	if err != nil {
		return nil, true, err
	}
	if err := h.deleteExpectedGoogleCredential(ctx, record); err != nil {
		return nil, true, err
	}
	return h.persistGoogleDelete(ctx, owner, id, key, record, candidateKey, candidate)
}

func googleDeleteTargetExists(replay, exists bool, record ConnectionRecord) bool {
	return replay || (exists && record.ConnectorID == "gmail")
}

func validateGoogleDeleteConnector(req *commonv1.ConnectionMutationRequest) error {
	if req.GetConnectorId() != "" && req.GetConnectorId() != "gmail" {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("connection belongs to a different connector"))
	}
	return nil
}

func verifyGoogleDeleteOwner(ctx context.Context, owner string) error {
	verifiedOwner, err := googleProfileOwner(ctx)
	if err != nil || verifiedOwner != owner {
		return connect.NewError(connect.CodePermissionDenied, errUnauthenticated)
	}
	return nil
}

func validateGoogleDeleteRequest(id string, req *commonv1.ConnectionMutationRequest) error {
	if id == "" || len(id) > 128 || req.GetCredentialValue() != "" {
		return connect.NewError(connect.CodeInvalidArgument, errGoogleCandidate)
	}
	return nil
}

func googleDeleteReplay(previous, requested, requestID string) (*connect.Response[commonv1.ConnectionMutationResponse], bool, error) {
	if previous != requested {
		return nil, true, connect.NewError(connect.CodeAlreadyExists, errGoogleCandidate)
	}
	response := &commonv1.ConnectionMutationResponse{Connection: &commonv1.Connection{Id: previous}, RequestId: requestID}
	return connect.NewResponse(response), true, nil
}

func validateGoogleDeleteRecord(owner string, record ConnectionRecord) error {
	if record.Owner != owner || len(record.Bindings) != 0 || record.MailBindingID != "" || !validAttemptID(record.GoogleCandidateID) || record.ID != googleConnectionID(record.GoogleCandidateID) || record.CredentialAuthorityRef != googleCandidateCredential(owner, record.GoogleCandidateID) || record.CredentialVersion == "" {
		return connect.NewError(connect.CodeFailedPrecondition, errGoogleCandidate)
	}
	return nil
}

func (h *Hub) googleDeleteCandidate(owner string, record ConnectionRecord) (string, googleCandidate, error) {
	candidateKey := googleCandidateKey(owner, record.GoogleCandidateID)
	candidate, ok := h.store.data.GoogleCandidates[candidateKey]
	if !ok || candidate.Owner != owner || candidate.ID != record.GoogleCandidateID || candidate.Status != "selected" || candidate.CredentialRef != record.CredentialAuthorityRef || candidate.CredentialVersion != record.CredentialVersion {
		return "", googleCandidate{}, connect.NewError(connect.CodeFailedPrecondition, errGoogleCandidate)
	}
	return candidateKey, candidate, nil
}

func (h *Hub) deleteExpectedGoogleCredential(ctx context.Context, record ConnectionRecord) error {
	deleter, ok := h.credentials.(expectedCredentialDeleter)
	if !ok {
		return connect.NewError(connect.CodeUnavailable, errGoogleCandidate)
	}
	if err := deleter.DeleteExpected(ctx, record.CredentialAuthorityRef, googleRefreshField, record.CredentialVersion); err != nil {
		return connect.NewError(connect.CodeFailedPrecondition, errGoogleCandidate)
	}
	return nil
}

func (h *Hub) persistGoogleDelete(ctx context.Context, owner, requestID, key string, record ConnectionRecord, candidateKey string, candidate googleCandidate) (*connect.Response[commonv1.ConnectionMutationResponse], bool, error) {
	delete(h.store.data.Connections, connectionStoreKey(owner, record.ID))
	delete(h.store.data.GoogleCandidates, candidateKey)
	h.store.data.Requests[key] = record.ID
	if err := h.store.saveLocked(ctx); err != nil {
		h.store.data.Connections[connectionStoreKey(owner, record.ID)] = record
		h.store.data.GoogleCandidates[candidateKey] = candidate
		delete(h.store.data.Requests, key)
		return nil, true, connect.NewError(connect.CodeInternal, errGoogleCandidate)
	}
	return mutationResponse(record, requestID), true, nil
}
