package accounts

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"scenario-authenticator/internal/audit"
	"scenario-authenticator/internal/authcrypto"
	"scenario-authenticator/internal/authorization"
	"scenario-authenticator/internal/realm"
	"scenario-authenticator/internal/sessions"

	coreidentity "github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/serviceprincipal"
)

// Lockout defaults: after N consecutive failed logins, lock the account for a
// cooldown. The columns existed in the old schema but were never enforced.
const (
	defaultLockThreshold = 5
	defaultLockDuration  = 15 * time.Minute
)

// Service-level errors the Connect handler maps to codes. Login failures are
// deliberately indistinguishable (anti-enumeration): unknown account and wrong
// password both yield ErrInvalidCredentials with an identical message.
var (
	// ErrInvalidCredentials — unknown account or wrong password (UNAUTHENTICATED).
	ErrInvalidCredentials = errors.New("invalid email or password")
	// ErrAccountLocked — too many failed attempts (PERMISSION_DENIED).
	ErrAccountLocked = errors.New("account temporarily locked due to failed login attempts")
	ErrMFARequired   = errors.New("multi-factor authentication is required")
	ErrMFACode       = errors.New("multi-factor authentication code is invalid")
)

// InvalidInputError carries a validation message surfaced to the caller
// (INVALID_ARGUMENT). Used for malformed email / weak password / unknown realm
// on register.
type InvalidInputError struct{ Msg string }

func (e InvalidInputError) Error() string { return e.Msg }

// RequestMeta is the request-scoped context recorded on sessions + audit rows.
type RequestMeta struct {
	IP        string
	UserAgent string
}

// MFAProvider is the narrow boundary between password authentication and the
// authenticator-owned second-factor store. Login receives a challenge first;
// only VerifyLogin success allows the service to issue a full token pair.
type MFAProvider interface {
	Required(context.Context, string) (bool, error)
	Enrolled(context.Context, string) (bool, error)
	StartChallenge(context.Context, string) (string, time.Time, error)
	VerifyLogin(context.Context, string, string, string, string) (bool, error)
}

// AuthResult is the outcome of register/login: the account plus its issued
// token pair.
type AuthResult struct {
	Account         Account
	AccessToken     string
	RefreshToken    string
	AccessExpiresAt time.Time
	Audience        string
	MFARequired     bool
	MFAChallenge    string
}

// RegisterParams / LoginParams are the service inputs.
type RegisterParams struct {
	Email    string
	Password string
	Username string
	Realm    string
	Roles    []string
	Scopes   []string
	Resource string
}

type LoginParams struct {
	Email        string
	Password     string
	Realm        string
	TOTPCode     string
	RecoveryCode string
	MFAChallenge string
	Resource     string
}

// ValidatedToken is the result of a successful Validate.
type ValidatedToken struct {
	UserID      string
	Email       string
	Roles       []string
	Scopes      []string
	Realm       string
	ExpiresAt   time.Time
	Audience    string
	SessionID   string
	AuthVersion int64
	// PrincipalID is the target selected by an authorized management call. It
	// is empty for ordinary token validation and prevents transport handlers
	// from accidentally authorizing a different target.
	PrincipalID string
	// Methods is how the holder proved themselves.
	Methods []string
}

// Service orchestrates the account auth core over the persistence, crypto,
// hot-state, and audit seams.
type Service struct {
	repo              Repository
	signer            *authcrypto.Signer
	sessions          *sessions.Manager
	audit             audit.Logger
	authorization     *authorization.Service
	machineBindings   MachineBindingStore
	breakGlass        BreakGlassProvisioner
	breakGlassIssuer  BreakGlassIssuer
	mfa               MFAProvider
	clock             schedule.Clock
	host              Host
	lockThreshold     int
	lockDuration      time.Duration
	acceptedAudiences []string
	resourceAudiences map[string]string
	servicePrincipals map[string]ServicePrincipalProfile
	declarations      func() []serviceprincipal.Declaration
	unattendedOff     bool
	serviceCustody    ServiceCredentialCustodian
	exchangeLimits    ExchangeLimits
	humanAssertion    HumanAssertionVerifier
}

// HumanAssertionVerifier verifies a non-account human proof (a Cloudflare Access
// assertion) and returns the verified principal after any explicit shared owner
// binding is applied. It lets MintSessionDelegation attribute a tunnel operator
// who authenticated via Cloudflare Access rather than an account bearer. An
// implementation returns ok=false for any missing/invalid/non-human proof.
type HumanAssertionVerifier interface {
	VerifyHuman(ctx context.Context, rawAssertion string) (coreidentity.Principal, bool)
}

