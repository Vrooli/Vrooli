package googleauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"golang.org/x/oauth2"
)

// Attempt contains no authorization code, state, nonce, verifier, or token.
// SecretRef points to credential authority, not to a file or plaintext value.
type Attempt struct {
	ID, Owner, ProfileID, SecretRef         string
	StateDigest, NonceDigest, ProfileDigest [32]byte
	ExpiresAt                               time.Time
	AllowSend, AllowModify                  bool
}

// Attempts must atomically claim an unexpired, pending state digest exactly
// once. Implementations must persist the claim before returning it.
type Attempts interface {
	Create(context.Context, Attempt) error
	Claim(context.Context, [32]byte, string, time.Time) (Attempt, error)
}

// VerifierVault uses the credential authority; implementations must never log
// the verifier or store it in ordinary attempt metadata.
type VerifierVault interface {
	Store(context.Context, string, string) (string, error)
	Delete(context.Context, string) error
}

type AttemptManager struct {
	Attempts Attempts
	Vault    VerifierVault
	Profiles ProfileResolver
	Now      func() time.Time
}

// ProfileResolver returns the current profile owned by the attempt's verified
// owner, including Credential Authority's current secret version.
type ProfileResolver interface {
	ResolveProfile(context.Context, string, string) (Profile, error)
}

type StartResult struct {
	AttemptID, AuthorizationURL string
	ExpiresAt                   time.Time
}

var ErrAttemptUnavailable = errors.New("authorization attempt unavailable")

// StartWithPermissions binds each independently selected permission and
// reauthorization intent to a short-lived attempt for the verified owner.
func (m AttemptManager) StartWithPermissions(ctx context.Context, owner, profileID string, send, modify, reauthorize bool) (StartResult, error) {
	return m.start(ctx, owner, profileID, consentIntent{send: send, modify: modify, reauthorize: reauthorize})
}

func (m AttemptManager) start(ctx context.Context, owner, profileID string, intent consentIntent) (StartResult, error) {
	if !m.readyToStart(owner, profileID) {
		return StartResult{}, ErrAttemptUnavailable
	}
	profile, err := m.startProfile(ctx, owner, profileID)
	if err != nil {
		return StartResult{}, err
	}
	material, err := buildAttemptMaterial(profile, intent)
	if err != nil {
		return StartResult{}, err
	}
	ref, err := m.storeVerifier(ctx, material)
	if err != nil {
		return StartResult{}, err
	}
	attempt := m.newAttempt(owner, profileID, profile, material, ref, intent)
	if err := m.persistAttempt(ctx, attempt, ref); err != nil {
		return StartResult{}, err
	}
	return StartResult{AttemptID: attempt.ID, AuthorizationURL: material.authorizationURL, ExpiresAt: attempt.ExpiresAt}, nil
}

type attemptMaterial struct {
	id, state, nonce, verifier, authorizationURL string
}

func (m AttemptManager) readyToStart(owner, profileID string) bool {
	return owner != "" && profileID != "" && m.Attempts != nil && m.Vault != nil && m.Profiles != nil && m.Now != nil
}

func (m AttemptManager) startProfile(ctx context.Context, owner, profileID string) (Profile, error) {
	profile, err := m.Profiles.ResolveProfile(ctx, owner, profileID)
	if err != nil {
		return Profile{}, ErrAttemptUnavailable
	}
	if err := profile.Validate(); err != nil {
		return Profile{}, err
	}
	return profile, nil
}

func buildAttemptMaterial(profile Profile, intent consentIntent) (attemptMaterial, error) {
	id, err := randomToken()
	if err != nil {
		return attemptMaterial{}, err
	}
	state, err := randomToken()
	if err != nil {
		return attemptMaterial{}, err
	}
	nonce, err := randomToken()
	if err != nil {
		return attemptMaterial{}, err
	}
	verifier := oauth2.GenerateVerifier()
	url, err := authorizationURL(profile, state, nonce, verifier, intent)
	if err != nil {
		return attemptMaterial{}, err
	}
	return attemptMaterial{id: id, state: state, nonce: nonce, verifier: verifier, authorizationURL: url}, nil
}

func (m AttemptManager) storeVerifier(ctx context.Context, material attemptMaterial) (string, error) {
	ref, err := m.Vault.Store(ctx, material.id, material.verifier)
	if err == nil && ref != "" {
		return ref, nil
	}
	if ref != "" {
		if cleanupErr := m.Vault.Delete(ctx, ref); cleanupErr != nil {
			return "", fmt.Errorf("%w: verifier cleanup failed", ErrAttemptUnavailable)
		}
	}
	return "", ErrAttemptUnavailable
}

