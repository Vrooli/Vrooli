package main

import (
	"context"
	"errors"
	"strings"

	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

const googleRefreshField = "google-refresh-token"

var errGoogleCandidate = errors.New("Google candidate unavailable or needs reconciliation")

// googleCandidate contains no OAuth codes, verifiers, or tokens. A candidate
// is not a connection and cannot grant a scenario access to a mailbox.
type googleCandidate struct {
	ID                string   `json:"id"`
	Owner             string   `json:"owner"`
	ProfileID         string   `json:"profile_id"`
	ProviderSubject   string   `json:"provider_subject"`
	Email             string   `json:"email"`
	Scopes            []string `json:"scopes"`
	CredentialRef     string   `json:"credential_ref"`
	CredentialVersion string   `json:"credential_version,omitempty"`
	Status            string   `json:"status"`
}

type googleCandidateStager struct {
	store       *Store
	credentials CredentialStore
}

func googleCandidateKey(owner, id string) string { return scopedDigest(owner + "\x00" + id) }
func googleCandidateCredential(owner, id string) string {
	return "vrooli/integration-hub/owners/" + scopedDigest(owner) + "/google-pending/" + scopedDigest(id)
}

func validAttemptID(id string) bool {
	if len(id) != 43 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// StageVerified records the pending operation before touching credentials.
// A retry cannot write a second refresh token. Missing refresh credentials are
// refused rather than replacing any existing connection during renewal.
func (s googleCandidateStager) StageVerified(ctx context.Context, owner, id, profileID string, account googleauth.GoogleIdentity, refresh string, scopes []string) (string, error) {
	if s.store == nil || s.credentials == nil || strings.TrimSpace(owner) == "" || len(owner) > 512 || !validAttemptID(id) || strings.TrimSpace(profileID) == "" || len(profileID) > 256 || strings.TrimSpace(account.Subject) == "" || len(account.Subject) > 512 || strings.TrimSpace(account.Email) == "" || len(account.Email) > 512 || strings.TrimSpace(refresh) == "" || len(refresh) > 16<<10 || len(scopes) > 32 {
		return "", errGoogleCandidate
	}
	openid, read := false, false
	for _, scope := range scopes {
		if len(scope) > 512 || strings.TrimSpace(scope) != scope {
			return "", errGoogleCandidate
		}
		if scope == "openid" {
			openid = true
		}
		if scope == "https://www.googleapis.com/auth/gmail.readonly" {
			read = true
		}
	}
	if !openid || !read {
		return "", errGoogleCandidate
	}
	key := googleCandidateKey(owner, id)
	candidate := googleCandidate{ID: id, Owner: owner, ProfileID: profileID, ProviderSubject: account.Subject, Email: account.Email, Scopes: append([]string(nil), scopes...), CredentialRef: googleCandidateCredential(owner, id), Status: "provisioning"}
	s.store.mu.Lock()
	if s.store.data.GoogleCandidates == nil {
		s.store.data.GoogleCandidates = map[string]googleCandidate{}
	}
	if _, exists := s.store.data.GoogleCandidates[key]; exists {
		s.store.mu.Unlock()
		return "", errGoogleCandidate
	}
	s.store.data.GoogleCandidates[key] = candidate
	if err := s.store.saveLocked(); err != nil {
		delete(s.store.data.GoogleCandidates, key)
		s.store.mu.Unlock()
		return "", errGoogleCandidate
	}
	s.store.mu.Unlock()
	if err := s.credentials.Provision(ctx, CredentialProvisionRequest{Identity: candidate.CredentialRef, Field: googleRefreshField, Value: refresh}); err != nil {
		return "", errGoogleCandidate
	}
	return s.reconcile(ctx, owner, id)
}

// reconcile checks the unique per-attempt authority address after an
// interrupted or ambiguous provision. It never replays the credential write.
func (s googleCandidateStager) reconcile(ctx context.Context, owner, id string) (string, error) {
	if s.store == nil || s.credentials == nil || !validAttemptID(id) || strings.TrimSpace(owner) == "" {
		return "", errGoogleCandidate
	}
	key := googleCandidateKey(owner, id)
	s.store.mu.Lock()
	c, ok := s.store.data.GoogleCandidates[key]
	s.store.mu.Unlock()
	if !ok || c.Owner != owner || c.ID != id || c.CredentialRef != googleCandidateCredential(owner, id) {
		return "", errGoogleCandidate
	}
	if c.Status == "pending_selection" {
		return c.ID, nil
	}
	if c.Status != "provisioning" {
		return "", errGoogleCandidate
	}
	status, err := s.credentials.Status(ctx, c.CredentialRef, googleRefreshField)
	if err != nil || !status.Configured || strings.TrimSpace(status.Version) == "" {
		return "", errGoogleCandidate
	}
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	latest, ok := s.store.data.GoogleCandidates[key]
	if !ok || latest.Owner != owner || latest.ID != id || latest.CredentialRef != c.CredentialRef {
		return "", errGoogleCandidate
	}
	if latest.Status == "pending_selection" {
		return latest.ID, nil
	}
	if latest.Status != "provisioning" {
		return "", errGoogleCandidate
	}
	latest.Status = "pending_selection"
	latest.CredentialVersion = status.Version
	s.store.data.GoogleCandidates[key] = latest
	if err = s.store.saveLocked(); err != nil {
		s.store.data.GoogleCandidates[key] = c
		return "", errGoogleCandidate
	}
	return latest.ID, nil
}