// ServiceConfig configures a Service. Zero lockout fields fall back to defaults.
type ServiceConfig struct {
	Repo             Repository
	Signer           *authcrypto.Signer
	Sessions         *sessions.Manager
	Audit            audit.Logger
	Authorization    *authorization.Service
	MachineBindings  MachineBindingStore
	BreakGlass       BreakGlassProvisioner
	BreakGlassIssuer BreakGlassIssuer
	MFA              MFAProvider
	Clock            schedule.Clock
	// Host overrides which computer this is. Zero means the one it runs on.
	Host          Host
	LockThreshold int
	LockDuration  time.Duration
	// AcceptedAudiences is a temporary verification-only audience migration set.
	AcceptedAudiences []string
	// ResourceAudiences maps a registered resource id to its audience. Empty
	// resource requests retain the default realm audience.
	ResourceAudiences map[string]string
	// ServicePrincipals is the operator-owned service-principal profile set.
	ServicePrincipals []ServicePrincipalProfile
	// Declarations is what the tree declares, and UnattendedOff the operator's
	// switch against issuing any of it without a password.
	Declarations  func() []serviceprincipal.Declaration
	UnattendedOff bool
	// ServiceCustody stores issued service-principal credentials.
	ServiceCustody ServiceCredentialCustodian
	ExchangeLimits ExchangeLimits
	// HumanAssertion optionally verifies a Cloudflare Access assertion as human
	// proof for MintSessionDelegation. Nil disables the Cf-Access mint path (the
	// account-bearer path still works).
	HumanAssertion HumanAssertionVerifier
}

// NewService constructs the orchestrator.
func NewService(cfg ServiceConfig) *Service {
	if cfg.Clock == nil {
		cfg.Clock = schedule.System()
	}
	if cfg.LockThreshold <= 0 {
		cfg.LockThreshold = defaultLockThreshold
	}
	if cfg.LockDuration <= 0 {
		cfg.LockDuration = defaultLockDuration
	}
	return &Service{
		repo: cfg.Repo, signer: cfg.Signer, sessions: cfg.Sessions, audit: cfg.Audit,
		authorization:    cfg.Authorization,
		host:             orThisHost(cfg.Host),
		machineBindings:  cfg.MachineBindings,
		breakGlass:       cfg.BreakGlass,
		breakGlassIssuer: cfg.BreakGlassIssuer,
		mfa:              cfg.MFA,
		clock:            cfg.Clock, lockThreshold: cfg.LockThreshold, lockDuration: cfg.LockDuration,
		acceptedAudiences: append([]string(nil), cfg.AcceptedAudiences...),
		resourceAudiences: copyStringMap(cfg.ResourceAudiences),
		servicePrincipals: indexServicePrincipals(cfg.ServicePrincipals),
		declarations:      cfg.Declarations,
		unattendedOff:     cfg.UnattendedOff,
		serviceCustody:    cfg.ServiceCustody,
		exchangeLimits:    cfg.ExchangeLimits,
		humanAssertion:    cfg.HumanAssertion,
	}
}

// IssueBreakGlass creates a time-boxed offline capability for an already
// authenticated account. Scope validation remains in the trust-posture
// issuer, which applies the account's current ceiling before signing.
func (s *Service) IssueBreakGlass(ctx context.Context, accessToken string, requested []string, meta RequestMeta) (string, time.Time, error) {
	vt, ok, err := s.Validate(ctx, accessToken)
	if err != nil || !ok || s.breakGlassIssuer == nil {
		return "", time.Time{}, ErrMachineExchangeRefused
	}
	if !administers(vt) {
		return "", time.Time{}, ErrAdministrationRefused
	}
	token, expiresAt, err := s.breakGlassIssuer.Issue(ctx, vt.UserID, vt.Realm, requested, s.clock.Now().UTC())
	if err != nil {
		s.logEvent(ctx, vt.UserID, vt.Realm, "break_glass.issue.refused", meta, false, map[string]any{"reason": err.Error()})
		return "", time.Time{}, err
	}
	s.logEvent(ctx, vt.UserID, vt.Realm, "break_glass.issued", meta, true, map[string]any{"expires_at": expiresAt.UTC().Format(time.RFC3339)})
	return token, expiresAt, nil
}

// HumanActorKind is the actor_kind claim stamped on a human session-delegation
// token, mirroring ServiceActorKind for service-principal tokens. A relying
// party uses it to confirm the delegation represents a person.
const HumanActorKind = "human"

// DefaultSessionDelegationTTL is the additional ten-minute cap for an
// attribution-only Web Console session delegation. All delegations remain
// bounded by the configured signer lifetime and verified source proof.
const DefaultSessionDelegationTTL = 10 * time.Minute

