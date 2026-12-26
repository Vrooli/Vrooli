package duplex

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"audio-tools/internal/catalog"
	"audio-tools/internal/httpc"

	hostedadmission "github.com/vrooli/api-core/hostedadmission"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/lpbsidentity"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

var (
	ErrRemoteProcessingDenied = errors.New("audio-tools/duplex: remote processing is not allowed")
	ErrConsentRequired        = errors.New("audio-tools/duplex: explicit consent is required")
	ErrProviderUnavailable    = errors.New("audio-tools/duplex: provider or model is not available")
	ErrSessionBudgetRequired  = errors.New("audio-tools/duplex: a positive per-session budget is required")
	ErrSessionBudgetTooLarge  = errors.New("audio-tools/duplex: per-session budget exceeds the configured maximum")
	ErrConsentInvalid         = hostedadmission.ErrConsentInvalid
	ErrCapacityUnavailable    = errors.New("audio-tools/duplex: capacity admission is unavailable or refused")
	ErrWalletUnavailable      = errors.New("audio-tools/duplex: wallet spend admission is unavailable or refused")
	ErrHumanBearerRequired    = hostedadmission.ErrHumanBearerRequired
)

// ConsentVerifier delegates receipt authority to AI Gateway's shared privacy
// consent contract. Audio Tools stores no grants and has no local cache.
type ConsentVerifier interface {
	Verify(ctx context.Context, subject, receipt, source string) error
}

// GatewayConsentVerifier is the shared AI Gateway consent verifier.
type GatewayConsentVerifier = hostedadmission.GatewayConsentVerifier

func NewGatewayConsentVerifier(baseURL string, client *http.Client) (*GatewayConsentVerifier, error) {
	return hostedadmission.NewGatewayConsentVerifier(baseURL, client)
}

func NewGatewayConsentVerifierWithResolver(resolve func(context.Context) (string, error), client *http.Client) (*GatewayConsentVerifier, error) {
	return hostedadmission.NewGatewayConsentVerifierWithResolver(resolve, client)
}

// CapacityGate delegates hosted-session capacity admission to the shared
// capacity owner. Implementations return a lease whose Release is idempotent.
type CapacityGate interface {
	Admit(ctx context.Context, request CapacityRequest) (CapacityLease, error)
}

type CapacityRequest struct {
	OperationID string
	ProviderID  string
	ModelID     string
}

type CapacityLease interface {
	Release(ctx context.Context) error
}

// CapacityFunc adapts a function to CapacityGate.
type CapacityFunc func(ctx context.Context, request CapacityRequest) (CapacityLease, error)

func (f CapacityFunc) Admit(ctx context.Context, request CapacityRequest) (CapacityLease, error) {
	return f(ctx, request)
}

// Wallet delegates USD-micro spend reservation to the shared LPBS account
// credit contract.
type Wallet = hostedadmission.Wallet
type WalletReserveRequest = hostedadmission.WalletReserveRequest
type WalletHold = hostedadmission.WalletHold

// ProviderEligibility resolves the exact provider/model pair against the one
// route catalog.
type ProviderEligibility func(providerID, modelID string) bool

// HostedCatalogEligibility reports whether the exact provider/model pair is a
// declared hosted duplex route. It never makes a route a default.
func HostedCatalogEligibility(providerID, modelID string) bool {
	provider, ok := catalog.ByID(providerID)
	if !ok || provider.Kind != catalog.KindFullDuplex || (provider.Status != catalog.StatusActive && provider.Status != catalog.StatusExperimental) {
		return false
	}
	if provider.ConsentRequirement == nil || strings.TrimSpace(string(provider.ConsentRequirement.Source)) == "" {
		return false
	}
	hasDuplex := false
	for _, capability := range provider.Capabilities {
		if capability == catalog.CapabilityDuplex {
			hasDuplex = true
		}
	}
	if !hasDuplex {
		return false
	}
	model, ok := catalog.DefaultModels().ByID(modelID)
	if !ok || model.Capability != catalog.CapabilityDuplex {
		return false
	}
	if model.Readiness != catalog.ReadinessAvailable && model.Readiness != catalog.ReadinessExperimental {
		return false
	}
	for _, candidate := range model.ProviderIDs {
		if candidate == providerID {
			return true
		}
	}
	return false
}

// AdmissionPolicy composes the existing privacy consent, capacity and wallet
// contracts. It fails closed when any contract is missing or refuses.
type AdmissionPolicy struct {
	MaxSessionBudgetMicros uint64
	Eligible               ProviderEligibility
	ConsentRequirements    func(providerID string) (catalog.ConsentRequirement, bool)
	Consent                ConsentVerifier
	Capacity               CapacityGate
	Wallet                 Wallet
	Now                    func() time.Time
}

