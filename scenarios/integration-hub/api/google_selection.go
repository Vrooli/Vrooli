package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func googleConnectionID(candidateID string) string { return "gmail-" + candidateID }
func (s googleCandidateStager) candidate(owner, id string) (googleCandidate, error) {
	if s.store == nil || strings.TrimSpace(owner) == "" || !validAttemptID(id) {
		return googleCandidate{}, errGoogleCandidate
	}
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	c, ok := s.store.data.GoogleCandidates[googleCandidateKey(owner, id)]
	if !ok || c.Owner != owner || c.ID != id || c.CredentialRef != googleCandidateCredential(owner, id) {
		return googleCandidate{}, errGoogleCandidate
	}
	return c, nil
}

// selectCandidate records the owner's explicit choice. It creates only an
// unbound connection record; Mail must separately request account binding and
// current credentials, and no mailbox synchronization is started here.
func (s googleCandidateStager) selectCandidate(ctx context.Context, owner, id string) (ConnectionRecord, error) {
	c, err := s.candidate(owner, id)
	if err != nil || s.credentials == nil {
		return ConnectionRecord{}, errGoogleCandidate
	}
	if c.Status == "provisioning" {
		if _, err = s.reconcile(ctx, owner, id); err != nil {
			return ConnectionRecord{}, errGoogleCandidate
		}
		c, err = s.candidate(owner, id)
		if err != nil {
			return ConnectionRecord{}, errGoogleCandidate
		}
	}
	if c.Status != "pending_selection" && c.Status != "selected" {
		return ConnectionRecord{}, errGoogleCandidate
	}
	status, err := s.credentials.Status(ctx, c.CredentialRef, googleRefreshField)
	if err != nil || !status.Configured || status.ProviderState != "available" || status.Version == "" || status.Version != c.CredentialVersion {
		return ConnectionRecord{}, errGoogleCandidate
	}
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	key := googleCandidateKey(owner, id)
	current, ok := s.store.data.GoogleCandidates[key]
	if !ok || current.Owner != owner || current.CredentialVersion != c.CredentialVersion || current.CredentialRef != c.CredentialRef {
		return ConnectionRecord{}, errGoogleCandidate
	}
	connectionID := googleConnectionID(id)
	connectionKey := connectionStoreKey(owner, connectionID)
	if current.Status == "selected" {
		record, ok := s.store.data.Connections[connectionKey]
		if !ok || record.Owner != owner || record.GoogleCandidateID != id {
			return ConnectionRecord{}, errGoogleCandidate
		}
		return record, nil
	}
	if current.Status != "pending_selection" {
		return ConnectionRecord{}, errGoogleCandidate
	}
	for _, other := range s.store.data.Connections {
		if other.Owner == owner && other.ConnectorID == "gmail" && other.AccountIdentity == current.ProviderSubject && len(other.Bindings) != 0 {
			return ConnectionRecord{}, errGoogleCandidate
		}
	}
	if _, exists := s.store.data.Connections[connectionKey]; exists {
		return ConnectionRecord{}, errGoogleCandidate
	}
	scopes := make([]*commonv1.ConnectionScope, 0, len(current.Scopes))
	for _, scope := range current.Scopes {
		scopes = append(scopes, &commonv1.ConnectionScope{Name: scope, Purpose: "Granted by Google during authorization", Granted: true})
	}
	record := ConnectionRecord{ID: connectionID, Owner: owner, ConnectorID: "gmail", DisplayName: current.Email, AccountLabel: current.Email, AccountIdentity: current.ProviderSubject, Status: commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED, Scopes: scopes, Bindings: []*commonv1.ConnectionBinding{}, ReasonCode: "mailbox_sync_unavailable", NextAction: "Bind to Vrooli Mail", CredentialAuthorityRef: current.CredentialRef, CredentialVersion: current.CredentialVersion, GoogleCandidateID: id, GoogleProfileID: current.ProfileID}
	s.store.data.Connections[connectionKey] = record
	current.Status = "selected"
	s.store.data.GoogleCandidates[key] = current
	if err = s.store.saveLocked(); err != nil {
		delete(s.store.data.Connections, connectionKey)
		s.store.data.GoogleCandidates[key] = c
		return ConnectionRecord{}, errGoogleCandidate
	}
	return record, nil
}

type googleCandidateResponse struct {
	ID           string   `json:"id"`
	Email        string   `json:"email"`
	Scopes       []string `json:"scopes"`
	Status       string   `json:"status"`
	ConnectionID string   `json:"connection_id,omitempty"`
}

func googleCandidateHandler(stager googleCandidateStager) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		googleOAuthHeaders(w)
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", 405)
			return
		}
		owner, err := googleProfileOwner(r.Context())
		if err != nil {
			http.Error(w, "verified owner required", 403)
			return
		}
		id := r.URL.Query().Get("id")
		if r.Method == http.MethodPost {
			var input struct {
				CandidateID string `json:"candidate_id"`
			}
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			dec.DisallowUnknownFields()
			if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || !validAttemptID(input.CandidateID) {
				http.Error(w, "invalid candidate selection", 400)
				return
			}
			id = input.CandidateID
			if _, err = stager.selectCandidate(r.Context(), owner, id); err != nil {
				http.Error(w, "candidate unavailable or selection needs attention", 409)
				return
			}
		}
		c, err := stager.candidate(owner, id)
		if err != nil {
			http.Error(w, "candidate unavailable", 404)
			return
		}
		out := googleCandidateResponse{ID: c.ID, Email: c.Email, Scopes: c.Scopes, Status: c.Status}
		if c.Status == "selected" {
			out.ConnectionID = googleConnectionID(c.ID)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
}
