package main

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

const (
	oauthAttemptPrefix      = "vrooli/integration-hub/oauth-attempts/"
	oauthVerifierField      = "pkce-verifier"
	googleClientSecretField = "google-client-secret"
)

var errGoogleCredential = errors.New("Google credential unavailable or changed")

type googleAuthority interface {
	PutCandidate(credentialauthority.Identity, string, string) (credentialauthority.CandidateRef, error)
	ActivateCandidateIfVersion(credentialauthority.CandidateRef, string) error
	RejectCandidate(credentialauthority.CandidateRef) error
	InjectExpected(credentialauthority.Identity, string, string, map[string]string, string) (string, error)
	DeleteExpected(credentialauthority.Identity, string, string) error
}
type googleCredentials struct{ authority googleAuthority }

// Store activates one unique per-attempt verifier only if no active value is
// present. The opaque reference carries the authority version, never the value.
func (c googleCredentials) Store(ctx context.Context, id, value string) (string, error) {
	if c.authority == nil || ctx.Err() != nil || !validAttemptID(id) || !validVerifier(value) {
		return "", errGoogleCredential
	}
	identity, err := credentialauthority.ParseIdentity(oauthAttemptPrefix + id)
	if err != nil {
		return "", errGoogleCredential
	}
	candidate, err := c.authority.PutCandidate(identity, oauthVerifierField, value)
	if err != nil {
		return "", errGoogleCredential
	}
	ref := string(identity) + "#" + candidate.Version
	if candidate.ExpectedVersion != "" || candidate.ExpectedLegacy {
		_ = c.authority.RejectCandidate(candidate)
		return "", errGoogleCredential
	}
	if err = c.authority.ActivateCandidateIfVersion(candidate, ""); err != nil {
		_ = c.authority.RejectCandidate(candidate)
		if errors.Is(err, credentialauthority.ErrCandidateCleanupPending) {
			return ref, errGoogleCredential
		}
		return "", errGoogleCredential
	}
	return ref, nil
}
func validVerifier(value string) bool {
	if len(value) < 43 || len(value) > 128 {
		return false
	}
	for _, c := range value {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~') {
			return false
		}
	}
	return true
}
func verifierAddress(ref string) (credentialauthority.Identity, string, error) {
	path, version, ok := strings.Cut(ref, "#")
	if !ok || !strings.HasPrefix(path, oauthAttemptPrefix) || !validAttemptID(strings.TrimPrefix(path, oauthAttemptPrefix)) || len(version) != 32 {
		return "", "", errGoogleCredential
	}
	if _, err := hex.DecodeString(version); err != nil {
		return "", "", errGoogleCredential
	}
	identity, err := credentialauthority.ParseIdentity(path)
	if err != nil {
		return "", "", errGoogleCredential
	}
	return identity, version, nil
}
func (c googleCredentials) Verifier(ctx context.Context, ref string) (string, error) {
	identity, version, err := verifierAddress(ref)
	if err != nil {
		return "", errGoogleCredential
	}
	return c.inject(ctx, identity, oauthVerifierField, version)
}
func (c googleCredentials) ClientSecret(ctx context.Context, p googleauth.Profile) (string, error) {
	if p.Validate() != nil || p.Kind != googleauth.WebClient || len(p.ClientSecretVersion) != 32 {
		return "", errGoogleCredential
	}
	if _, err := hex.DecodeString(p.ClientSecretVersion); err != nil {
		return "", errGoogleCredential
	}
	identity, err := credentialauthority.ParseIdentity(p.ClientSecretRef)
	if err != nil {
		return "", errGoogleCredential
	}
	return c.inject(ctx, identity, googleClientSecretField, p.ClientSecretVersion)
}
func (c googleCredentials) inject(ctx context.Context, identity credentialauthority.Identity, field, version string) (string, error) {
	if c.authority == nil || ctx.Err() != nil {
		return "", errGoogleCredential
	}
	target := map[string]string{}
	defer delete(target, "VALUE")
	actual, err := c.authority.InjectExpected(identity, field, "VALUE", target, version)
	if err != nil || actual != version || strings.TrimSpace(target["VALUE"]) == "" {
		return "", errGoogleCredential
	}
	return target["VALUE"], nil
}

// Deletion is version-bound so cleanup cannot remove a rotated value.
func (c googleCredentials) Delete(ctx context.Context, ref string) error {
	identity, version, err := verifierAddress(ref)
	if err != nil || c.authority == nil || ctx.Err() != nil {
		return errGoogleCredential
	}
	if err = c.authority.DeleteExpected(identity, oauthVerifierField, version); err != nil {
		return errGoogleCredential
	}
	return nil
}

// RefreshToken resolves only the credential belonging to the selected
// owner/candidate and only at its recorded authority version. The returned
// secret stays within Hub's provider operation and is never sent to Mail.
func (c googleCredentials) RefreshToken(ctx context.Context, owner, candidateID, ref, version string) (string, error) {
	if strings.TrimSpace(owner) == "" || len(owner) > 512 || !validAttemptID(candidateID) || ref != googleCandidateCredential(owner, candidateID) || len(version) != 32 {
		return "", errGoogleCredential
	}
	if _, err := hex.DecodeString(version); err != nil {
		return "", errGoogleCredential
	}
	identity, err := credentialauthority.ParseIdentity(ref)
	if err != nil {
		return "", errGoogleCredential
	}
	return c.inject(ctx, identity, googleRefreshField, version)
}
