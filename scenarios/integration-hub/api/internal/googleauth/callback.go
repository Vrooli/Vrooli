package googleauth

import (
	"context"
	"errors"
	"strings"
	"time"
)

var (
	ErrReauthorizationRequired = errors.New("Google offline consent required")
	ErrCallback                = errors.New("Google callback could not be completed")
	ErrVerifierCleanup         = errors.New("Google callback verifier cleanup requires attention")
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
	if !h.ready(owner, code) {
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
	candidate, e := h.completeClaimed(ctx, owner, code, attempt)
	if errors.Is(e, ErrReauthorizationRequired) {
		return CallbackResult{}, ErrReauthorizationRequired
	}
	if e != nil || strings.TrimSpace(candidate) == "" {
		return CallbackResult{}, ErrCallback
	}
	return CallbackResult{CandidateID: candidate}, nil
}

func (h CallbackHandler) ready(owner, code string) bool {
	return strings.TrimSpace(owner) != "" && validCode(code) && h.Secrets != nil && h.Exchange != nil && h.Verifiers != nil && h.Candidates != nil
}

func (h CallbackHandler) completeClaimed(ctx context.Context, owner, code string, attempt Attempt) (string, error) {
	profile, err := h.profileForAttempt(ctx, owner, attempt)
	if err != nil {
		return "", ErrCallback
	}
	account, err := h.exchangeIdentity(ctx, profile, code, attempt)
	if err != nil {
		return "", ErrCallback
	}
	if !h.profileStillCurrent(ctx, owner, attempt) {
		return "", ErrCallback
	}
	scopes, ok := grantedScopes(account.granted, attempt)
	if !ok {
		return "", ErrCallback
	}
	if strings.TrimSpace(account.refresh) == "" {
		return "", ErrReauthorizationRequired
	}
	return h.Candidates.StageVerified(ctx, owner, attempt.ID, attempt.ProfileID, account.identity, account.refresh, scopes)
}

type verifiedExchange struct {
	identity GoogleIdentity
	refresh  string
	granted  []string
}

func (h CallbackHandler) exchangeIdentity(ctx context.Context, profile Profile, code string, attempt Attempt) (verifiedExchange, error) {
	verifier, err := h.Secrets.Verifier(ctx, attempt.SecretRef)
	if err != nil || !validToken(verifier, 43, 128) {
		return verifiedExchange{}, ErrCallback
	}
	secret, err := h.clientSecret(ctx, profile)
	if err != nil {
		return verifiedExchange{}, ErrCallback
	}
	tokens, err := h.Exchange.Exchange(ctx, profile, secret, verifier, code)
	if err != nil {
		return verifiedExchange{}, ErrCallback
	}
	validator, err := h.Verifiers.ForClient(profile.ClientID)
	if err != nil || validator == nil {
		return verifiedExchange{}, ErrCallback
	}
	account, err := validator.Verify(ctx, tokens.IDToken, attempt.NonceDigest)
	if err != nil || strings.TrimSpace(account.Subject) == "" || strings.TrimSpace(account.Email) == "" {
		return verifiedExchange{}, ErrCallback
	}
	return verifiedExchange{identity: account, refresh: tokens.RefreshToken, granted: tokens.GrantedScopes}, nil
}

func (h CallbackHandler) profileForAttempt(ctx context.Context, owner string, attempt Attempt) (Profile, error) {
	profile, err := h.Attempts.Profiles.ResolveProfile(ctx, owner, attempt.ProfileID)
	if err != nil || profile.Validate() != nil || profileDigestForAttempt(profile, attempt.AllowSend, attempt.AllowModify) != attempt.ProfileDigest {
		return Profile{}, ErrCallback
	}
	return profile, nil
}

func (h CallbackHandler) clientSecret(ctx context.Context, profile Profile) (string, error) {
	if profile.Kind != WebClient {
		return "", nil
	}
	secret, err := h.Secrets.ClientSecret(ctx, profile)
	if err != nil || strings.TrimSpace(secret) == "" {
		return "", ErrCallback
	}
	return secret, nil
}

func (h CallbackHandler) profileStillCurrent(ctx context.Context, owner string, attempt Attempt) bool {
	current, err := h.Attempts.Profiles.ResolveProfile(ctx, owner, attempt.ProfileID)
	return err == nil && current.Validate() == nil && profileDigestForAttempt(current, attempt.AllowSend, attempt.AllowModify) == attempt.ProfileDigest && h.Attempts.Now != nil && h.Attempts.Now().Before(attempt.ExpiresAt)
}

func grantedScopes(granted []string, attempt Attempt) ([]string, bool) {
	// Providers can return project-wide grants; retain only scopes requested by
	// this attempt's consent and require each privileged grant that was asked for.
	var scopes []string
	hasSend, hasModify := false, false
	for _, scope := range granted {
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
	return scopes, (!attempt.AllowSend || hasSend) && (!attempt.AllowModify || hasModify)
}
