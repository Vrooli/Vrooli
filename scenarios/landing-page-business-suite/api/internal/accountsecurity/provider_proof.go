package accountsecurity

import (
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// ProviderTrust comes from the server's configured issuer and trusted key
// snapshot. Never derive the issuer, audience or key source from a callback.
type ProviderTrust struct {
	Issuer, ClientID string
	Keys             map[string]*rsa.PublicKey
}

func (p ProviderTrust) configured() bool { return p.linkable() && len(p.Keys) > 0 }

// linkable reports whether a provider's issuer and audience are well formed
// enough to begin a link. Keys are required to verify a proof, not to start
// the browser round trip, so an OpenID provider need not have fetched its key
// set yet and a userinfo provider never will.
func (p ProviderTrust) linkable() bool {
	u, err := url.Parse(p.Issuer)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil &&
		!strings.ContainsAny(p.Issuer, "?#") && len(p.Issuer) <= 1024 && strings.TrimSpace(p.ClientID) != ""
}

// Only a successfully verified ID token can construct a usable subject.
// Do not retain the token, email or profile data.
type VerifiedSubject struct {
	issuer, subject, audience string
	nonceHash                 [32]byte
	expires                   time.Time
}

type providerClaims struct {
	jwt.RegisteredClaims
	Nonce           string `json:"nonce"`
	AuthorizedParty string `json:"azp"`
}

// VerifyProviderSubject accepts one audience and the nonce expected by the
// initiating server flow. A successful check alone does not issue a session.
func (s *Service) VerifyProviderSubject(p ProviderTrust, raw, nonce string) (VerifiedSubject, error) {
	var zero VerifiedSubject
	if !p.configured() || len(nonce) < 16 || len(raw) > 16384 {
		return zero, ErrSubjectUnavailable
	}
	var claims providerClaims
	token, err := jwt.ParseWithClaims(raw, &claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		key := p.Keys[kid]
		if kid == "" || key == nil || key.N == nil || key.N.BitLen() < 2048 || t.Header["crit"] != nil {
			return nil, ErrSubjectUnavailable
		}
		return key, nil
	}, jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer(p.Issuer), jwt.WithAudience(p.ClientID),
		jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithTimeFunc(s.now), jwt.WithStrictDecoding())
	if err != nil || !token.Valid || claims.IssuedAt == nil || len(claims.Audience) != 1 ||
		(claims.AuthorizedParty != "" && claims.AuthorizedParty != p.ClientID) ||
		subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(nonce)) != 1 ||
		len(claims.Subject) == 0 || !validSubject(claims.Subject) {
		return zero, ErrSubjectUnavailable
	}
	return VerifiedSubject{issuer: p.Issuer, subject: claims.Subject, audience: p.ClientID, nonceHash: sha256.Sum256([]byte(nonce)), expires: claims.ExpiresAt.Time}, nil
}
