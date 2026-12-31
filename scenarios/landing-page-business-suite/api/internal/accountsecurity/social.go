package accountsecurity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	admin "landing-page-business-suite-api/internal/administration"
)

// Errors the HTTP layer maps to a clear, non-dead-end response.
var (
	// ErrReauthRequired means the signed-in customer must prove their identity
	// again before a provider can be linked to the account.
	ErrReauthRequired = errors.New("recent reauthentication is required")
	// ErrProviderUnconfigured means the operator has not supplied this
	// provider's client id and secret.
	ErrProviderUnconfigured = errors.New("identity provider is not configured")
	// ErrProviderNotLinked means a verified provider subject is not yet linked
	// to a customer account. No account is created for it.
	ErrProviderNotLinked = errors.New("identity provider is not linked to an account")
	// ErrAttemptInvalid means the callback did not match a live, single-use
	// authorization attempt.
	ErrAttemptInvalid = errors.New("provider authorization attempt is not valid")
)

// attemptStore is the narrow persistence seam for one-time provider attempts.
// It is satisfied by the same database handle the rest of the flow uses.
type attemptStore interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// CredentialResolver resolves a declared credential-authority field to its
// value. It reports ok=false for a field the operator has not provisioned, so
// an unconfigured provider is simply unavailable rather than a failure.
type CredentialResolver func(ctx context.Context, field string) (string, bool)

// LinkTarget describes an authenticated customer linking a provider.
type LinkTarget struct {
	UserID    string
	SessionID string
	AccountID string
}

// StartResult carries the browser redirect and the attempt binding the caller
// must place in a same-site cookie.
type StartResult struct {
	AuthorizeURL string
	State        string
}

// Completion is the outcome of a verified callback.
type Completion struct {
	// Session is set when the callback signed an existing customer in.
	Session *admin.TokenPair
	// Linked is true when an authenticated customer linked the provider.
	Linked bool
	// ReturnPath is the validated in-app path to resume at.
	ReturnPath string
}

// ProviderStatus reports one provider's availability to the UI.
type ProviderStatus struct {
	Key         string `json:"key"`
	DisplayName string `json:"display_name"`
	Configured  bool   `json:"configured"`
}

// SocialOptions composes the provider flow from explicit inputs. Nothing here
// reads the environment or a live provider.
type SocialOptions struct {
	Service       *Service
	Auth          *admin.UserAuthService
	Store         attemptStore
	Providers     []Provider
	HTTP          HTTPDoer
	Credentials   CredentialResolver
	PublicBaseURL string
	AttemptTTL    time.Duration
	Now           func() time.Time
}

// SocialSignIn implements the single provider-agnostic authorize -> callback ->
// link/session flow. Every provider-specific value comes from the Provider
// catalog; every credential comes from the authority.
type SocialSignIn struct {
	service           *Service
	auth              *admin.UserAuthService
	store             attemptStore
	providers         []Provider
	oauth             *OAuthClient
	jwks              *jwksCache
	resolveCredential CredentialResolver
	publicBaseURL     string
	attemptTTL        time.Duration
	now               func() time.Time
}

func NewSocialSignIn(opts SocialOptions) *SocialSignIn {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	providers := opts.Providers
	if len(providers) == 0 {
		providers = DefaultProviders()
	}
	ttl := opts.AttemptTTL
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	return &SocialSignIn{
		service:           opts.Service,
		auth:              opts.Auth,
		store:             opts.Store,
		providers:         providers,
		oauth:             &OAuthClient{HTTP: opts.HTTP},
		jwks:              newJWKSCache(opts.HTTP, now),
		resolveCredential: opts.Credentials,
		publicBaseURL:     strings.TrimRight(opts.PublicBaseURL, "/"),
		attemptTTL:        ttl,
		now:               now,
	}
}

// Providers reports every declared provider and whether its credentials are
// provisioned. The UI shows a provider only when it is configured.
func (s *SocialSignIn) Providers(ctx context.Context) []ProviderStatus {
	statuses := make([]ProviderStatus, 0, len(s.providers))
	for _, provider := range s.providers {
		_, _, credentialsReady := s.providerCredentials(ctx, provider)
		// A provider is offered only when both its credentials and the public
		// callback origin exist, so a button never leads to a broken flow.
		statuses = append(statuses, ProviderStatus{Key: provider.Key, DisplayName: provider.DisplayName, Configured: credentialsReady && s.publicBaseURL != ""})
	}
	return statuses
}