// MintSessionDelegation mints a short-lived, session-scoped human-owner
// delegation for the verified human presenting accessToken. The human proof is
// accepted from EITHER an account bearer (Validate, which rejects any non-human
// actor_kind) OR — for a tunnel operator — a Cloudflare Access assertion verified
// against the web-console Access binding (the same assertion web-console and
// agent-manager already trust). The subject is taken from the verified proof,
// never from the request, so a caller cannot name a different operator; a
// service/agent/anonymous caller yields no verified human and is refused. The
// delegation carries actor_kind "human", an audience, a wc_session_id claim,
// and a bounded expiry. A delegation with scopes lasts no longer than either
// the verified source proof or the configured access-token lifetime. An
// attribution-only delegation remains bounded by DefaultSessionDelegationTTL.
// For an account bearer, scopes come from the current authorization assignments
// intersected with that bearer’s scope ceiling. Cloudflare scopes are only those
// supplied by an explicit shared owner binding; a provider subject alone never
// infers account scopes, and that Agent Manager binding can only mint for the
// default Agent Manager audience. An empty account resource resolves to the
// realm's default audience; other registered account resources remain supported.
func (s *Service) MintSessionDelegation(ctx context.Context, accessToken, wcSessionID, resource string, meta RequestMeta) (string, time.Time, error) {
	wcSessionID = strings.TrimSpace(wcSessionID)
	resource = strings.TrimSpace(resource)
	if wcSessionID == "" {
		return "", time.Time{}, InvalidInputError{Msg: "session delegation requires a web console session id"}
	}

	// Resolve the verified human from either proof. Account bearer first; then a
	// Cloudflare Access assertion (the tunnel operator). Neither ⇒ refuse.
	subject, email, realmID, scopes, proofExpiresAt, err := s.resolveDelegationHuman(ctx, accessToken, resource)
	if err != nil {
		return "", time.Time{}, err
	}
	now := s.clock.Now()
	if proofExpiresAt.IsZero() || !proofExpiresAt.After(now) {
		return "", time.Time{}, ErrInvalidCredentials
	}

	aud, err := s.resolveAudience(ctx, realmID, resource)
	if err != nil {
		return "", time.Time{}, err
	}
	ttl := min(DefaultSessionDelegationTTL, s.signer.Expiry(), proofExpiresAt.Sub(now))
	if len(scopes) > 0 {
		ttl = min(s.signer.Expiry(), proofExpiresAt.Sub(now))
	}
	if ttl <= 0 {
		return "", time.Time{}, ErrInvalidCredentials
	}
	token, err := s.signer.Sign(authcrypto.TokenInput{
		UserID:      subject,
		Email:       email,
		Scopes:      scopes,
		Audience:    aud,
		ActorKind:   HumanActorKind,
		WCSessionID: wcSessionID,
		ExpiresIn:   ttl,
	})
	if err != nil {
		s.logEvent(ctx, subject, realmID, "session_delegation.mint.refused", meta, false, map[string]any{"reason": err.Error()})
		return "", time.Time{}, err
	}
	// Report the expiry actually encoded in the JWT, not a duration estimate.
	// NumericDate is second-granularity; refusing an already-expired rounded
	// claim avoids returning a token that cannot be used even once near expiry.
	claims, err := s.signer.Validate(token, aud)
	if err != nil {
		return "", time.Time{}, ErrInvalidCredentials
	}
	expiresAt := claims.ExpiresAt.Time
	if !expiresAt.After(now) || expiresAt.After(proofExpiresAt) {
		return "", time.Time{}, ErrInvalidCredentials
	}
	s.logEvent(ctx, subject, realmID, "session_delegation.minted", meta, true, map[string]any{"wc_session_id": wcSessionID, "audience": aud, "expires_at": expiresAt.UTC().Format(time.RFC3339)})
	return token, expiresAt, nil
}

// resolveDelegationHuman returns verified identity fields and the original proof
// expiry. It tries the account bearer first (Validate), then falls back to a
// Cloudflare Access assertion when a verifier is configured. Cloudflare owner
// scopes are only those explicitly added by the shared configured OwnerBindings
// matcher; a provider subject by itself never implies account scopes.
func (s *Service) resolveDelegationHuman(ctx context.Context, accessToken, resource string) (subject, email, realmID string, scopes []string, proofExpiresAt time.Time, err error) {
	if vt, ok, vErr := s.Validate(ctx, accessToken); vErr != nil {
		return "", "", "", nil, time.Time{}, vErr
	} else if ok {
		// Use current assignments to honor revocations, but intersect them with
		// the verified token's ceiling so a stale bearer cannot gain scopes added
		// after it was issued. When the optional authorization service is absent,
		// s.scopes falls back only to scopes from that verified account token.
		current, scopeErr := s.scopes(ctx, Account{ID: vt.UserID, Scopes: vt.Scopes})
		if scopeErr != nil {
			return "", "", "", nil, time.Time{}, scopeErr
		}
		return vt.UserID, vt.Email, vt.Realm, intersectScopes(vt.Scopes, current), vt.ExpiresAt, nil
	}
	if s.humanAssertion != nil {
		// This verifier's OwnerBindings are explicitly scoped to Agent Manager.
		// Do not let a caller relabel those scopes for another registered resource.
		if strings.TrimSpace(resource) != "" {
			return "", "", "", nil, time.Time{}, ErrInvalidCredentials
		}
		principal, ok := s.humanAssertion.VerifyHuman(ctx, accessToken)
		if ok && principal.IsHuman() && principal.IsVerified() && strings.TrimSpace(principal.Subject) != "" {
			return strings.TrimSpace(principal.Subject), strings.TrimSpace(principal.Email), realm.DefaultID,
				append([]string{}, principal.Scopes...), principal.ExpiresAt, nil
		}
	}
	return "", "", "", nil, time.Time{}, ErrInvalidCredentials
}

