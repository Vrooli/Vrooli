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
		if !validAttemptCharacter(c) {
			return false
		}
	}
	return true
}

func validAttemptCharacter(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_'
}

// StageVerified records the pending operation before touching credentials.
// A retry cannot write a second refresh token. Missing refresh credentials are
// refused rather than replacing any existing connection during renewal.
func (s googleCandidateStager) StageVerified(ctx context.Context, owner, id, profileID string, account googleauth.GoogleIdentity, refresh string, scopes []string) (string, error) {
	if s.store == nil || s.credentials == nil {
		return "", errGoogleCandidate
	}
	candidate, key, err := newVerifiedCandidate(owner, id, profileID, account, refresh, scopes)
	if err != nil {
		return "", errGoogleCandidate
	}
	if err := s.reserveCandidate(ctx, key, candidate); err != nil {
		return "", errGoogleCandidate
	}
	if err := s.credentials.Provision(ctx, CredentialProvisionRequest{Identity: candidate.CredentialRef, Field: googleRefreshField, Value: refresh}); err != nil {
		return "", errGoogleCandidate
	}
	return s.reconcile(ctx, owner, id)
}

func newVerifiedCandidate(owner, id, profileID string, account googleauth.GoogleIdentity, refresh string, scopes []string) (googleCandidate, string, error) {
	if !validCandidateInput(owner, id, profileID, account, refresh, len(scopes)) || !validCandidateScopes(scopes) {
		return googleCandidate{}, "", errGoogleCandidate
	}
	key := googleCandidateKey(owner, id)
	candidate := googleCandidate{ID: id, Owner: owner, ProfileID: profileID, ProviderSubject: account.Subject, Email: account.Email, Scopes: append([]string(nil), scopes...), CredentialRef: googleCandidateCredential(owner, id), Status: "provisioning"}
	return candidate, key, nil
}

func validCandidateInput(owner, id, profileID string, account googleauth.GoogleIdentity, refresh string, scopeCount int) bool {
	return validCandidateOwner(owner) && validAttemptID(id) && validCandidateProfile(profileID) && validGoogleIdentity(account) && validRefreshToken(refresh) && scopeCount <= 32
}

func validCandidateOwner(owner string) bool {
	return strings.TrimSpace(owner) != "" && len(owner) <= 512
}

func validCandidateProfile(profileID string) bool {
	return strings.TrimSpace(profileID) != "" && len(profileID) <= 256
}

func validGoogleIdentity(account googleauth.GoogleIdentity) bool {
	return strings.TrimSpace(account.Subject) != "" && len(account.Subject) <= 512 && strings.TrimSpace(account.Email) != "" && len(account.Email) <= 512
}

func validRefreshToken(refresh string) bool {
	return strings.TrimSpace(refresh) != "" && len(refresh) <= 16<<10
}

func validCandidateScopes(scopes []string) bool {
	openid, read := false, false
	for _, scope := range scopes {
		if len(scope) > 512 || strings.TrimSpace(scope) != scope {
			return false
		}
		if scope == "openid" {
			openid = true
		}
		if scope == "https://www.googleapis.com/auth/gmail.readonly" {
			read = true
		}
	}
	return openid && read
}

func (s googleCandidateStager) reserveCandidate(ctx context.Context, key string, candidate googleCandidate) error {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	if s.store.data.GoogleCandidates == nil {
		s.store.data.GoogleCandidates = map[string]googleCandidate{}
	}
	if _, exists := s.store.data.GoogleCandidates[key]; exists {
		return errGoogleCandidate
	}
	s.store.data.GoogleCandidates[key] = candidate
	if err := s.store.saveLocked(ctx); err != nil {
		delete(s.store.data.GoogleCandidates, key)
		return errGoogleCandidate
	}
	return nil
}

// reconcile checks the unique per-attempt authority address after an
// interrupted or ambiguous provision. It never replays the credential write.
func (s googleCandidateStager) reconcile(ctx context.Context, owner, id string) (string, error) {
	if !s.canReconcile(owner, id) {
		return "", errGoogleCandidate
	}
	key := googleCandidateKey(owner, id)
	c, ok := s.candidateSnapshot(key)
	if !ok || !matchesCandidate(c, owner, id, googleCandidateCredential(owner, id)) {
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
	return s.commitReconciledCandidate(ctx, key, owner, id, c, status.Version)
}

func (s googleCandidateStager) canReconcile(owner, id string) bool {
	return s.store != nil && s.credentials != nil && validAttemptID(id) && validCandidateOwner(owner)
}

func (s *googleCandidateStager) candidateSnapshot(key string) (googleCandidate, bool) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	candidate, ok := s.store.data.GoogleCandidates[key]
	return candidate, ok
}

func matchesCandidate(candidate googleCandidate, owner, id, credentialRef string) bool {
	return candidate.Owner == owner && candidate.ID == id && candidate.CredentialRef == credentialRef
}

func (s googleCandidateStager) commitReconciledCandidate(ctx context.Context, key, owner, id string, prior googleCandidate, version string) (string, error) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	latest, ok := s.store.data.GoogleCandidates[key]
	if !ok || !matchesCandidate(latest, owner, id, prior.CredentialRef) {
		return "", errGoogleCandidate
	}
	if latest.Status == "pending_selection" {
		return latest.ID, nil
	}
	if latest.Status != "provisioning" {
		return "", errGoogleCandidate
	}
	latest.Status = "pending_selection"
	latest.CredentialVersion = version
	s.store.data.GoogleCandidates[key] = latest
	if err := s.store.saveLocked(ctx); err != nil {
		s.store.data.GoogleCandidates[key] = prior
		return "", errGoogleCandidate
	}
	return latest.ID, nil
}
