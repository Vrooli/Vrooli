package googleauth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

const googleJWKS = "https://www.googleapis.com/oauth2/v3/certs"

var ErrIDToken = errors.New("Google identity token verification failed")

type (
	GoogleIdentity   struct{ Subject, Email string }
	GoogleIDVerifier struct {
		clientID string
		now      func() time.Time
		issuers  map[string]*authn.JWTVerifier
	}
)

// GoogleVerifierFactory retains verifier key caches by configured client ID.
type GoogleVerifierFactory struct {
	Transport http.RoundTripper
	Now       func() time.Time
	mu        sync.Mutex
	verifiers map[string]*GoogleIDVerifier
}

func (f *GoogleVerifierFactory) ForClient(clientID string) (IdentityVerifier, error) {
	if f == nil {
		return nil, ErrIDToken
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if v := f.verifiers[clientID]; v != nil {
		return v, nil
	}
	v, err := NewGoogleIDVerifier(clientID, f.Transport, f.Now)
	if err != nil {
		return nil, err
	}
	if f.verifiers == nil {
		f.verifiers = make(map[string]*GoogleIDVerifier)
	}
	f.verifiers[clientID] = v
	return v, nil
}

// NewGoogleIDVerifier uses api-core's RS256/JWKS verifier with fixed Google
// endpoints. The transport must not forward credentials or retry requests.
// The verified subject is Google's stable account identifier; email is only
// profile information and is not proof of ownership of third-party domains.
func NewGoogleIDVerifier(clientID string, transport http.RoundTripper, now func() time.Time) (*GoogleIDVerifier, error) {
	if clientID == "" || clientID != strings.TrimSpace(clientID) || transport == nil || now == nil {
		return nil, ErrIDToken
	}
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	v := &GoogleIDVerifier{clientID: clientID, now: now, issuers: map[string]*authn.JWTVerifier{}}
	for _, issuer := range []string{"https://accounts.google.com", "accounts.google.com"} {
		v.issuers[issuer] = authn.NewJWTVerifier(authn.JWTConfig{Source: identity.AuthSource("google_oidc"), Issuer: issuer, Audience: clientID, ExclusiveAudience: true, JWKSURL: googleJWKS, Client: client, Now: now, CacheTTL: 5 * time.Minute, StaleGrace: time.Nanosecond})
	}
	return v, nil
}

// Verify validates signature, issuer, exclusive client audience, expiry,
// verified email and the hash of the original nonce. It never establishes a
// session or grants Mail access. Caller must also bind it to a claimed attempt.
func (v *GoogleIDVerifier) Verify(ctx context.Context, raw string, nonceDigest [32]byte) (GoogleIdentity, error) {
	claims, err := identityTokenClaimsFrom(raw)
	if err != nil || !validIdentityTokenClaims(v, claims, nonceDigest) {
		return GoogleIdentity{}, ErrIDToken
	}
	verifier := v.issuers[claims.Issuer]
	if verifier == nil {
		return GoogleIdentity{}, ErrIDToken
	}
	principal, err := verifier.Verify(ctx, raw)
	if err != nil || !principal.IsVerified() || principal.Subject != claims.Subject || principal.Email != claims.Email {
		return GoogleIdentity{}, ErrIDToken
	}
	return GoogleIdentity{Subject: claims.Subject, Email: claims.Email}, nil
}

type idTokenClaims struct {
	Issuer          string          `json:"iss"`
	Subject         string          `json:"sub"`
	Email           string          `json:"email"`
	EmailVerified   json.RawMessage `json:"email_verified"`
	Nonce           string          `json:"nonce"`
	AuthorizedParty string          `json:"azp"`
	IssuedAt        int64           `json:"iat"`
	ExpiresAt       int64           `json:"exp"`
}

func identityTokenClaimsFrom(raw string) (idTokenClaims, error) {
	if len(raw) == 0 || len(raw) > 64*1024 {
		return idTokenClaims{}, ErrIDToken
	}
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return idTokenClaims{}, ErrIDToken
	}
	data, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return idTokenClaims{}, ErrIDToken
	}
	strict, err := strictClaims(data)
	if err != nil {
		return idTokenClaims{}, ErrIDToken
	}
	var claims idTokenClaims
	if json.Unmarshal(strict, &claims) != nil {
		return idTokenClaims{}, ErrIDToken
	}
	return claims, nil
}

func validIdentityTokenClaims(v *GoogleIDVerifier, claims idTokenClaims, nonceDigest [32]byte) bool {
	return v != nil && validIdentityClaimFields(v, claims) && verifiedIdentityEmail(claims.EmailVerified) &&
		identityNonceMatches(claims.Nonce, nonceDigest)
}

func validIdentityClaimFields(v *GoogleIDVerifier, claims idTokenClaims) bool {
	return v != nil && validIdentityProfileClaims(claims) && validIdentityTimeClaims(v, claims)
}

func validIdentityProfileClaims(claims idTokenClaims) bool {
	if claims.Subject == "" || claims.Subject != strings.TrimSpace(claims.Subject) ||
		strings.TrimSpace(claims.Email) == "" || claims.Email != strings.TrimSpace(claims.Email) {
		return false
	}
	return validToken(claims.Nonce, 43, 43)
}

func validIdentityTimeClaims(v *GoogleIDVerifier, claims idTokenClaims) bool {
	return (claims.AuthorizedParty == "" || claims.AuthorizedParty == v.clientID) &&
		claims.IssuedAt > 0 && claims.IssuedAt <= v.now().Unix() && claims.ExpiresAt > v.now().Unix()
}

func verifiedIdentityEmail(value json.RawMessage) bool {
	return string(value) == "true" || string(value) == `"true"`
}

func identityNonceMatches(nonce string, expected [32]byte) bool {
	digest := sha256.Sum256([]byte(nonce))
	return subtle.ConstantTimeCompare(digest[:], expected[:]) == 1
}

// Reject duplicate and case-folded claim names before encoding/json can choose
// one interpretation while another verifier chooses another.
func strictClaims(data []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if !claimObjectStart(dec) {
		return nil, ErrIDToken
	}
	seen := map[string]struct{}{}
	for dec.More() {
		if !decodeStrictClaim(dec, seen) {
			return nil, ErrIDToken
		}
	}
	if !claimObjectEnd(dec) {
		return nil, ErrIDToken
	}
	return data, nil
}

func claimObjectStart(dec *json.Decoder) bool {
	token, err := dec.Token()
	return err == nil && token == json.Delim('{')
}

func decodeStrictClaim(dec *json.Decoder, seen map[string]struct{}) bool {
	token, err := dec.Token()
	if err != nil {
		return false
	}
	key, ok := token.(string)
	if !ok || !validStrictClaimKey(key, seen) {
		return false
	}
	var value json.RawMessage
	return dec.Decode(&value) == nil
}

func validStrictClaimKey(key string, seen map[string]struct{}) bool {
	folded := strings.ToLower(key)
	if _, duplicate := seen[folded]; duplicate || !canonicalClaimSpelling(key) {
		return false
	}
	seen[folded] = struct{}{}
	return true
}

func canonicalClaimSpelling(key string) bool {
	for _, canonical := range []string{"iss", "sub", "email", "email_verified", "nonce", "azp", "aud", "iat", "exp", "user_id"} {
		if strings.EqualFold(key, canonical) {
			return key == canonical
		}
	}
	return true
}

func claimObjectEnd(dec *json.Decoder) bool {
	token, err := dec.Token()
	if err != nil || token != json.Delim('}') {
		return false
	}
	_, err = dec.Token()
	return err == io.EOF
}