// intersectScopes keeps a delegation within both the verified bearer ceiling
// and the current authorization assignments. Exact strings are opaque scope
// identifiers; neither side is normalized or widened here.
func intersectScopes(verified, current []string) []string {
	allowed := make(map[string]struct{}, len(verified))
	for _, scope := range verified {
		allowed[scope] = struct{}{}
	}
	result := make([]string, 0, len(current))
	seen := make(map[string]struct{}, len(current))
	for _, scope := range current {
		if _, ok := allowed[scope]; !ok {
			continue
		}
		if _, duplicate := seen[scope]; duplicate {
			continue
		}
		seen[scope] = struct{}{}
		result = append(result, scope)
	}
	return result
}

// LinkMachineAccount binds an operator-authenticated account to a local
// principal. The signed-in principal may link only itself; administration of
// another account remains deliberately out of scope.
func (s *Service) LinkMachineAccount(ctx context.Context, accessToken, machineID, localPrincipal, realmID string, isDefault bool, meta RequestMeta) (MachineBinding, error) {
	vt, ok, err := s.Validate(ctx, accessToken)
	if err != nil {
		return MachineBinding{}, err
	}
	if !ok || s.machineBindings == nil {
		return MachineBinding{}, ErrMachineExchangeRefused
	}
	realmID = resolveRealm(realmID)
	if realmID != vt.Realm {
		return MachineBinding{}, ErrMachineExchangeRefused
	}
	binding := MachineBinding{
		MachineID: strings.TrimSpace(machineID), LocalPrincipal: strings.TrimSpace(localPrincipal),
		AccountID: vt.UserID, RealmID: realmID, IsDefault: isDefault, LinkedAt: s.clock.Now().UTC(),
	}
	if err := validateMachineBinding(binding); err != nil {
		return MachineBinding{}, err
	}
	if isDefault {
		if err := s.mayBecomeDefault(ctx, binding, vt); err != nil {
			return MachineBinding{}, err
		}
	}
	// A break-glass credential is left where this computer's programs can read
	// it, so only an administering session leaves one.
	if s.breakGlass != nil && administers(vt) {
		scopes := []string{}
		var scopeErr error
		if s.authorization != nil {
			scopes, scopeErr = s.authorization.List(ctx, vt.UserID)
		}
		if scopeErr != nil {
			return MachineBinding{}, scopeErr
		}
		if err := s.breakGlass.Provision(ctx, vt.UserID, realmID, scopes, binding.LinkedAt); err != nil {
			return MachineBinding{}, err
		}
	}
	linked, err := s.machineBindings.LinkMachineBinding(ctx, binding)
	if err != nil {
		return MachineBinding{}, err
	}
	s.logEvent(ctx, vt.UserID, realmID, "machine.binding.linked", meta, true, map[string]any{"machine_id": linked.MachineID, "local_principal": linked.LocalPrincipal})
	return linked, nil
}

// RevokeMachineAccount removes the caller's binding, or an administrator's
// selected binding for another account. It is intentionally idempotent.
func (s *Service) RevokeMachineAccount(ctx context.Context, accessToken, machineID, localPrincipal, principalID string, meta RequestMeta) (int, error) {
	vt, err := s.authorizedPrincipal(ctx, accessToken, principalID)
	if err != nil {
		return 0, err
	}
	if s.machineBindings == nil {
		return 0, ErrMachineExchangeRefused
	}
	target, err := s.repo.FindByID(ctx, vt.PrincipalID)
	if err != nil || target.RealmID != vt.Realm {
		return 0, ErrInvalidCredentials
	}
	// Removing a default link ends the sign-in that rests on it, and frees the
	// computer for another account, so it takes an administering session.
	holder, err := s.machineBindings.ResolveDefaultMachineBinding(ctx, strings.TrimSpace(machineID), strings.TrimSpace(localPrincipal))
	switch {
	case errors.Is(err, ErrMachineBindingNotFound):
	case err != nil && !errors.Is(err, ErrMachineBindingAmbiguous):
		return 0, err
	case (err != nil || holder.AccountID == vt.PrincipalID) && !administers(vt):
		return 0, ErrAdministrationRefused
	}
	count, err := s.machineBindings.RevokeMachineBinding(ctx, strings.TrimSpace(machineID), strings.TrimSpace(localPrincipal), vt.PrincipalID)
	if err != nil {
		return 0, err
	}
	s.logEvent(ctx, vt.UserID, vt.Realm, "machine.binding.revoked", meta, true, map[string]any{
		"machine_id": machineID, "local_principal": localPrincipal, "target_user_id": vt.PrincipalID, "revoked_count": count,
	})
	return count, nil
}

