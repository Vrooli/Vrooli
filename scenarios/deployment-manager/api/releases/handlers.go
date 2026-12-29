package releases

import (
	"context"
	"net/http"
	"time"

	"deployment-manager/profiles"
	"deployment-manager/shared"

	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/identity"
)

// LPBSVerifier is the verify-endpoint seam used by re-verify requests.
type LPBSVerifier interface {
	Verify(ctx context.Context, req *VerifyCall) (*VerifyOutcome, error)
}

// AlertPublisher is the durable event boundary for health alerts. The
// publisher is optional so a missing events service cannot make the canonical
// health projection unavailable.
type AlertPublisher interface {
	PublishDomainEvent(context.Context, eventbus.DomainEvent) error
}

// SigningExpiryLookup observes the owner-controlled signing certificate for a
// release target. A missing observation is distinct from an expired one; the
// owner remains responsible for certificate discovery and custody.
type SigningExpiryLookup interface {
	LookupSigningExpiry(context.Context, string, string) (*SigningExpiry, error)
}

// VerifyCall is the input to LPBSVerifier.Verify.
type VerifyCall struct {
	ExpectedWindowsPackageDigest string
	AppKey                       string
	Channel                      string
	Platform                     string
	ExpectedVersion              string
	ExpectedSHA512               string
	Deep                         bool
}

// VerifyOutcome mirrors the LPBS verify response for one platform.
type VerifyOutcome struct {
	AppKey          string `json:"app_key"`
	Channel         string `json:"channel"`
	Platform        string `json:"platform"`
	ExpectedVersion string `json:"expected_version"`
	ObservedVersion string `json:"observed_version,omitempty"`
	SHA512Match     bool   `json:"sha512_match"`
	Match           bool   `json:"match"`
	Error           string `json:"error,omitempty"`
}

// Handler serves the release-lifecycle HTTP routes.
type Handler struct {
	repo                    Repository
	lpbsConfig              profiles.LPBSReleaseConfigRepository
	verifier                LPBSVerifier
	orch                    Orchestrator
	log                     func(string, map[string]interface{})
	readiness               func(context.Context, string) (*ReadinessApproval, error)
	closureEvidence         func(context.Context, string) (*ReadinessApproval, error)
	identity                IdentityRepository
	promoted                func(context.Context, string, time.Time) error
	authorize               func(context.Context) error
	executeAuthorize        func(context.Context) error
	readAuthorize           func(context.Context) error
	operationProfileVisible func(context.Context, string) (bool, error)
	actor                   func(context.Context) (string, error)
	recoveryAuthorize       func(context.Context) error
	recovery                RecoveryExecutor
	alerts                  AlertPublisher
	signing                 SigningExpiryLookup
	durable                 bool
	decisionRaiser          ReleaseDecisionRaiser
	gateLookup              ReleaseGateLookup
	cloudQualification      CloudQualificationReader
	cloudComputeAdmission   CloudComputeAdmissionVerifier
	cloudComputeAcquirer    CloudComputeAcquirer
	cloudComputeEnroller    CloudComputeEnroller
	cloudComputeReleaser    CloudComputeReleaser
	cloudLeaseRenewer       CloudLeaseRenewer
}

// CloudComputeAdmissionVerifier reads Compute Manager's persisted quote and
// instance facts. It must have no provider mutation methods.
type CloudComputeAdmissionVerifier interface {
	VerifyCloudComputeAdmission(ctx context.Context, quoteKey, instanceID string) error
}

func (h *Handler) WithCloudComputeAdmissionVerifier(verifier CloudComputeAdmissionVerifier) *Handler {
	h.cloudComputeAdmission = verifier
	return h
}

func (h *Handler) WithCloudComputeAcquirer(acquirer CloudComputeAcquirer) *Handler {
	h.cloudComputeAcquirer = acquirer
	return h
}

func (h *Handler) WithCloudComputeEnroller(enroller CloudComputeEnroller) *Handler {
	h.cloudComputeEnroller = enroller
	return h
}

func (h *Handler) WithCloudComputeReleaser(releaser CloudComputeReleaser) *Handler {
	h.cloudComputeReleaser = releaser
	return h
}

func (h *Handler) WithCloudLeaseRenewer(renewer CloudLeaseRenewer) *Handler {
	h.cloudLeaseRenewer = renewer
	return h
}

// WithReadinessLookup enables the exact candidate/artifact/target/channel
// promotion gate. It is optional only for isolated compatibility tests.
func (h *Handler) WithReadinessLookup(lookup func(context.Context, string) (*ReadinessApproval, error)) *Handler {
	h.readiness = lookup
	return h
}

// WithIdentityRepository enables the durable candidate, destination, and
// review binding gate. Production wiring must provide this repository so
// request-owned IDs cannot authorize a release by themselves.
func (h *Handler) WithIdentityRepository(repository IdentityRepository) *Handler {
	h.identity = repository
	return h
}

// WithReadinessPromoter records the terminal lifecycle transition only after
// the release repository confirms publication.
func (h *Handler) WithReadinessPromoter(promote func(context.Context, string, time.Time) error) *Handler {
	h.promoted = promote
	return h
}

