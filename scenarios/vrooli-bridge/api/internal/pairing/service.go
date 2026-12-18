package pairing

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/vrooli/api-core/schedule"
)

// Code/TTL policy. Codes are single-use and short-lived: a live code can enrol a
// rogue node (SECURITY.md), so the window is deliberately tight.
const (
	defaultCodeTTL = 15 * time.Minute
	maxCodeTTL     = 1 * time.Hour
	codeBytes      = 20 // 160 bits of entropy → 32 base32 chars
)

// Service is the pairing domain's application logic: it mints/burns codes,
// registers redeeming nodes (via the NodeRegistrar seam), stores their Ed25519
// public keys, and runs the request/approve fallback.
type Service struct {
	repo                 Repository
	registrar            NodeRegistrar
	clock                schedule.Clock
	validateScopes       func([]string) error
	validateConfirmation func(PairingRequest, []string) error
}

type Option func(*Service)

func WithGrantValidator(validate func([]string) error) Option {
	return func(s *Service) { s.validateScopes = validate }
}

// WithConfirmationValidator installs the owner-side proof-of-possession check
// used by the no-code pairing path. The validator receives the durable request
// and the words supplied by the operator, so it can derive the expected words
// from the pinned control-plane and node identities without storing another
// secret.
func WithConfirmationValidator(validate func(PairingRequest, []string) error) Option {
	return func(s *Service) { s.validateConfirmation = validate }
}