// ExchangeMachinePrincipal issues a normal access/refresh pair after the
// socket listener has authenticated the OS principal and binding resolution
// returns exactly one default account.
func (s *Service) ExchangeMachinePrincipal(ctx context.Context, machineID, localPrincipal, resource string, meta RequestMeta) (AuthResult, error) {
	if s.machineBindings == nil {
		return AuthResult{}, ErrMachineExchangeRefused
	}
	binding, err := s.machineBindings.ResolveDefaultMachineBinding(ctx, strings.TrimSpace(machineID), strings.TrimSpace(localPrincipal))
	if err != nil {
		s.logEvent(ctx, "", "", "machine.exchange.refused", meta, false, map[string]any{"reason": err.Error()})
		return AuthResult{}, err
	}
	acc, err := s.repo.FindByID(ctx, binding.AccountID)
	if err != nil || acc.RealmID != binding.RealmID {
		s.logEvent(ctx, binding.AccountID, binding.RealmID, "machine.exchange.refused", meta, false, map[string]any{"reason": "account_binding_mismatch"})
		return AuthResult{}, ErrMachineExchangeRefused
	}
	aud, err := s.resolveAudience(ctx, acc.RealmID, resource)
	if err != nil {
		return AuthResult{}, err
	}
	res, err := s.issueTokens(ctx, acc, aud, meta)
	if err != nil {
		return AuthResult{}, err
	}
	s.logEvent(ctx, acc.ID, acc.RealmID, "machine.exchange.accepted", meta, true, map[string]any{"machine_id": binding.MachineID, "local_principal": binding.LocalPrincipal})
	return res, nil
}

// Register creates an account and returns it auto-signed-in.
func (s *Service) Register(ctx context.Context, p RegisterParams, meta RequestMeta) (AuthResult, error) {
	email := strings.TrimSpace(p.Email)
	if !ValidateEmail(email) {
		return AuthResult{}, InvalidInputError{Msg: "Invalid email format"}
	}
	if ok, msg := ValidatePassword(p.Password); !ok {
		return AuthResult{}, InvalidInputError{Msg: msg}
	}
	realmID := resolveRealm(p.Realm)
	aud, err := s.resolveAudience(ctx, realmID, p.Resource)
	if err != nil {
		if errors.Is(err, ErrRealmNotFound) {
			return AuthResult{}, InvalidInputError{Msg: "unknown realm"}
		}
		return AuthResult{}, err
	}
	hash, err := HashPassword(p.Password)
	if err != nil {
		return AuthResult{}, err
	}
	roles := append([]string(nil), p.Roles...)
	firstAccount := false
	if counter, ok := s.repo.(AccountCounter); ok {
		count, countErr := counter.CountAccounts(ctx, realmID)
		if countErr != nil {
			return AuthResult{}, countErr
		}
		firstAccount = count == 0
		if firstAccount && !OwnerPresent(ctx) {
			return AuthResult{}, ErrFirstOwnerNeedsProof
		}
		if firstAccount && !hasRole(roles, "admin") {
			roles = append(roles, "admin")
		}
	}
	acc, err := s.repo.Create(ctx, CreateInput{
		RealmID: realmID, Email: email, Username: strings.TrimSpace(p.Username),
		PasswordHash: hash, Roles: roles,
	})
	if err != nil {
		if errors.Is(err, ErrEmailTaken) {
			return AuthResult{}, ErrEmailTaken
		}
		return AuthResult{}, err
	}
	if len(p.Scopes) > 0 {
		if s.authorization == nil {
			return AuthResult{}, errors.New("authorization service unavailable")
		}
		for _, scope := range p.Scopes {
			if _, err := s.authorization.Grant(ctx, acc.ID, scope, authorization.Meta{RealmID: realmID, IPAddress: meta.IP, UserAgent: meta.UserAgent}); err != nil {
				return AuthResult{}, err
			}
		}
		acc.Scopes = append([]string(nil), p.Scopes...)
	}
	if s.mfa != nil {
		required, err := s.mfa.Required(ctx, realmID)
		if err != nil {
			return AuthResult{}, err
		}
		if required {
			s.logEvent(ctx, acc.ID, realmID, "user.registered.mfa_required", meta, false, map[string]any{"reason": "enrollment_required_before_session"})
			return AuthResult{}, ErrMFARequired
		}
	}
	res, err := s.issueTokens(ctx, acc, aud, meta)
	if err != nil {
		return AuthResult{}, err
	}
	s.logEvent(ctx, acc.ID, realmID, "user.registered", meta, true, nil)
	if firstAccount {
		s.logEvent(ctx, acc.ID, realmID, "admin.bootstrap", meta, true, map[string]any{"reason": "first_account_in_realm"})
	}
	return res, nil
}