// Start creates a single-use authorization attempt and returns the provider
// redirect. For a link it also records the nonce the existing seam expects; for
// a sign-in it generates one.
func (s *SocialSignIn) Start(ctx context.Context, providerKey, returnPath string, link *LinkTarget) (StartResult, error) {
	provider, ok := providerByKey(s.providers, providerKey)
	if !ok {
		return StartResult{}, ErrProviderUnconfigured
	}
	clientID, _, configured := s.providerCredentials(ctx, provider)
	if !configured || s.publicBaseURL == "" {
		return StartResult{}, ErrProviderUnconfigured
	}

	nonce := randomToken()
	if link != nil {
		if s.service == nil {
			return StartResult{}, ErrReauthRequired
		}
		if recent, recentErr := s.service.IsRecent(ctx, link.UserID, link.SessionID); recentErr != nil || !recent {
			return StartResult{}, ErrReauthRequired
		}
		begun, err := s.service.BeginProviderLink(ctx, link.UserID, link.SessionID, link.AccountID, ProviderTrust{Issuer: provider.Issuer, ClientID: clientID})
		if errors.Is(err, ErrSubjectUnavailable) {
			return StartResult{}, ErrReauthRequired
		}
		if err != nil {
			return StartResult{}, err
		}
		nonce = begun
	}

	state := randomToken()
	verifier := randomToken()
	redirectURI := provider.redirectURI(s.publicBaseURL)
	authorizeURL, err := s.oauth.AuthorizationURL(provider, clientID, redirectURI, state, nonce, pkceChallenge(verifier))
	if err != nil {
		return StartResult{}, err
	}

	linkUser, linkSession, linkAccount := sql.NullString{}, sql.NullString{}, sql.NullString{}
	if link != nil {
		linkUser = sql.NullString{String: link.UserID, Valid: true}
		linkSession = sql.NullString{String: link.SessionID, Valid: true}
		linkAccount = sql.NullString{String: link.AccountID, Valid: true}
	}
	if _, err := s.store.ExecContext(ctx, `
		INSERT INTO customer_provider_auth_attempts
			(state_hash, provider, issuer, audience, nonce, code_verifier, redirect_uri, binding_hash,
			 link_user_id, link_session_id, link_business_account_id, return_path, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		sha256Hex(state), provider.Key, provider.Issuer, clientID, nonce, verifier, redirectURI, sha256Hex(state),
		linkUser, linkSession, linkAccount, returnPath, s.now().UTC().Add(s.attemptTTL)); err != nil {
		return StartResult{}, err
	}
	return StartResult{AuthorizeURL: authorizeURL, State: state}, nil
}

// Complete consumes the single-use attempt, verifies the provider subject, and
// either links it to the signed-in customer or signs a linked customer in. A
// verified subject that is not linked is refused; no account is provisioned.
func (s *SocialSignIn) Complete(ctx context.Context, providerKey, state, code, binding, ipAddress, userAgent string) (Completion, error) {
	provider, ok := providerByKey(s.providers, providerKey)
	if !ok {
		return Completion{}, ErrProviderUnconfigured
	}
	clientID, clientSecret, configured := s.providerCredentials(ctx, provider)
	if !configured {
		return Completion{}, ErrProviderUnconfigured
	}
	if len(state) < 16 || len(code) == 0 || len(code) > 4096 {
		return Completion{}, ErrAttemptInvalid
	}
	now := s.now().UTC()
	var issuer, audience, nonce, verifier, redirectURI, bindingHash, returnPath string
	var linkUser, linkSession, linkAccount sql.NullString
	err := s.store.QueryRowContext(ctx, `
		DELETE FROM customer_provider_auth_attempts
		WHERE state_hash = $1 AND provider = $2 AND expires_at > $3
		RETURNING issuer, audience, nonce, code_verifier, redirect_uri, binding_hash,
			link_user_id, link_session_id, link_business_account_id, return_path`,
		sha256Hex(state), provider.Key, now).Scan(&issuer, &audience, &nonce, &verifier, &redirectURI, &bindingHash, &linkUser, &linkSession, &linkAccount, &returnPath)
	if errors.Is(err, sql.ErrNoRows) {
		return Completion{}, ErrAttemptInvalid
	}
	if err != nil {
		return Completion{}, err
	}
	// The attempt cookie binds the callback to the browser that started it,
	// which stops a login-CSRF callback from a different browser.
	if subtle.ConstantTimeCompare([]byte(bindingHash), []byte(sha256Hex(binding))) != 1 {
		return Completion{}, ErrAttemptInvalid
	}

	token, err := s.oauth.Exchange(ctx, provider, clientID, clientSecret, code, redirectURI, verifier)
	if err != nil {
		return Completion{}, err
	}
	subject, err := s.verifySubject(ctx, provider, issuer, audience, nonce, token, now)
	if err != nil {
		return Completion{}, err
	}

	completion := Completion{ReturnPath: returnPath}
	if linkUser.Valid && linkSession.Valid && linkAccount.Valid {
		if err := s.service.LinkVerifiedSubject(ctx, linkUser.String, linkSession.String, linkAccount.String, subject); err != nil {
			return Completion{}, err
		}
		completion.Linked = true
		return completion, nil
	}

	userID, err := s.service.ResolveVerifiedCustomer(ctx, subject)
	if errors.Is(err, ErrSubjectUnavailable) {
		return Completion{}, ErrProviderNotLinked
	}
	if err != nil {
		return Completion{}, err
	}
	user, err := s.auth.GetUserByID(ctx, userID)
	if err != nil || user == nil {
		return Completion{}, ErrProviderNotLinked
	}
	pair, err := s.auth.CreateSessionWithMetadata(ctx, user, ipAddress, userAgent, "provider:"+provider.Key, now)
	if err != nil {
		return Completion{}, err
	}
	completion.Session = pair
	return completion, nil
}

// verifySubject produces a usable subject from either a signed ID token (OIDC
// providers) or an authenticated profile call (userinfo providers).
func (s *SocialSignIn) verifySubject(ctx context.Context, provider Provider, issuer, audience, nonce string, token OAuthToken, now time.Time) (VerifiedSubject, error) {
	if provider.JWKSURL != "" {
		keys, err := s.jwks.keys(ctx, provider)
		if err != nil {
			return VerifiedSubject{}, err
		}
		subject, err := s.service.VerifyProviderSubject(ProviderTrust{Issuer: issuer, ClientID: audience, Keys: keys}, token.IDToken, nonce)
		if err != nil {
			return VerifiedSubject{}, ErrAttemptInvalid
		}
		return subject, nil
	}
	raw, err := s.oauth.UserInfoSubject(ctx, provider, token.AccessToken)
	if err != nil {
		return VerifiedSubject{}, err
	}
	subject, err := verifiedSubjectFromUserInfo(issuer, audience, raw, nonce, now.Add(s.attemptTTL))
	if err != nil {
		return VerifiedSubject{}, ErrAttemptInvalid
	}
	return subject, nil
}

// PurgeAttempts removes abandoned authorization attempts.
func (s *SocialSignIn) PurgeAttempts(ctx context.Context) (int64, error) {
	result, err := s.store.ExecContext(ctx, `DELETE FROM customer_provider_auth_attempts WHERE expires_at <= $1`, s.now().UTC())
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *SocialSignIn) providerCredentials(ctx context.Context, provider Provider) (string, string, bool) {
	if s.resolveCredential == nil {
		return "", "", false
	}
	clientID, ok := s.resolveCredential(ctx, provider.ClientIDField)
	if !ok || strings.TrimSpace(clientID) == "" {
		return "", "", false
	}
	clientSecret, ok := s.resolveCredential(ctx, provider.ClientSecretField)
	if !ok || strings.TrimSpace(clientSecret) == "" {
		return "", "", false
	}
	return strings.TrimSpace(clientID), strings.TrimSpace(clientSecret), true
}

func randomToken() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic("crypto/rand is unavailable: " + err.Error())
	}
	return hex.EncodeToString(buf)
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func sha256Hex(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