func (m AttemptManager) newAttempt(owner, profileID string, profile Profile, material attemptMaterial, ref string, intent consentIntent) Attempt {
	return Attempt{
		ID: material.id, Owner: owner, ProfileID: profileID, SecretRef: ref,
		StateDigest: sha256.Sum256([]byte(material.state)), NonceDigest: sha256.Sum256([]byte(material.nonce)),
		ProfileDigest: profileDigestForAttempt(profile, intent.send, intent.modify),
		ExpiresAt:     m.Now().UTC().Add(10 * time.Minute),
	}
}

func (m AttemptManager) persistAttempt(ctx context.Context, attempt Attempt, ref string) error {
	if err := m.Attempts.Create(ctx, attempt); err != nil {
		if cleanupErr := m.Vault.Delete(ctx, ref); cleanupErr != nil {
			return fmt.Errorf("%w: attempt creation and verifier cleanup failed", ErrAttemptUnavailable)
		}
		return ErrAttemptUnavailable
	}
	return nil
}

// ClaimCallback rejects malformed state before asking the durable store to
// claim it. Claiming is not proof of Google identity or delivery of a token.
func (m AttemptManager) ClaimCallback(ctx context.Context, owner, state string) (Attempt, error) {
	if !m.readyToClaim(owner, state) {
		return Attempt{}, ErrAttemptUnavailable
	}
	a, err := m.Attempts.Claim(ctx, sha256.Sum256([]byte(state)), owner, m.Now().UTC())
	if err != nil {
		return Attempt{}, ErrAttemptUnavailable
	}
	if err := m.validateClaimedProfile(ctx, &a); err != nil {
		if cleanupErr := m.deleteClaimedVerifier(ctx, a.SecretRef); cleanupErr != nil {
			return Attempt{}, cleanupErr
		}
		return Attempt{}, ErrAttemptUnavailable
	}
	return a, nil
}

func (m AttemptManager) readyToClaim(owner, state string) bool {
	return m.Attempts != nil && m.Profiles != nil && m.Vault != nil && m.Now != nil && owner != "" && validToken(state, 43, 43)
}

func (m AttemptManager) validateClaimedProfile(ctx context.Context, attempt *Attempt) error {
	profile, err := m.Profiles.ResolveProfile(ctx, attempt.Owner, attempt.ProfileID)
	if err != nil || profile.Validate() != nil || !setAttemptIntent(attempt, profile) {
		return ErrAttemptUnavailable
	}
	return nil
}

func (m AttemptManager) deleteClaimedVerifier(ctx context.Context, ref string) error {
	if err := m.Vault.Delete(ctx, ref); err != nil {
		return fmt.Errorf("%w: verifier cleanup failed", ErrAttemptUnavailable)
	}
	return nil
}

func profileDigest(profile Profile) [32]byte {
	// Profile has only fixed string fields; JSON encoding is deterministic here.
	data, _ := json.Marshal(profile)
	return sha256.Sum256(data)
}

// Read-only digests retain the original encoding. Send intent is domain
// separated so legacy attempts cannot acquire permission by default.
func profileDigestForAttempt(profile Profile, allowSend, allowModify bool) [32]byte {
	if allowModify {
		data, _ := json.Marshal(struct {
			Purpose string
			Profile Profile
			Send    bool
		}{"gmail-read-and-modify-v1", profile, allowSend})
		return sha256.Sum256(data)
	}
	if !allowSend {
		return profileDigest(profile)
	}
	data, _ := json.Marshal(struct {
		Purpose string
		Profile Profile
	}{"gmail-read-and-send-v1", profile})
	return sha256.Sum256(data)
}

func setAttemptIntent(a *Attempt, profile Profile) bool {
	for _, intent := range [...]struct{ send, modify bool }{
		{false, false}, {true, false}, {false, true}, {true, true},
	} {
		if a.ProfileDigest == profileDigestForAttempt(profile, intent.send, intent.modify) {
			a.AllowSend, a.AllowModify = intent.send, intent.modify
			return true
		}
	}
	return false
}

func randomToken() (string, error) {
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", ErrAttemptUnavailable
	}
	return base64.RawURLEncoding.EncodeToString(value[:]), nil
}