// Login verifies credentials and issues a fresh token pair, enforcing lockout.
func (s *Service) Login(ctx context.Context, p LoginParams, meta RequestMeta) (AuthResult, error) {
	email := strings.TrimSpace(p.Email)
	realmID := resolveRealm(p.Realm)
	aud, err := s.resolveAudience(ctx, realmID, p.Resource)
	if err != nil {
		// Unknown realm must not leak; treat as invalid credentials.
		return AuthResult{}, ErrInvalidCredentials
	}

	acc, hash, err := s.repo.FindByEmail(ctx, realmID, email)
	if err != nil {
		if errors.Is(err, ErrAccountNotFound) {
			s.logEvent(ctx, "", realmID, "user.login.failed", meta, false,
				map[string]any{"email": email, "reason": "user_not_found"})
			return AuthResult{}, ErrInvalidCredentials
		}
		return AuthResult{}, err
	}

	now := s.clock.Now()
	if acc.Locked(now) {
		s.logEvent(ctx, acc.ID, realmID, "user.login.locked", meta, false,
			map[string]any{"reason": "account_locked"})
		return AuthResult{}, ErrAccountLocked
	}

	ok, _ := VerifyPassword(p.Password, hash)
	if !ok {
		if err := s.recordFailedLogin(ctx, acc, realmID, meta); err != nil {
			return AuthResult{}, err
		}
		return AuthResult{}, ErrInvalidCredentials
	}

	if s.mfa != nil {
		required, err := s.mfa.Required(ctx, realmID)
		if err != nil {
			return AuthResult{}, err
		}
		enrolled, err := s.mfa.Enrolled(ctx, acc.ID)
		if err != nil {
			return AuthResult{}, err
		}
		if required && !enrolled {
			s.logEvent(ctx, acc.ID, realmID, "user.login.mfa_required", meta, false, map[string]any{"reason": "mfa_not_enrolled"})
			return AuthResult{}, ErrMFARequired
		}
		if enrolled {
			challenge := strings.TrimSpace(p.MFAChallenge)
			if challenge == "" {
				challenge, _, err = s.mfa.StartChallenge(ctx, acc.ID)
				if err != nil {
					return AuthResult{}, err
				}
			}
			if strings.TrimSpace(p.TOTPCode) == "" && strings.TrimSpace(p.RecoveryCode) == "" {
				return AuthResult{Account: acc, MFARequired: true, MFAChallenge: challenge}, nil
			}
			valid, verifyErr := s.mfa.VerifyLogin(ctx, acc.ID, challenge, p.TOTPCode, p.RecoveryCode)
			if verifyErr != nil || !valid {
				if err := s.recordFailedLogin(ctx, acc, realmID, meta); err != nil {
					return AuthResult{}, err
				}
				s.logEvent(ctx, acc.ID, realmID, "user.login.mfa_failed", meta, false, map[string]any{"reason": "invalid_code"})
				return AuthResult{}, ErrMFACode
			}
		}
	}

	if err := s.repo.SetLoginSuccess(ctx, acc.ID, now); err != nil {
		return AuthResult{}, err
	}
	// Attest only the completed password flow. Machine exchange and
	// registration never imply that a person typed a password.
	var methods []string
	if aud == sourceLedgerReviewAudience || aud == ownerSignInAudience {
		methods = []string{"pwd"}
	}
	res, err := s.issueTokensWithMethods(ctx, acc, aud, meta, methods)
	if err != nil {
		return AuthResult{}, err
	}
	s.logEvent(ctx, acc.ID, realmID, "user.logged_in", meta, true, nil)
	return res, nil
}