func NewAdmissionPolicy(maxSessionBudgetMicros uint64, eligible ProviderEligibility, consent ConsentVerifier, capacity CapacityGate, wallet Wallet) *AdmissionPolicy {
	if eligible == nil {
		eligible = HostedCatalogEligibility
	}
	return &AdmissionPolicy{
		MaxSessionBudgetMicros: maxSessionBudgetMicros,
		Eligible:               eligible,
		ConsentRequirements:    catalog.ConsentRequirementFor,
		Consent:                consent,
		Capacity:               capacity,
		Wallet:                 wallet,
		Now:                    time.Now,
	}
}

func (p *AdmissionPolicy) RequiresActiveConsentRevalidation(req Request) bool {
	if p == nil || p.ConsentRequirements == nil {
		return false
	}
	requirement, ok := p.ConsentRequirements(req.ProviderID)
	return ok && requirement.RevalidateActiveSessions
}

func (p *AdmissionPolicy) RevalidateConsent(ctx context.Context, req Request) error {
	return p.validateConsent(ctx, req)
}

func (p *AdmissionPolicy) Authorize(ctx context.Context, req Request) error {
	if err := p.validateRequest(ctx, req); err != nil {
		return err
	}
	return p.validateConsent(ctx, req)
}

func (p *AdmissionPolicy) Reserve(ctx context.Context, req Request) (Reservation, error) {
	if err := p.Authorize(ctx, req); err != nil {
		return nil, err
	}
	if p.Capacity == nil {
		return nil, ErrCapacityUnavailable
	}
	if p.Wallet == nil {
		return nil, ErrWalletUnavailable
	}
	operationID, err := uuid.NewRandom()
	if err != nil {
		return nil, err
	}
	lease, err := p.Capacity.Admit(ctx, CapacityRequest{OperationID: operationID.String(), ProviderID: req.ProviderID, ModelID: req.Model})
	if err != nil || lease == nil {
		if lease != nil {
			_ = lease.Release(context.WithoutCancel(ctx))
		}
		if err == nil {
			err = ErrCapacityUnavailable
		}
		return nil, err
	}
	hold, err := p.Wallet.Reserve(ctx, WalletReserveRequest{OperationID: operationID.String(), Model: req.Model, Provider: req.ProviderID, BudgetMicros: req.BudgetMicros})
	if err != nil || hold == nil {
		_ = lease.Release(context.WithoutCancel(ctx))
		if err == nil {
			err = ErrWalletUnavailable
		}
		return nil, err
	}
	return &admissionReservation{operationID: operationID.String(), capacity: lease, hold: hold}, nil
}

func (p *AdmissionPolicy) validateRequest(ctx context.Context, req Request) error {
	if ctx == nil {
		return ErrNilContext
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if p == nil || p.Eligible == nil {
		return ErrNilAdmission
	}
	if !req.RemoteAllowed {
		return ErrRemoteProcessingDenied
	}
	if !req.Consent {
		return ErrConsentRequired
	}
	if strings.TrimSpace(req.ProviderID) == "" || strings.TrimSpace(req.Model) == "" || !p.Eligible(req.ProviderID, req.Model) {
		return ErrProviderUnavailable
	}
	if req.BudgetMicros == 0 || p.MaxSessionBudgetMicros == 0 {
		return ErrSessionBudgetRequired
	}
	if req.BudgetMicros > p.MaxSessionBudgetMicros {
		return ErrSessionBudgetTooLarge
	}
	return nil
}

func (p *AdmissionPolicy) validateConsent(ctx context.Context, req Request) error {
	if p == nil || p.ConsentRequirements == nil {
		return ErrConsentInvalid
	}
	requirement, required := p.ConsentRequirements(req.ProviderID)
	if !required {
		return nil
	}
	if requirement.Source == "" || req.ConsentReceipt == "" {
		return ErrConsentInvalid
	}
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.Verified || principal.Kind != identity.ActorHuman ||
		principal.Source != identity.SourceConsumerAccessToken || strings.TrimSpace(principal.Subject) == "" ||
		p.Consent == nil {
		return ErrConsentInvalid
	}
	if _, ok := hostedadmission.HumanBearer(ctx); !ok {
		return ErrConsentInvalid
	}
	if err := p.Consent.Verify(ctx, principal.Subject, req.ConsentReceipt, string(requirement.Source)); err != nil {
		return ErrConsentInvalid
	}
	return nil
}

type admissionReservation struct {
	operationID string
	capacity    CapacityLease
	hold        WalletHold
	dispatched  bool
	finalized   bool
	mu          sync.Mutex
}

func (r *admissionReservation) OperationID() string { return r.operationID }

func (r *admissionReservation) Dispatch(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.finalized {
		return ErrSessionClosed
	}
	if r.dispatched {
		return nil
	}
	if err := r.hold.Dispatch(ctx); err != nil {
		return err
	}
	r.dispatched = true
	return nil
}

func (r *admissionReservation) Settle(ctx context.Context, usage ProviderUsage) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.finalized {
		return nil
	}
	var err error
	if r.dispatched {
		err = r.hold.Settle(ctx, usage)
	} else {
		err = r.hold.Release(ctx)
	}
	if err == nil {
		r.finalized = true
		_ = r.capacity.Release(context.WithoutCancel(ctx))
	}
	return err
}

