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
	if v == nil || len(raw) == 0 || len(raw) > 64*1024 {
		return GoogleIdentity{}, ErrIDToken
	}
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return GoogleIdentity{}, ErrIDToken
	}
	data, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return GoogleIdentity{}, ErrIDToken
	}
	claims, err := strictClaims(data)
	if err != nil {
		return GoogleIdentity{}, ErrIDToken
	}
	var c struct {
		Issuer          string          `json:"iss"`
		Subject         string          `json:"sub"`
		Email           string          `json:"email"`
		EmailVerified   json.RawMessage `json:"email_verified"`
		Nonce           string          `json:"nonce"`
		AuthorizedParty string          `json:"azp"`
		IssuedAt        int64           `json:"iat"`
		ExpiresAt       int64           `json:"exp"`
	}
	if json.Unmarshal(claims, &c) != nil || c.Subject == "" || c.Subject != strings.TrimSpace(c.Subject) || strings.TrimSpace(c.Email) == "" || c.Email != strings.TrimSpace(c.Email) || !validToken(c.Nonce, 43, 43) || (c.AuthorizedParty != "" && c.AuthorizedParty != v.clientID) || c.IssuedAt <= 0 || c.IssuedAt > v.now().Unix() || c.ExpiresAt <= v.now().Unix() {
		return GoogleIdentity{}, ErrIDToken
	}
	verifiedEmail := string(c.EmailVerified) == "true" || string(c.EmailVerified) == `"true"`
	if !verifiedEmail {
		return GoogleIdentity{}, ErrIDToken
	}
	digest := sha256.Sum256([]byte(c.Nonce))
	if subtle.ConstantTimeCompare(digest[:], nonceDigest[:]) != 1 {
		return GoogleIdentity{}, ErrIDToken
	}
	verifier := v.issuers[c.Issuer]
	if verifier == nil {
		return GoogleIdentity{}, ErrIDToken
	}
	principal, err := verifier.Verify(ctx, raw)
	if err != nil || !principal.IsVerified() || principal.Subject != c.Subject || principal.Email != c.Email {
		return GoogleIdentity{}, ErrIDToken
	}
	return GoogleIdentity{Subject: c.Subject, Email: c.Email}, nil
}

// Reject duplicate and case-folded claim names before encoding/json can choose
// one interpretation while another verifier chooses another.
func strictClaims(data []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, ErrIDToken
	}
	var seen []string
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return nil, ErrIDToken
		}
		key, ok := token.(string)
		if !ok {
			return nil, ErrIDToken
		}
		for _, prior := range seen {
			if strings.EqualFold(prior, key) {
				return nil, ErrIDToken
			}
		}
		for _, canonical := range []string{"iss", "sub", "email", "email_verified", "nonce", "azp", "aud", "iat", "exp", "user_id"} {
			if key != canonical && strings.EqualFold(key, canonical) {
				return nil, ErrIDToken
			}
		}
		seen = append(seen, key)
		var value json.RawMessage
		if dec.Decode(&value) != nil {
			return nil, ErrIDToken
		}
	}
	tok, err = dec.Token()
	if err != nil || tok != json.Delim('}') {
		return nil, ErrIDToken
	}
	if _, err = dec.Token(); err != io.EOF {
		return nil, ErrIDToken
	}
	return data, nil
}
