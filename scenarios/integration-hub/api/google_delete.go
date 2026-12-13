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
	if !replay && (!exists || record.ConnectorID != "gmail") {
		return nil, false, nil
	}
	if req.GetConnectorId() != "" && req.GetConnectorId() != "gmail" {
		return nil, true, connect.NewError(connect.CodeFailedPrecondition, errors.New("connection belongs to a different connector"))
	}
	verifiedOwner, err := googleProfileOwner(ctx)
	if err != nil || verifiedOwner != owner {
		return nil, true, connect.NewError(connect.CodePermissionDenied, errUnauthenticated)
	}
	if id == "" || len(id) > 128 || req.GetCredentialValue() != "" {
		return nil, true, connect.NewError(connect.CodeInvalidArgument, errGoogleCandidate)
	}
	if replay {
		if previous != req.GetConnectionId() {
			return nil, true, connect.NewError(connect.CodeAlreadyExists, errGoogleCandidate)
		}
		return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: &commonv1.Connection{Id: previous}, RequestId: id}), true, nil
	}
	if record.Owner != owner || len(record.Bindings) != 0 || record.MailBindingID != "" || !validAttemptID(record.GoogleCandidateID) || record.ID != googleConnectionID(record.GoogleCandidateID) || record.CredentialAuthorityRef != googleCandidateCredential(owner, record.GoogleCandidateID) || record.CredentialVersion == "" {
		return nil, true, connect.NewError(connect.CodeFailedPrecondition, errGoogleCandidate)
	}
	candidateKey := googleCandidateKey(owner, record.GoogleCandidateID)
	candidate, ok := h.store.data.GoogleCandidates[candidateKey]
	if !ok || candidate.Owner != owner || candidate.ID != record.GoogleCandidateID || candidate.Status != "selected" || candidate.CredentialRef != record.CredentialAuthorityRef || candidate.CredentialVersion != record.CredentialVersion {
		return nil, true, connect.NewError(connect.CodeFailedPrecondition, errGoogleCandidate)
	}
	deleter, ok := h.credentials.(expectedCredentialDeleter)
	if !ok {
		return nil, true, connect.NewError(connect.CodeUnavailable, errGoogleCandidate)
	}
	if err = deleter.DeleteExpected(ctx, record.CredentialAuthorityRef, googleRefreshField, record.CredentialVersion); err != nil {
		return nil, true, connect.NewError(connect.CodeFailedPrecondition, errGoogleCandidate)
	}
	delete(h.store.data.Connections, connectionStoreKey(owner, record.ID))
	delete(h.store.data.GoogleCandidates, candidateKey)
	h.store.data.Requests[key] = record.ID
	if err = h.store.saveLocked(); err != nil {
		h.store.data.Connections[connectionStoreKey(owner, record.ID)] = record
		h.store.data.GoogleCandidates[candidateKey] = candidate
		delete(h.store.data.Requests, key)
		return nil, true, connect.NewError(connect.CodeInternal, errGoogleCandidate)
	}
	return mutationResponse(record, id), true, nil
}