func (r *admissionReservation) RetainUncertain(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.finalized {
		return nil
	}
	var err error
	if r.dispatched {
		err = r.hold.RetainUncertain(ctx)
	} else {
		err = r.hold.Release(ctx)
	}
	if err == nil {
		r.finalized = true
		_ = r.capacity.Release(context.WithoutCancel(ctx))
	}
	return err
}

func (r *admissionReservation) Release(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.finalized {
		return nil
	}
	var err error
	if r.dispatched {
		err = r.hold.RetainUncertain(ctx)
	} else {
		err = r.hold.Release(ctx)
	}
	if err == nil {
		r.finalized = true
		_ = r.capacity.Release(context.WithoutCancel(ctx))
	}
	return err
}

type accountCreditTokenSource interface {
	Token(context.Context) (string, error)
}

type accountCreditCredentialSource interface {
	Resolve(context.Context, string, string) (string, error)
}

// NewAccountCreditServiceTokens consumes the operator-issued Audio Tools
// principal from credential authority and exchanges it for short-lived tokens.
// It never mints credentials.
func NewAccountCreditServiceTokens(credentials accountCreditCredentialSource, authenticatorURL string, client *http.Client, options ...servicetoken.Option) (*servicetoken.Tokens, error) {
	if strings.TrimSpace(authenticatorURL) == "" {
		return nil, errors.New("audio-tools/duplex: account-credit authenticator URL is required")
	}
	return NewAccountCreditServiceTokensWithResolver(credentials, func(context.Context) (string, error) {
		return strings.TrimRight(authenticatorURL, "/"), nil
	}, client, options...)
}

func NewAccountCreditServiceTokensWithResolver(credentials accountCreditCredentialSource, authenticatorURL func(context.Context) (string, error), client *http.Client, options ...servicetoken.Option) (*servicetoken.Tokens, error) {
	if credentials == nil || authenticatorURL == nil {
		return nil, errors.New("audio-tools/duplex: account-credit credential source and authenticator resolver are required")
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	clientCopy := *client
	clientCopy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	role := lpbsidentity.AccountCreditLifecycle
	identityID := role.CredentialIdentity("audio-tools")
	exchange := servicetoken.AuthenticatorExchanger(&clientCopy, authenticatorURL)
	return servicetoken.New(servicetoken.Config{
		Name: "audio-tools LPBS account-credit",
		Credential: func(ctx context.Context) (string, error) {
			return credentials.Resolve(ctx, identityID, "credential")
		},
		Expect:        servicetoken.ExpectIdentity(role.Principal("audio-tools"), role.Audience, role.Scope),
		RefreshMargin: time.Minute,
		Describe:      servicetoken.DescribeWithCause("audio-tools LPBS account-credit"),
	}, append([]servicetoken.Option{servicetoken.WithExchanger(exchange)}, options...)...), nil
}

// AuthorityKeyResolver reads a hosted route's credential from Vrooli's
// canonical credential authority on every open so rotation applies without a
// restart. It stores no credential material itself.
type AuthorityKeyResolver struct {
	identity string
	field    string
}

func NewLazyCredentialKeyResolver(identity, field string) *AuthorityKeyResolver {
	return &AuthorityKeyResolver{identity: identity, field: field}
}

func (r *AuthorityKeyResolver) Key(ctx context.Context) (string, error) {
	if r == nil || ctx == nil || ctx.Err() != nil {
		return "", errors.New("audio-tools/duplex: host credential unavailable")
	}
	authority, err := credentialauthority.Default()
	if err != nil || authority == nil {
		return "", errors.New("audio-tools/duplex: credential authority unavailable")
	}
	id, err := credentialauthority.ParseIdentity(r.identity)
	if err != nil {
		return "", errors.New("audio-tools/duplex: credential identity invalid")
	}
	key, err := authority.Require(id, r.field)
	if err != nil || strings.TrimSpace(key) == "" {
		return "", errors.New("audio-tools/duplex: host credential not configured")
	}
	return strings.TrimSpace(key), nil
}

// LPBSWallet adapts the shared LPBS account-credit lifecycle wallet.
type LPBSWallet = hostedadmission.LPBSWallet

func NewLPBSWallet(baseURL string, tokens accountCreditTokenSource, doer httpc.Doer) (*LPBSWallet, error) {
	return hostedadmission.NewLPBSWallet(baseURL, tokens, doer)
}

// WithVerifiedHumanBearer carries only the exact incoming bearer when the
// identity middleware has verified it as a human consumer access token.
func WithVerifiedHumanBearer(ctx context.Context, authorization string) (context.Context, error) {
	return hostedadmission.WithVerifiedHumanBearer(ctx, authorization)
}

// WithVerifiedHumanRequest carries the exact LPBS access token from the
// authenticated request, whether via Bearer header or supported cookie.
func WithVerifiedHumanRequest(ctx context.Context, req *http.Request) (context.Context, error) {
	return hostedadmission.WithVerifiedHumanRequest(ctx, req)
}
