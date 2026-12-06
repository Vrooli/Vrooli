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

// Start binds a short-lived authorization attempt to a verified owner chosen
// by the trusted ingress. The caller must not pass an unverified request field.
func (m AttemptManager) Start(ctx context.Context, owner, profileID string) (StartResult, error) {
	return m.start(ctx, owner, profileID, false, false)
}

// StartWithSend records a distinct send-consent commitment in the profile digest.
func (m AttemptManager) StartWithSend(ctx context.Context, owner, profileID string) (StartResult, error) {
	return m.start(ctx, owner, profileID, true, false)
}

// Reauthorize asks Google to show consent again, without changing the scopes
// selected by the owner for this particular attempt.
func (m AttemptManager) Reauthorize(ctx context.Context, owner, profileID string, allowSend bool) (StartResult, error) {
	return m.start(ctx, owner, profileID, allowSend, true)
}

// StartWithPermissions binds both independently selected permissions to the attempt.
func (m AttemptManager) StartWithPermissions(ctx context.Context, owner, profileID string, send, modify, reauthorize bool) (StartResult, error) {
	return m.start(ctx, owner, profileID, send, reauthorize, modify)
}
func (m AttemptManager) start(ctx context.Context, owner, profileID string, allowSend, reauthorize bool, modify ...bool) (StartResult, error) {
	if owner == "" || profileID == "" || m.Attempts == nil || m.Vault == nil || m.Profiles == nil || m.Now == nil {
		return StartResult{}, ErrAttemptUnavailable
	}
	allowModify := len(modify) > 0 && modify[0]
	profile, err := m.Profiles.ResolveProfile(ctx, owner, profileID)
	if err != nil {
		return StartResult{}, ErrAttemptUnavailable
	}
	if err := profile.Validate(); err != nil {
		return StartResult{}, err
	}
	id, err := randomToken()
	if err != nil {
		return StartResult{}, err
	}
	state, err := randomToken()
	if err != nil {
		return StartResult{}, err
	}
	nonce, err := randomToken()
	if err != nil {
		return StartResult{}, err
	}
	verifier := oauth2.GenerateVerifier()
	authorizationURL, err := authorizationURL(profile, state, nonce, verifier, allowSend, reauthorize, allowModify)
	if err != nil {
		return StartResult{}, err
	}
	ref, err := m.Vault.Store(ctx, id, verifier)
	if err != nil || ref == "" {
		if ref != "" {
			if cleanupErr := m.Vault.Delete(ctx, ref); cleanupErr != nil {
				return StartResult{}, fmt.Errorf("%w: verifier cleanup failed", ErrAttemptUnavailable)
			}
		}
		return StartResult{}, ErrAttemptUnavailable
	}
	attempt := Attempt{ID: id, Owner: owner, ProfileID: profileID, SecretRef: ref, StateDigest: sha256.Sum256([]byte(state)), NonceDigest: sha256.Sum256([]byte(nonce)), ProfileDigest: profileDigestForAttempt(profile, allowSend, allowModify), ExpiresAt: m.Now().UTC().Add(10 * time.Minute)}
	if err := m.Attempts.Create(ctx, attempt); err != nil {
		if cleanupErr := m.Vault.Delete(ctx, ref); cleanupErr != nil {
			return StartResult{}, fmt.Errorf("%w: attempt creation and verifier cleanup failed", ErrAttemptUnavailable)
		}
		return StartResult{}, ErrAttemptUnavailable
	}
	return StartResult{AttemptID: id, AuthorizationURL: authorizationURL, ExpiresAt: attempt.ExpiresAt}, nil
}

// ClaimCallback rejects malformed state before asking the durable store to
// claim it. Claiming is not proof of Google identity or delivery of a token.
func (m AttemptManager) ClaimCallback(ctx context.Context, owner, state string) (Attempt, error) {
	if m.Attempts == nil || m.Profiles == nil || m.Vault == nil || m.Now == nil || owner == "" || !validToken(state, 43, 43) {
		return Attempt{}, ErrAttemptUnavailable
	}
	a, err := m.Attempts.Claim(ctx, sha256.Sum256([]byte(state)), owner, m.Now().UTC())
	if err != nil {
		return Attempt{}, ErrAttemptUnavailable
	}
	profile, err := m.Profiles.ResolveProfile(ctx, a.Owner, a.ProfileID)
	if err != nil || profile.Validate() != nil || !setAttemptIntent(&a, profile) {
		if cleanupErr := m.Vault.Delete(ctx, a.SecretRef); cleanupErr != nil {
			return Attempt{}, fmt.Errorf("%w: verifier cleanup failed", ErrAttemptUnavailable)
		}
		return Attempt{}, ErrAttemptUnavailable
	}
	return a, nil
}

func profileDigest(profile Profile) [32]byte {
	// Profile has only fixed string fields; JSON encoding is deterministic here.
	data, _ := json.Marshal(profile)
	return sha256.Sum256(data)
}

// Read-only digests retain the original encoding. Send intent is domain
// separated so legacy attempts cannot acquire permission by default.
func profileDigestForAttempt(profile Profile, allowSend bool, modify ...bool) [32]byte {
	if len(modify) > 0 && modify[0] {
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
	for _, send := range []bool{false, true} {
		if a.ProfileDigest == profileDigestForAttempt(profile, send, true) {
			a.AllowSend, a.AllowModify = send, true
			return true
		}
	}
	if a.ProfileDigest == profileDigestForAttempt(profile, false) {
		a.AllowSend = false
		return true
	}
	if a.ProfileDigest == profileDigestForAttempt(profile, true) {
		a.AllowSend = true
		return true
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