// VerifyDecision verifies fresh account credentials for one relying-party
// decision and returns a short-lived proof scoped to that decision. It never
// creates a session or refresh token and the proof carries no capability
// scopes. MFA challenges use the same one-time verifier and account lockout as
// ordinary login.
func (s *Service) VerifyDecision(ctx context.Context, p LoginParams, digest string, meta RequestMeta) (AuthResult, error) {
	digest = strings.TrimSpace(digest)
	decoded, err := hex.DecodeString(digest)
	if err != nil || len(decoded) != 32 || hex.EncodeToString(decoded) != digest {
		return AuthResult{}, InvalidInputError{Msg: "decision digest must be a lowercase SHA-256 hex value"}
	}
	email := strings.TrimSpace(p.Email)
	realmID := resolveRealm(p.Realm)
	acc, hash, err := s.repo.FindByEmail(ctx, realmID, email)
	if err != nil {
		if errors.Is(err, ErrAccountNotFound) {
			s.logEvent(ctx, "", realmID, "user.decision_verification.failed", meta, false, map[string]any{"reason": "invalid_credentials"})
			return AuthResult{}, ErrInvalidCredentials
		}
		return AuthResult{}, err
	}
	now := s.clock.Now()
	if acc.Locked(now) {
		s.logEvent(ctx, acc.ID, realmID, "user.decision_verification.locked", meta, false, map[string]any{"reason": "account_locked"})
		return AuthResult{}, ErrAccountLocked
	}
	ok, _ := VerifyPassword(p.Password, hash)
	if !ok {
		if err := s.recordFailedLogin(ctx, acc, realmID, meta); err != nil {
			return AuthResult{}, err
		}
		return AuthResult{}, ErrInvalidCredentials
	}
	if s.mfa != nil {
		required, err := s.mfa.Required(ctx, realmID)
		if err != nil {
			return AuthResult{}, err
		}
		enrolled, err := s.mfa.Enrolled(ctx, acc.ID)
		if err != nil {
			return AuthResult{}, err
		}
		if required && !enrolled {
			s.logEvent(ctx, acc.ID, realmID, "user.decision_verification.mfa_required", meta, false, map[string]any{"reason": "mfa_not_enrolled"})
			return AuthResult{}, ErrMFARequired
		}
		if enrolled {
			challenge := strings.TrimSpace(p.MFAChallenge)
			if challenge == "" {
				challenge, _, err = s.mfa.StartChallenge(ctx, acc.ID)
				if err != nil {
					return AuthResult{}, err
				}
			}
			if strings.TrimSpace(p.TOTPCode) == "" && strings.TrimSpace(p.RecoveryCode) == "" {
				return AuthResult{Account: acc, MFARequired: true, MFAChallenge: challenge}, nil
			}
			valid, verifyErr := s.mfa.VerifyLogin(ctx, acc.ID, challenge, p.TOTPCode, p.RecoveryCode)
			if verifyErr != nil || !valid {
				if err := s.recordFailedLogin(ctx, acc, realmID, meta); err != nil {
					return AuthResult{}, err
				}
				s.logEvent(ctx, acc.ID, realmID, "user.decision_verification.mfa_failed", meta, false, map[string]any{"reason": "invalid_code"})
				return AuthResult{}, ErrMFACode
			}
		}
	}
	if err := s.repo.SetLoginSuccess(ctx, acc.ID, now); err != nil {
		return AuthResult{}, err
	}
	audience := "scenario-authenticator:decision:" + digest
	proof, err := s.signer.Sign(authcrypto.TokenInput{
		UserID: acc.ID, Email: acc.Email, Audience: audience,
		ActorKind: HumanActorKind, ExpiresIn: min(2*time.Minute, s.signer.Expiry()),
	})
	if err != nil {
		return AuthResult{}, err
	}
	s.logEvent(ctx, acc.ID, realmID, "user.decision_verification.accepted", meta, true, nil)
	return AuthResult{Account: acc, AccessToken: proof, AccessExpiresAt: now.Add(min(2*time.Minute, s.signer.Expiry())), Audience: audience}, nil
}

// Validate verifies an access token server-side against the default realm's
// audience (a token for any other aud is rejected — OT-P0-008) and that it is
// not blacklisted.
func (s *Service) Validate(ctx context.Context, accessToken string) (ValidatedToken, bool, error) {
	if strings.TrimSpace(accessToken) == "" {
		return ValidatedToken{}, false, nil
	}
	blacklisted, err := s.sessions.IsBlacklisted(ctx, accessToken)
	if err != nil {
		return ValidatedToken{}, false, err
	}
	if blacklisted {
		return ValidatedToken{}, false, nil
	}
	aud, err := s.repo.RealmAudience(ctx, realm.DefaultID)
	if err != nil {
		return ValidatedToken{}, false, err
	}
	claims, err := s.signer.ValidateAny(accessToken, aud, s.acceptedAudienceValues()...)
	if err != nil {
		return ValidatedToken{}, false, nil
	}
	// Account operations accept human account tokens only. A service-principal
	// token is valid at its relying party, never as account authority here.
	if strings.TrimSpace(claims.ActorKind) != "" {
		return ValidatedToken{}, false, nil
	}
	authVersion, err := s.sessions.CurrentAuthVersion(ctx, claims.UserID)
	if err != nil {
		return ValidatedToken{}, false, err
	}
	if claims.AuthVersion != authVersion {
		return ValidatedToken{}, false, nil
	}
	if claims.SessionID != "" {
		session, found, err := s.sessions.FindSession(ctx, claims.SessionID)
		if err != nil {
			return ValidatedToken{}, false, err
		}
		if !found || session.UserID != claims.UserID || (!session.ExpiresAt.IsZero() && !session.ExpiresAt.After(s.clock.Now())) {
			return ValidatedToken{}, false, nil
		}
	}
	var exp time.Time
	if claims.ExpiresAt != nil {
		exp = claims.ExpiresAt.Time
	}
	audience := ""
	if len(claims.Audience) > 0 {
		audience = claims.Audience[0]
	}
	return ValidatedToken{
		UserID: claims.UserID, Email: claims.Email, Roles: claims.Roles,
		Scopes: nonNilStrings(claims.Scopes),
		Realm:  realm.DefaultID, ExpiresAt: exp, Audience: audience,
		SessionID: claims.SessionID, AuthVersion: claims.AuthVersion, Methods: claims.AuthenticationMethods,
	}, true, nil
}