// WithAuthorization installs the domain mutation authorization boundary. The
// transport middleware authenticates the request; this hook decides whether
// the verified principal may mutate release state.
func (h *Handler) WithAuthorization(authorize func(context.Context) error) *Handler {
	h.authorize = authorize
	return h
}

// WithExecutionAuthorization separates executing an exact approved release
// and collecting owner observations from making a release decision.
func (h *Handler) WithExecutionAuthorization(authorize func(context.Context) error) *Handler {
	h.executeAuthorize = authorize
	return h
}

func (h *Handler) requireExecutionAuthorization(w http.ResponseWriter, r *http.Request) bool {
	if h.executeAuthorize == nil {
		return h.requireAuthorization(w, r)
	}
	if err := h.executeAuthorize(r.Context()); err != nil {
		status, message := authorizationFailure(r.Context(), "verified release execution identity required", "approved release execution capability required")
		shared.JSONError(w, message, status)
		return false
	}
	return true
}

// WithReadAuthorization installs the verified read boundary for the REST
// compatibility projections. Typed Connect reads have their own transport
// hook, but the mounted compatibility routes must enforce the same policy.
func (h *Handler) WithReadAuthorization(authorize func(context.Context) error) *Handler {
	h.readAuthorize = authorize
	return h
}

// WithOperationProfileVisibility binds the operation index to the existing
// DM profile read model after the reader capability is verified.
func (h *Handler) WithOperationProfileVisibility(resolve func(context.Context, string) (bool, error)) *Handler {
	h.operationProfileVisible = resolve
	return h
}

// WithRecoveryAuthorization installs the stronger capability boundary for
// recovery effects. Dry-run previews use the same boundary so an unprivileged
// caller cannot use recovery validation as an authorization oracle.
func (h *Handler) WithRecoveryAuthorization(authorize func(context.Context) error) *Handler {
	h.recoveryAuthorize = authorize
	return h
}

// WithActorResolver binds persisted release attribution to the verified
// principal at the transport boundary. Request actor fields remain display
// metadata only when this resolver is configured.
func (h *Handler) WithActorResolver(resolve func(context.Context) (string, error)) *Handler {
	h.actor = resolve
	return h
}

// WithDurableOperations moves the long-running release execution to the
// server-owned operation worker. It is enabled by the production server and
// left disabled for small direct handler tests.
func (h *Handler) WithDurableOperations(enabled bool) *Handler {
	h.durable = enabled
	return h
}

func (h *Handler) WithRecoveryExecutor(executor RecoveryExecutor) *Handler {
	h.recovery = executor
	return h
}

// WithAlertPublisher connects health observations to the signed event bus.
// Health remains a pull-based source of truth when this integration is not
// configured or the event bus is temporarily unavailable.
func (h *Handler) WithAlertPublisher(publisher AlertPublisher) *Handler {
	h.alerts = publisher
	return h
}

func (h *Handler) WithSigningExpiryLookup(lookup SigningExpiryLookup) *Handler {
	h.signing = lookup
	return h
}

func (h *Handler) requireAuthorization(w http.ResponseWriter, r *http.Request) bool {
	if h.authorize == nil {
		shared.JSONError(w, "release authorization is not configured", http.StatusUnauthorized)
		return false
	}
	if err := h.authorize(r.Context()); err != nil {
		status, message := authorizationFailure(r.Context(), "verified release operator identity required", "deployment-manager release capability required")
		shared.JSONError(w, message, status)
		return false
	}
	return true
}

func (h *Handler) requireReadAuthorization(w http.ResponseWriter, r *http.Request) bool {
	if h.readAuthorize == nil {
		shared.JSONError(w, "release read authorization is not configured", http.StatusUnauthorized)
		return false
	}
	if err := h.readAuthorize(r.Context()); err != nil {
		status, message := authorizationFailure(r.Context(), "verified release reader identity required", "deployment-manager read capability required")
		shared.JSONError(w, message, status)
		return false
	}
	return true
}

func (h *Handler) requireRecoveryAuthorization(w http.ResponseWriter, r *http.Request) bool {
	if h.recoveryAuthorize == nil {
		return h.requireAuthorization(w, r)
	}
	if err := h.recoveryAuthorize(r.Context()); err != nil {
		status, message := authorizationFailure(r.Context(), "verified release recovery operator identity required", "deployment-manager destructive capability required")
		shared.JSONError(w, message, status)
		return false
	}
	return true
}

func authorizationFailure(ctx context.Context, unauthenticatedMessage, forbiddenMessage string) (int, string) {
	if principal, ok := identity.PrincipalFromContext(ctx); ok && principal.Verified {
		return http.StatusForbidden, forbiddenMessage
	}
	return http.StatusUnauthorized, unauthenticatedMessage
}

// NewHandler wires a new releases handler. The verifier and orchestrator may
// be nil; the handler degrades gracefully for the affected endpoints.
func NewHandler(repo Repository, lpbsConfig profiles.LPBSReleaseConfigRepository, verifier LPBSVerifier, orch Orchestrator, log func(string, map[string]interface{})) *Handler {
	if log == nil {
		log = func(string, map[string]interface{}) {}
	}
	return &Handler{repo: repo, lpbsConfig: lpbsConfig, verifier: verifier, orch: orch, log: log}
}