// NewService constructs the pairing service.
func NewService(repo Repository, registrar NodeRegistrar, clk schedule.Clock, opts ...Option) *Service {
	s := &Service{repo: repo, registrar: registrar, clock: clk}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// IssuedCode is the result of IssueCode: the plaintext code (returned ONCE) and
// its expiry.
type IssuedCode struct {
	Code      string
	ExpiresAt time.Time
}

// IssueCode mints a single-use pairing code, stores only its hash, and returns
// the plaintext once. ttl<=0 uses the default; it is clamped to maxCodeTTL.
func (s *Service) IssueCode(ctx context.Context, name string, scopes []string, ttl time.Duration) (IssuedCode, error) {
	return s.issueCode(ctx, name, scopes, ttl, "")
}

// IssueCodeForEnrollment issues a code bound to one opaque EnrollmentAttempt
// correlation. The plaintext remains transient, while the correlation survives
// redemption and every later bootstrap failure.
func (s *Service) IssueCodeForEnrollment(ctx context.Context, name string, scopes []string, ttl time.Duration, correlationID string) (IssuedCode, error) {
	if strings.TrimSpace(correlationID) == "" {
		return IssuedCode{}, ErrInvalid{Field: "correlation_id", Reason: "is required"}
	}
	return s.issueCode(ctx, name, scopes, ttl, strings.TrimSpace(correlationID))
}

func (s *Service) issueCode(ctx context.Context, name string, scopes []string, ttl time.Duration, correlationID string) (IssuedCode, error) {
	if err := s.validateGrantScopes(scopes); err != nil {
		return IssuedCode{}, err
	}
	if ttl <= 0 {
		ttl = defaultCodeTTL
	}
	if ttl > maxCodeTTL {
		ttl = maxCodeTTL
	}
	code, err := generateCode()
	if err != nil {
		return IssuedCode{}, fmt.Errorf("generate pairing code: %w", err)
	}
	now := s.clock.Now().UTC()
	expires := now.Add(ttl)
	if _, err := s.repo.CreateCode(ctx, PairingCode{
		CodeHash:      hashCode(code),
		Name:          strings.TrimSpace(name),
		Scopes:        normalizeScopes(scopes),
		CorrelationID: correlationID,
		CreatedAt:     now,
		ExpiresAt:     expires,
	}); err != nil {
		return IssuedCode{}, err
	}
	return IssuedCode{Code: code, ExpiresAt: expires}, nil
}

// Redeem burns a valid code and enrols the redeeming node: it registers the
// durable node record (carrying the code's name/scopes merged with the node's
// self-reported facts), stores the node's Ed25519 public key, and marks the
// code used. Every enrollment goes through one durable EnrollmentSaga keyed by
// a deterministic correlation, so concurrent redeems cannot create duplicate
// nodes/credentials and a partial failure is reconciled without burning a
// second identity. An expired/unknown/already-used code is rejected before any
// node is created.
func (s *Service) Redeem(ctx context.Context, code, nodePublicKeyB64 string, facts NodeFacts) (nodeID string, err error) {
	if strings.TrimSpace(code) == "" {
		return "", ErrInvalid{Field: "code", Reason: "is required"}
	}
	if err := validatePublicKey(nodePublicKeyB64); err != nil {
		return "", err
	}

	presented := hashCode(code)
	stored, err := s.repo.GetCodeByHash(ctx, presented)
	if err != nil {
		if errors.Is(err, ErrCodeNotFound) {
			// The presented code matched no row. Log a short prefix of its
			// hash (never the code) so an operator can compare it with the
			// row this control plane stored for the op; the alternative is a
			// bare "not found" with nothing to compare (2026-09-15).
			log.Printf("pairing: redeem presented an unknown code (hash prefix %s, length %d)", presented[:12], len(strings.TrimSpace(code)))
		}
		return "", err // ErrCodeNotFound
	}
	if stored.Redeemed() {
		if stored.CorrelationID != "" {
			saga, sagaErr := s.repo.GetEnrollmentSaga(ctx, stored.CorrelationID)
			if sagaErr == nil && saga.State == "completed" {
				return saga.NodeID, nil
			}
		}
		return "", ErrCodeUsed
	}
	if s.clock.Now().UTC().After(stored.ExpiresAt) {
		return "", ErrCodeExpired
	}
	// Uncorrelated codes keep the pre-saga fast path for an already-active
	// node credential: no Registry or credential write is needed, only the
	// atomic single-use burn. Correlated codes must run the saga so owner
	// scopes can be reconciled onto the existing node.
	if stored.CorrelationID == "" {
		if nodeID, ok, err := s.existingNodeByPublicKey(ctx, nodePublicKeyB64); err != nil {
			return "", err
		} else if ok {
			if err := s.repo.BurnCode(ctx, stored.ID, nodeID); err != nil {
				return "", err
			}
			return nodeID, nil
		}
	}
	regFacts := facts
	if stored.Name != "" {
		regFacts.Name = stored.Name
	}
	regFacts.Scopes = normalizeScopes(stored.Scopes)
	return s.enrollCodeThroughSaga(ctx, stored, nodePublicKeyB64, regFacts)
}

// codeEnrollmentCorrelation is the durable correlation recorded on the
// Registry node for one pairing code. Owner/onboarding-issued codes carry an
// explicit correlation; directly-issued codes derive one from the immutable
// code id so retries and concurrent redeems converge on one saga.
func codeEnrollmentCorrelation(code PairingCode) string {
	if correlation := strings.TrimSpace(code.CorrelationID); correlation != "" {
		return correlation
	}
	return "pairing-code:" + strings.TrimSpace(code.ID)
}

// requestEnrollmentCorrelation is the durable correlation for one
// request/approve enrollment. It is derived from the immutable request id.
func requestEnrollmentCorrelation(requestID string) string {
	return "pairing-request:" + strings.TrimSpace(requestID)
}

func (s *Service) enrollCodeThroughSaga(ctx context.Context, code PairingCode, publicKey string, facts NodeFacts) (string, error) {
	correlation := codeEnrollmentCorrelation(code)
	saga, err := s.repo.PrepareEnrollmentSaga(ctx, EnrollmentSaga{
		CorrelationID: correlation,
		CodeID:        code.ID,
		PublicKey:     publicKey,
		Facts:         facts,
	})
	if err != nil {
		return "", err
	}
	if saga.CodeID != code.ID || saga.PublicKey != publicKey {
		return "", ErrInvalid{Field: "correlation_id", Reason: "does not match the original redemption"}
	}
	if saga.State == "completed" {
		return saga.NodeID, nil
	}
	saga, err = s.claimEnrollment(ctx, saga)
	if err != nil {
		return "", err
	}
	return s.continueEnrollment(ctx, saga)
}

// claimEnrollment atomically reserves the owner-issued authority (code or
// request) before any node/credential is created. A retry after a crash or a
// concurrent caller finds the same saga and resumes instead of creating a
// second node. A request that lost a concurrent rejection decision is marked
// cancelled and never registers a node.
func (s *Service) claimEnrollment(ctx context.Context, saga EnrollmentSaga) (EnrollmentSaga, error) {
	if saga.State != "prepared" {
		return saga, nil
	}
	switch {
	case saga.CodeID != "":
		if err := s.repo.ClaimCode(ctx, saga.CodeID); err != nil {
			if errors.Is(err, ErrCodeUsed) {
				// The same code's saga already claimed it (or a concurrent
				// caller won the claim). Resume convergence; a different key
				// was rejected by the saga identity check above.
				return saga, nil
			}
			return saga, err
		}
	case saga.RequestID != "":
		if err := s.repo.ClaimRequest(ctx, saga.RequestID); err != nil {
			if !errors.Is(err, ErrRequestDecided) {
				return saga, err
			}
			req, getErr := s.repo.GetRequest(ctx, saga.RequestID)
			if getErr != nil {
				return saga, getErr
			}
			if req.Status == RequestPending {
				// Another concurrent caller already claimed the request; resume
				// the same saga so both converge on one node.
				return saga, nil
			}
			// The request was decided before this approval could claim it
			// (for example a concurrent rejection won). Never create a node.
			saga.State = "cancelled"
			saga.LastError = "request was decided before enrollment claimed it"
			_ = s.repo.UpdateEnrollmentSaga(ctx, saga)
			return saga, ErrRequestDecided
		}
	default:
		return saga, fmt.Errorf("enrollment saga has neither a code nor a request")
	}
	saga.State = "claimed"
	if err := s.repo.UpdateEnrollmentSaga(ctx, saga); err != nil {
		return saga, err
	}
	return saga, nil
}

func (s *Service) reconcileNodeScopes(ctx context.Context, nodeID string, scopes []string) error {
	// An onboarding reconnect can be issued while the control plane is in the
	// shared/presence-only posture, whose pairing code intentionally carries no
	// grants. Empty scopes must not turn that posture into an implicit revocation
	// of an operator-approved node; explicit grant changes belong to the node
	// update API. Non-empty owner-issued scopes still replace the prior grant.
	if len(scopes) == 0 {
		return nil
	}
	if err := s.registrar.UpdateNodeScopes(ctx, nodeID, normalizeScopes(scopes)); err != nil {
		return fmt.Errorf("reconcile node scopes: %w", err)
	}
	return nil
}

func (s *Service) existingNodeByPublicKey(ctx context.Context, publicKey string) (string, bool, error) {
	lookup, ok := s.repo.(interface {
		ActiveNodeByPublicKey(context.Context, string) (string, bool, error)
	})
	if !ok {
		return "", false, nil
	}
	nodeID, found, err := lookup.ActiveNodeByPublicKey(ctx, publicKey)
	if err != nil {
		return "", false, fmt.Errorf("lookup existing node credential: %w", err)
	}
	return nodeID, found, nil
}

func (s *Service) continueEnrollment(ctx context.Context, saga EnrollmentSaga) (string, error) {
	if saga.State == "completed" {
		return saga.NodeID, nil
	}
	if saga.State == "cancelled" {
		if saga.LastError != "" {
			return "", errors.New(saga.LastError)
		}
		return "", ErrRequestDecided
	}
	nodeID := saga.NodeID
	if nodeID == "" {
		if known, err := s.registrar.FindNodeByPairingCorrelation(ctx, saga.CorrelationID); err == nil && strings.TrimSpace(known) != "" {
			nodeID = known
		}
	}
	// A correlated onboarding reconnect for an intact node key reuses the
	// existing Registry identity instead of minting a duplicate node.
	if nodeID == "" && saga.CodeID != "" {
		if existing, ok, err := s.existingNodeByPublicKey(ctx, saga.PublicKey); err != nil {
			return "", err
		} else if ok {
			nodeID = existing
			// The newly issued code's scopes are authoritative. Empty scopes
			// preserve an existing explicit grant instead of revoking it.
			if err := s.reconcileNodeScopes(ctx, nodeID, saga.Facts.Scopes); err != nil {
				return "", err
			}
		}
	}
	if nodeID == "" {
		var err error
		nodeID, err = s.registrar.RegisterNodeWithCorrelation(ctx, saga.Facts, saga.CorrelationID)
		if err != nil {
			// A concurrent enrollment may have won the Registry unique-index
			// race between Find and Register. The correlation is the identity;
			// converge on the winner instead of failing or creating a second.
			if known, findErr := s.registrar.FindNodeByPairingCorrelation(ctx, saga.CorrelationID); findErr == nil && strings.TrimSpace(known) != "" {
				nodeID = known
			} else {
				saga.LastError = err.Error()
				_ = s.repo.UpdateEnrollmentSaga(ctx, saga)
				return "", fmt.Errorf("register correlated node: %w", err)
			}
		}
	}
	if saga.NodeID != nodeID || saga.State == "" || saga.State == "prepared" {
		saga.NodeID, saga.State, saga.LastError = nodeID, "node_registered", ""
		if err := s.repo.UpdateEnrollmentSaga(ctx, saga); err != nil {
			return "", err
		}
	}
	if err := s.repo.StoreCredential(ctx, Credential{NodeID: nodeID, PublicKey: saga.PublicKey, CreatedAt: s.clock.Now().UTC()}); err != nil {
		saga.LastError = err.Error()
		_ = s.repo.UpdateEnrollmentSaga(ctx, saga)
		return "", fmt.Errorf("store credential: %w", err)
	}
	if err := s.finalizeSagaSource(ctx, saga, nodeID); err != nil {
		saga.LastError = err.Error()
		_ = s.repo.UpdateEnrollmentSaga(ctx, saga)
		return "", err
	}
	saga.State, saga.NodeID, saga.LastError, saga.CompletedAt = "completed", nodeID, "", s.clock.Now().UTC()
	if err := s.repo.UpdateEnrollmentSaga(ctx, saga); err != nil {
		return "", err
	}
	return nodeID, nil
}

// finalizeSagaSource performs the terminal owner-issued write for the saga's
// source: burn the claimed pairing code or decide the claimed request. It is
// intentionally idempotent so concurrent callers and restart reconciliation
// settle on the same node.
func (s *Service) finalizeSagaSource(ctx context.Context, saga EnrollmentSaga, nodeID string) error {
	switch {
	case saga.CodeID != "":
		if err := s.repo.FinalizeClaimedCode(ctx, saga.CodeID, nodeID); err != nil && !errors.Is(err, ErrCodeUsed) {
			return err
		}
		return nil
	case saga.RequestID != "":
		if err := s.repo.FinalizeClaimedRequest(ctx, saga.RequestID, nodeID); err != nil {
			if errors.Is(err, ErrRequestDecided) {
				req, getErr := s.repo.GetRequest(ctx, saga.RequestID)
				if getErr == nil && req.Status == RequestApproved && req.NodeID == nodeID {
					return nil
				}
			}
			return err
		}
		return nil
	default:
		return fmt.Errorf("enrollment saga has neither a code nor a request")
	}
}

// ReconcileEnrollments resumes every incomplete correlated pairing saga after a
// restart. Registry correlation makes the operation idempotent even if the
// prior process died after creating the Node and before recording its ID.
func (s *Service) ReconcileEnrollments(ctx context.Context) (int, error) {
	sagas, err := s.repo.ListIncompleteEnrollmentSagas(ctx)
	if err != nil {
		return 0, err
	}
	resumed := 0
	for _, saga := range sagas {
		next, claimErr := s.claimEnrollment(ctx, saga)
		if claimErr != nil {
			if errors.Is(claimErr, ErrRequestDecided) || errors.Is(claimErr, ErrCodeUsed) {
				continue
			}
			return resumed, claimErr
		}
		if _, err := s.continueEnrollment(ctx, next); err != nil {
			return resumed, err
		}
		resumed++
	}
	return resumed, nil
}

// ResolveEnrollment returns the Node associated with a correlated redemption.
// It is a typed control-plane result, not bootstrap output parsing.
func (s *Service) ResolveEnrollment(ctx context.Context, correlationID string) (string, bool, error) {
	saga, err := s.repo.GetEnrollmentSaga(ctx, strings.TrimSpace(correlationID))
	if err == ErrCodeNotFound {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return saga.NodeID, saga.State == "completed" && saga.NodeID != "", nil
}

// RequestPairing records a pending join request (the no-pre-shared-code path).
func (s *Service) RequestPairing(ctx context.Context, nodePublicKeyB64 string, facts NodeFacts) (PairingRequest, error) {
	if err := validatePublicKey(nodePublicKeyB64); err != nil {
		return PairingRequest{}, err
	}
	return s.repo.CreateRequest(ctx, PairingRequest{
		PublicKey:    nodePublicKeyB64,
		Name:         strings.TrimSpace(facts.Name),
		OS:           facts.OS,
		Arch:         facts.Arch,
		MachineArch:  facts.MachineArch,
		BinaryArch:   facts.BinaryArch,
		Endpoint:     facts.Endpoint,
		Capabilities: facts.Capabilities,
		Status:       RequestPending,
		CreatedAt:    s.clock.Now().UTC(),
	})
}

// GetRequest returns the durable decision state for a request/approve join.
// The node uses this open read to learn when the owner has approved it; the
// request contains only public enrollment data and the minted node id.
func (s *Service) GetRequest(ctx context.Context, requestID string) (PairingRequest, error) {
	if strings.TrimSpace(requestID) == "" {
		return PairingRequest{}, ErrInvalid{Field: "request_id", Reason: "is required"}
	}
	return s.repo.GetRequest(ctx, strings.TrimSpace(requestID))
}

// Approve approves (or rejects) a pending request. On approval it registers the
// node and stores its credential, then records the decision atomically.
func (s *Service) Approve(ctx context.Context, requestID string, approve bool, scopes []string) (status RequestStatus, nodeID string, err error) {
	return s.approve(ctx, requestID, approve, scopes, nil, false)
}

// ApproveWithConfirmation approves a request only after the operator supplies
// the key-derived confirmation words. Rejection does not require a
// confirmation because it creates no node or credential.
func (s *Service) ApproveWithConfirmation(ctx context.Context, requestID string, approve bool, scopes, confirmationWords []string) (status RequestStatus, nodeID string, err error) {
	return s.approve(ctx, requestID, approve, scopes, confirmationWords, approve)
}

func (s *Service) approve(ctx context.Context, requestID string, approve bool, scopes, confirmationWords []string, requireConfirmation bool) (status RequestStatus, nodeID string, err error) {
	if approve {
		if err := s.validateGrantScopes(scopes); err != nil {
			return "", "", err
		}
	}
	req, err := s.repo.GetRequest(ctx, requestID)
	if err != nil {
		return "", "", err
	}
	decision := RequestRejected
	if approve {
		decision = RequestApproved
	}
	if err := req.TransitionTo(decision); err != nil {
		if req.Status.Valid() && !req.Status.CanTransitionTo(decision) {
			return "", "", ErrRequestDecided
		}
		return "", "", err
	}
	if requireConfirmation {
		if s.validateConfirmation == nil {
			return "", "", ErrInvalid{Field: "confirmation_words", Reason: "confirmation validator is not configured"}
		}
		if err := s.validateConfirmation(req, confirmationWords); err != nil {
			return "", "", err
		}
	}

	if !approve {
		if err := s.repo.DecideRequest(ctx, req.ID, RequestRejected, ""); err != nil {
			return "", "", err
		}
		return RequestRejected, "", nil
	}

	correlation := requestEnrollmentCorrelation(req.ID)
	saga, err := s.repo.PrepareEnrollmentSaga(ctx, EnrollmentSaga{
		CorrelationID: correlation,
		RequestID:     req.ID,
		PublicKey:     req.PublicKey,
		Facts: NodeFacts{
			Name:         req.Name,
			OS:           req.OS,
			Arch:         req.Arch,
			MachineArch:  req.MachineArch,
			BinaryArch:   req.BinaryArch,
			Endpoint:     req.Endpoint,
			Capabilities: req.Capabilities,
			Scopes:       normalizeScopes(scopes),
		},
	})
	if err != nil {
		return "", "", err
	}
	if saga.RequestID != req.ID || saga.PublicKey != req.PublicKey {
		return "", "", ErrInvalid{Field: "request_id", Reason: "does not match the original request"}
	}
	if saga.State == "completed" {
		return RequestApproved, saga.NodeID, nil
	}
	saga, err = s.claimEnrollment(ctx, saga)
	if err != nil {
		return "", "", err
	}
	nodeID, err = s.continueEnrollment(ctx, saga)
	if err != nil {
		return "", "", err
	}
	return RequestApproved, nodeID, nil
}

func (s *Service) validateGrantScopes(scopes []string) error {
	if len(scopes) == 0 {
		return nil
	}
	if s.validateScopes == nil {
		return ErrInvalid{Field: "scopes", Reason: "catalog grant validator is not configured"}
	}
	if err := s.validateScopes(scopes); err != nil {
		return ErrInvalid{Field: "scopes", Reason: err.Error()}
	}
	return nil
}

// ListRequests returns pending (or, with includeDecided, all) join requests.
func (s *Service) ListRequests(ctx context.Context, includeDecided bool) ([]PairingRequest, error) {
	return s.repo.ListRequests(ctx, includeDecided)
}

// RevokeCredential severs a node's credential. Called by the registry domain's
// atomic revoke (so a single RevokeNode kills durable identity AND auth).
func (s *Service) RevokeCredential(ctx context.Context, nodeID string) error {
	if err := s.repo.RevokeCredential(ctx, nodeID); err != nil {
		return err
	}
	return s.repo.RevokeEncryptionKey(ctx, nodeID)
}

// SealingPublicKey returns the node-bound X25519 public key used to seal
// operator authorization envelopes. It is derived from the already-pinned
// Ed25519 identity; no additional private key is stored or transported.
func (s *Service) SealingPublicKey(ctx context.Context, nodeID string) ([]byte, error) {
	public, found, err := s.repo.ActiveEncryptionPublicKey(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("node %q has no active encryption credential", nodeID)
	}
	return public, nil
}

// RegisterEncryptionKey adds or rotates the node's X25519 public key. The
// caller must already have proved possession of the active Ed25519 identity;
// this method additionally checks that the supplied identity is still active.
func (s *Service) RegisterEncryptionKey(ctx context.Context, nodeID, signingPublicKey, encryptionPublicKey string) error {
	active, ok, err := s.repo.ActivePublicKey(ctx, nodeID)
	if err != nil {
		return err
	}
	if !ok || base64.StdEncoding.EncodeToString(active) != strings.TrimSpace(signingPublicKey) {
		return ErrInvalid{Field: "node_auth", Reason: "active Ed25519 credential required"}
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encryptionPublicKey))
	if err != nil || len(raw) != 32 {
		return ErrInvalid{Field: "encryption_public_key", Reason: "must be 32-byte X25519 base64"}
	}
	return s.repo.StoreEncryptionPublicKey(ctx, EncryptionKey{NodeID: nodeID, PublicKey: base64.StdEncoding.EncodeToString(raw), Algorithm: "x25519"})
}

func (s *Service) RegisterEncryptionKeyAuthenticated(ctx context.Context, nodeID, encryptionPublicKey string) error {
	active, ok, err := s.repo.ActivePublicKey(ctx, nodeID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrInvalid{Field: "node_auth", Reason: "active Ed25519 credential required"}
	}
	return s.RegisterEncryptionKey(ctx, nodeID, base64.StdEncoding.EncodeToString(active), encryptionPublicKey)
}

// --- helpers ---

func generateCode() (string, error) {
	buf := make([]byte, codeBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	// Crockford-ish: standard base32, no padding, uppercase — human-typeable.
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf), nil
}

// hashCode hashes a plaintext code with SHA-256; only the hash is stored. A code
// is a high-entropy random token (160 bits), so a plain hash is sufficient —
// there is nothing to brute-force as with a low-entropy password.
func hashCode(code string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(code)))
	return hex.EncodeToString(sum[:])
}

func validatePublicKey(b64 string) error {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		return ErrInvalid{Field: "node_public_key", Reason: "must be standard base64"}
	}
	if len(raw) != ed25519.PublicKeySize {
		return ErrInvalid{Field: "node_public_key", Reason: fmt.Sprintf("must be a %d-byte Ed25519 key", ed25519.PublicKeySize)}
	}
	return nil
}

func normalizeScopes(scopes []string) []string {
	out := make([]string, 0, len(scopes))
	for _, s := range scopes {
		if v := strings.TrimSpace(s); v != "" {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