const sourceLedgerReviewAudience = "scenario-authenticator:source-ledger"

// ownerSignInAudience is the realm's own sign-in. Apps take it as proof that
// the installation's owner is present (api-core authn.ProvenOwner), so it lasts
// as long as the sign-in does. A review's proof has to be fresh instead.
const ownerSignInAudience = "scenario-authenticator:default"

func (s *Service) issueTokens(ctx context.Context, acc Account, aud string, meta RequestMeta) (AuthResult, error) {
	return s.issueTokensWithMethods(ctx, acc, aud, meta, nil)
}

func (s *Service) issueTokensWithMethods(ctx context.Context, acc Account, aud string, meta RequestMeta, methods []string) (AuthResult, error) {
	scopes, err := s.scopes(ctx, acc)
	if err != nil {
		return AuthResult{}, err
	}
	acc.Scopes = scopes
	refresh, err := s.sessions.IssueRefresh(ctx, acc.ID, aud)
	if err != nil {
		return AuthResult{}, err
	}
	familyID, _, err := s.sessions.RefreshFamilyForToken(ctx, refresh)
	if err != nil {
		return AuthResult{}, err
	}
	sessionID, err := s.sessions.StoreSessionForFamily(ctx, acc.ID, meta.IP, meta.UserAgent, familyID, methods...)
	if err != nil {
		return AuthResult{}, err
	}
	authVersion, err := s.sessions.CurrentAuthVersion(ctx, acc.ID)
	if err != nil {
		return AuthResult{}, err
	}
	roles := s.tokenRoles(ctx, acc, methods)
	ttl := s.accessTTL(roles)
	access, err := s.signer.Sign(authcrypto.TokenInput{
		UserID: acc.ID, Email: acc.Email, Roles: roles, Scopes: scopes, Audience: aud,
		SessionID: sessionID, AuthVersion: authVersion, AuthenticationMethods: methods, ExpiresIn: ttl,
	})
	if err != nil {
		return AuthResult{}, err
	}
	return AuthResult{
		Account: acc, AccessToken: access, RefreshToken: refresh,
		AccessExpiresAt: s.clock.Now().Add(ttl), Audience: aud,
	}, nil
}

func (s *Service) resolveAudience(ctx context.Context, realmID, resource string) (string, error) {
	canonical, err := s.repo.RealmAudience(ctx, realmID)
	if err != nil {
		return "", err
	}
	resource = strings.TrimSpace(resource)
	if resource == "" {
		return canonical, nil
	}
	aud, ok := s.resourceAudiences[resource]
	if !ok || strings.TrimSpace(aud) == "" {
		return "", InvalidInputError{Msg: "unknown authentication resource"}
	}
	return strings.TrimSpace(aud), nil
}

func (s *Service) acceptedAudienceValues() []string {
	values := append([]string(nil), s.acceptedAudiences...)
	for _, aud := range s.resourceAudiences {
		if strings.TrimSpace(aud) != "" {
			values = append(values, strings.TrimSpace(aud))
		}
	}
	return values
}

func copyStringMap(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for key, value := range values {
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key != "" && value != "" {
			out[key] = value
		}
	}
	return out
}

func (s *Service) scopes(ctx context.Context, acc Account) ([]string, error) {
	if s.authorization == nil {
		return nonNilStrings(acc.Scopes), nil
	}
	scopes, err := s.authorization.List(ctx, acc.ID)
	if err != nil {
		return nil, err
	}
	return nonNilStrings(scopes), nil
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return append([]string(nil), values...)
}

func (s *Service) recordFailedLogin(ctx context.Context, acc Account, realmID string, meta RequestMeta) error {
	attempts, lockedUntil, err := s.repo.RecordLoginFailure(ctx, acc.ID, s.clock.Now(), s.lockThreshold, s.lockDuration)
	if err != nil {
		return err
	}
	locked := !lockedUntil.IsZero()
	md := map[string]any{"reason": "invalid_password", "attempts": attempts}
	action := "user.login.failed"
	if locked {
		action = "user.account.locked"
		md["locked_until"] = lockedUntil.UTC().Format(time.RFC3339)
	}
	s.logEvent(ctx, acc.ID, realmID, action, meta, false, md)
	return nil
}

func (s *Service) logEvent(ctx context.Context, userID, realmID, action string, meta RequestMeta, success bool, md map[string]any) {
	if s.audit == nil {
		return
	}
	// Best-effort: an audit write failure never fails the auth operation.
	_ = s.audit.Log(ctx, audit.Event{
		UserID: userID, RealmID: realmID, Action: action,
		IPAddress: meta.IP, UserAgent: meta.UserAgent, Success: success, Metadata: md,
	})
}

func resolveRealm(r string) string {
	r = strings.TrimSpace(r)
	if r == "" {
		return realm.DefaultID
	}
	return r
}
