package googleauth

import (
	"context"
	"errors"
	"strings"
	"time"
)

var (
	ErrCallback        = errors.New("Google callback could not be completed")
	ErrVerifierCleanup = errors.New("Google callback verifier cleanup requires attention")
)

type CallbackSecrets interface {
	// Verifier resolves only the one-use attempt's credential-authority reference.
	Verifier(context.Context, string) (string, error)
	// ClientSecret resolves exactly the profile's recorded active secret version.
	ClientSecret(context.Context, Profile) (string, error)
}
type AuthorizationCodeExchange interface {
	Exchange(context.Context, Profile, string, string, string) (ExchangeResult, error)
}
type IdentityVerifier interface {
	Verify(context.Context, string, [32]byte) (GoogleIdentity, error)
}
type VerifierFactory interface {
	ForClient(string) (IdentityVerifier, error)
}

// CandidateStager commits only a pending, owner-scoped selection candidate.
// It must deposit refresh credentials into Credential Authority, never a
// general-purpose database; an empty refresh token must not erase or replace an
// existing credential. The implementation must reconcile uncertain writes by
// attempt ID, and must not bind or start capturing a mailbox at this step.
type CandidateStager interface {
	StageVerified(context.Context, string, string, string, GoogleIdentity, string, []string) (string, error)
}
type CallbackResult struct {
	CandidateID    string
	CleanupPending bool
}
type CallbackHandler struct {
	Attempts   AttemptManager
	Secrets    CallbackSecrets
	Exchange   AuthorizationCodeExchange
	Verifiers  VerifierFactory
	Candidates CandidateStager
}

// Complete requires owner to come from an independently verified browser
// session, not a callback parameter. Wrong-owner requests cannot claim another
// owner's state. No account is bound or activated; the result awaits selection.
func (h CallbackHandler) Complete(ctx context.Context, owner, state, code string) (result CallbackResult, err error) {
	if strings.TrimSpace(owner) == "" || !validCode(code) || h.Secrets == nil || h.Exchange == nil || h.Verifiers == nil || h.Candidates == nil {
		return CallbackResult{}, ErrCallback
	}
	attempt, e := h.Attempts.ClaimCallback(ctx, owner, state)
	if e != nil {
		return CallbackResult{}, ErrCallback
	}
	// Once claimed, cleanup is mandatory even if the HTTP request is canceled.
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if h.Attempts.Vault.Delete(cleanupCtx, attempt.SecretRef) != nil {
			result.CleanupPending = true
			err = ErrVerifierCleanup
		}
	}()
	profile, e := h.Attempts.Profiles.ResolveProfile(ctx, owner, attempt.ProfileID)
	if e != nil || profile.Validate() != nil || profileDigestForAttempt(profile, attempt.AllowSend, attempt.AllowModify) != attempt.ProfileDigest {
		return CallbackResult{}, ErrCallback
	}
	verifier, e := h.Secrets.Verifier(ctx, attempt.SecretRef)
	if e != nil || !validToken(verifier, 43, 128) {
		return CallbackResult{}, ErrCallback
	}
	secret := ""
	if profile.Kind == WebClient {
		secret, e = h.Secrets.ClientSecret(ctx, profile)
		if e != nil || strings.TrimSpace(secret) == "" {
			return CallbackResult{}, ErrCallback
		}
	}
	tokens, e := h.Exchange.Exchange(ctx, profile, secret, verifier, code)
	if e != nil {
		return CallbackResult{}, ErrCallback
	}
	validator, e := h.Verifiers.ForClient(profile.ClientID)
	if e != nil || validator == nil {
		return CallbackResult{}, ErrCallback
	}
	account, e := validator.Verify(ctx, tokens.IDToken, attempt.NonceDigest)
	if e != nil || strings.TrimSpace(account.Subject) == "" || strings.TrimSpace(account.Email) == "" {
		return CallbackResult{}, ErrCallback
	}
	// A rotation during token exchange invalidates the attempt before custody.
	current, e := h.Attempts.Profiles.ResolveProfile(ctx, owner, attempt.ProfileID)
	if e != nil || current.Validate() != nil || profileDigestForAttempt(current, attempt.AllowSend, attempt.AllowModify) != attempt.ProfileDigest || !h.Attempts.Now().Before(attempt.ExpiresAt) {
		return CallbackResult{}, ErrCallback
	}
	// A provider may return project-wide extra grants; retain only scopes this
	// particular owner-approved attempt requested, and require requested send.
	var scopes []string
	hasSend, hasModify := false, false
	for _, scope := range tokens.GrantedScopes {
		switch scope {
		case "openid", "email", gmailReadScope:
			scopes = append(scopes, scope)
		case gmailModifyScope:
			if attempt.AllowModify {
				scopes = append(scopes, scope)
				hasModify = true
			}
		case gmailSendScope:
			if attempt.AllowSend {
				scopes = append(scopes, scope)
				hasSend = true
			}
		}
	}
	if (attempt.AllowSend && !hasSend) || (attempt.AllowModify && !hasModify) {
		return CallbackResult{}, ErrCallback
	}
	candidate, e := h.Candidates.StageVerified(ctx, owner, attempt.ID, attempt.ProfileID, account, tokens.RefreshToken, scopes)
	if e != nil || strings.TrimSpace(candidate) == "" {
		return CallbackResult{}, ErrCallback
	}
	return CallbackResult{CandidateID: candidate}, nil
}
