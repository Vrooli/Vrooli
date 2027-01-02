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
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/schedule"
	nodejoin "github.com/vrooli/vrooli/packages/node-join"
	"golang.org/x/sync/singleflight"

	"github.com/vrooli/api-core/nodereach/pairingwords"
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
	// guesses bounds wrong short codes across all callers.
	guesses              guessLimit
	repo                 Repository
	registrar            NodeRegistrar
	clock                schedule.Clock
	validateScopes       func([]string) error
	connected            func(nodeID string) bool
	redeeming            singleflight.Group
	requesting           singleflight.Group
	validateConfirmation func(PairingRequest, []string) error
}

type Option func(*Service)

// WithConnected says whether a node is on the line right now. A node on the
// line cannot be taken over.
func WithConnected(connected func(nodeID string) bool) Option {
	return func(s *Service) { s.connected = connected }
}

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

// WithConfirmationKey checks the three words derived from this controller's
// public key and the requesting node's key at the point of approval.
func WithConfirmationKey(publicKey string) Option {
	return WithConfirmationValidator(func(req PairingRequest, words []string) error {
		expected, err := pairingwords.Derive(publicKey, req.PublicKey)
		if err != nil {
			return ErrInvalid{Field: "confirmation_words", Reason: "cannot derive confirmation"}
		}
		if len(words) != len(expected) {
			return ErrInvalid{Field: "confirmation_words", Reason: "must contain the three words shown by pair list"}
		}
		for i := range expected {
			if !strings.EqualFold(strings.TrimSpace(words[i]), expected[i]) {
				return ErrInvalid{Field: "confirmation_words", Reason: "do not match the request"}
			}
		}
		return nil
	})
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

// IssueShortCode mints a code short enough to read from one screen and type on
// another. Its small space is protected by single use, the TTL and the limit
// on wrong guesses in Redeem.
func (s *Service) IssueShortCode(ctx context.Context, name string, scopes []string, ttl time.Duration) (IssuedCode, error) {
	code, err := generateShortCode()
	if err != nil {
		return IssuedCode{}, fmt.Errorf("generate pairing code: %w", err)
	}
	return s.storeCode(ctx, code, name, scopes, ttl, "")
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
	code, err := generateCode()
	if err != nil {
		return IssuedCode{}, fmt.Errorf("generate pairing code: %w", err)
	}
	return s.storeCode(ctx, code, name, scopes, ttl, correlationID)
}

func (s *Service) storeCode(ctx context.Context, code, name string, scopes []string, ttl time.Duration, correlationID string) (IssuedCode, error) {
	if err := s.validateGrantScopes(scopes); err != nil {
		return IssuedCode{}, err
	}
	if ttl <= 0 {
		ttl = defaultCodeTTL
	}
	if ttl > maxCodeTTL {
		ttl = maxCodeTTL
	}
	now := s.clock.Now().UTC()
	expires := now.Add(ttl)
	if _, err := s.repo.CreateCode(ctx, PairingCode{
		CodeHash:      hashCode(code),
		Name:          strings.TrimSpace(name),
		Scopes:        codeScopes(correlationID, scopes),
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
	// Callers redeeming one code with one key at once share one outcome. A
	// later call finds the code used.
	out, err, _ := s.redeeming.Do(hashCode(code)+" "+nodePublicKeyB64, func() (any, error) {
		return s.redeem(ctx, code, nodePublicKeyB64, facts)
	})
	nodeID, _ = out.(string)
	return nodeID, err
}

func (s *Service) redeem(ctx context.Context, code, nodePublicKeyB64 string, facts NodeFacts) (nodeID string, err error) {
	if strings.TrimSpace(code) == "" {
		return "", ErrInvalid{Field: "code", Reason: "is required"}
	}
	if err := validatePublicKey(nodePublicKeyB64); err != nil {
		return "", err
	}

	short := isShortCode(code)
	if short && !s.guesses.allowed(s.clock.Now()) {
		return "", ErrTooManyAttempts
	}
	presented := hashCode(code)
	stored, err := s.repo.GetCodeByHash(ctx, presented)
	if err != nil {
		if errors.Is(err, ErrCodeNotFound) {
			if short {
				s.guesses.wrong(s.clock.Now())
			}
			// The presented code matched no row. Log a short prefix of its
			// hash (never the code) so an operator can compare it with the
			// row this control plane stored for the op; the alternative is a
			// bare "not found" with nothing to compare (2026-09-15).
			log.Printf("pairing: redeem presented an unknown code (hash prefix %s, length %d)", presented[:12], len(strings.TrimSpace(code)))
		}
		return "", err // ErrCodeNotFound
	}
	if !s.clock.Now().UTC().Before(stored.ExpiresAt) {
		return "", ErrCodeExpired
	}
	if stored.Redeemed() {
		if stored.CorrelationID != "" {
			saga, sagaErr := s.repo.GetEnrollmentSaga(ctx, stored.CorrelationID)
			if sagaErr == nil && saga.State == "completed" && saga.PublicKey == nodePublicKeyB64 && saga.CodeID == stored.ID {
				nodeID, active, err := s.existingNodeByPublicKey(ctx, nodePublicKeyB64)
				if err != nil {
					return "", err
				}
				if active && nodeID == saga.NodeID {
					return nodeID, nil
				}
			}
		}
		return "", ErrCodeUsed
	}
	// Uncorrelated codes keep the pre-saga fast path for an already-active
	// node credential: no Registry or credential write is needed, only the
	// atomic single-use burn. Correlated codes must run the saga so owner
	// scopes can be reconciled onto the existing node.
	if stored.CorrelationID == "" && stored.ClaimedAt.IsZero() {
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
	regFacts.Scopes = codeScopes(stored.CorrelationID, stored.Scopes)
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
	return s.continueEnrollment(ctx, saga, requestedEnrollment)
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
			if errors.Is(err, ErrCodeExpired) {
				return s.cancelEnrollment(ctx, saga, err)
			}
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
			if errors.Is(err, ErrRequestExpired) {
				return s.cancelEnrollment(ctx, saga, err)
			}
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
			return s.cancelEnrollment(ctx, saga, ErrRequestDecided)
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

func (s *Service) cancelEnrollment(ctx context.Context, saga EnrollmentSaga, cause error) (EnrollmentSaga, error) {
	saga.State, saga.LastError = "cancelled", cause.Error()
	if err := s.repo.UpdateEnrollmentSaga(ctx, saga); err != nil {
		return saga, err
	}
	return saga, cause
}

// reconcileNodeScopes adds what a rejoin brings. A join never takes a
// permission away: only a person editing the node does that.
func (s *Service) reconcileNodeScopes(ctx context.Context, nodeID string, scopes []string) error {
	// A join with no grants of its own leaves a limit that somebody set.
	if len(scopes) == 0 {
		return nil
	}
	if err := s.registrar.AddNodeScopes(ctx, nodeID, normalizeScopes(scopes)); err != nil {
		return fmt.Errorf("add node scopes: %w", err)
	}
	return nil
}

type machineLookup interface {
	ActiveNodesByMachine(context.Context, string) ([]Credential, error)
	OlderNodeOnMachine(context.Context, string) (string, error)
}

// sameMachine lists the other nodes that stated this machine id. The same key
// is left out: it already proves which node it is.
func (s *Service) sameMachine(ctx context.Context, machineID, publicKey string) ([]string, error) {
	lookup, ok := s.repo.(machineLookup)
	if !ok || machineID == "" {
		return nil, nil
	}
	found, err := lookup.ActiveNodesByMachine(ctx, machineID)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, credential := range found {
		if credential.PublicKey == publicKey {
			return nil, nil
		}
		out = append(out, credential.NodeID)
	}
	return out, nil
}

func (s *Service) offLine(nodeID string) bool { return s.connected != nil && !s.connected(nodeID) }

// LooksLike is the node a waiting request may already be, preferring one that
// is off the line. It suggests and decides nothing.
func (s *Service) LooksLike(ctx context.Context, request PairingRequest) (LooksLike, error) {
	nodes, err := s.sameMachine(ctx, request.MachineID, request.PublicKey)
	if err != nil || len(nodes) == 0 {
		return LooksLike{}, err
	}
	hint := LooksLike{NodeID: nodes[0]}
	for _, id := range nodes {
		if s.offLine(id) {
			hint.NodeID = id
			break
		}
	}
	hint.Name, err = s.registrar.NodeName(ctx, hint.NodeID)
	return hint, err
}

// OlderSelf is the older node an enrolled node may be the same computer as.
func (s *Service) OlderSelf(ctx context.Context, nodeID string) (string, error) {
	lookup, ok := s.repo.(machineLookup)
	if !ok {
		return "", nil
	}
	return lookup.OlderNodeOnMachine(ctx, nodeID)
}

// ApproveAsSameComputer approves a request as a node it replaces the key of.
func (s *Service) ApproveAsSameComputer(ctx context.Context, requestID string, scopes, confirmationWords []string, nodeID string) (RequestStatus, string, error) {
	request, err := s.repo.GetRequest(ctx, requestID)
	if err != nil {
		return "", "", err
	}
	matches, err := s.sameMachine(ctx, request.MachineID, request.PublicKey)
	if err != nil {
		return "", "", err
	}
	if request.Status == RequestPending {
		if !slices.Contains(matches, nodeID) {
			return "", "", ErrInvalid{Field: "same_computer_as_node_id", Reason: "this request does not look like that node"}
		}
		if !s.offLine(nodeID) {
			return "", "", ErrInvalid{Field: "same_computer_as_node_id", Reason: "that node is connected, so this is another computer"}
		}
	}
	return s.approve(ctx, requestID, true, scopes, confirmationWords, true, nodeID)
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

type enrollmentMode int

const (
	recoverEnrollment enrollmentMode = iota
	requestedEnrollment
)

var errPairingRetryRequired = errors.New("interrupted pairing has no matching active identity and needs an explicit retry")

func (s *Service) continueEnrollment(ctx context.Context, saga EnrollmentSaga, mode enrollmentMode) (string, error) {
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
	// Only a requested rejoin may add grants. At boot the saved request may
	// predate a tighter owner limit, so preserve the registry exactly.
	if nodeID == "" {
		if existing, ok, err := s.existingNodeByPublicKey(ctx, saga.PublicKey); err != nil {
			return "", err
		} else if ok {
			nodeID = existing
		} else {
			nodeID = saga.Facts.SameAsNodeID
		}
		if nodeID != "" && mode == requestedEnrollment {
			if err := s.reconcileNodeScopes(ctx, nodeID, saga.Facts.Scopes); err != nil {
				return "", err
			}
		}
	}
	if nodeID == "" {
		// An unmatched key could belong to a rejoin that was revoked while
		// the service was down. Only a live pairing request may create a node
		// and apply first-enrollment defaults.
		if mode == recoverEnrollment {
			return "", errPairingRetryRequired
		}
		facts := saga.Facts
		if facts.Scopes == nil && saga.RequestID != "" {
			// Older request clients may omit the choice. Apply this default
			// only to a new identity so a rejoin cannot grant more access.
			facts.Scopes = nodejoin.InventoryScopes()
			if len(facts.Scopes) == 0 {
				return "", ErrInvalid{Field: "scopes", Reason: "inventory preset is unavailable"}
			}
			if err := s.validateGrantScopes(facts.Scopes); err != nil {
				return "", err
			}
		} else if facts.Scopes == nil {
			facts.Scopes = JoinScopes()
		}
		var err error
		nodeID, err = s.registrar.RegisterNodeWithCorrelation(ctx, facts, saga.CorrelationID)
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
	store := s.repo.RecoverCredential
	if mode == requestedEnrollment {
		store = s.repo.StoreCredential
	}
	if err := store(ctx, Credential{NodeID: nodeID, PublicKey: saga.PublicKey, MachineID: saga.Facts.MachineID, CreatedAt: s.clock.Now().UTC()}); err != nil {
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

// ReconcileEnrollments resumes pairings with an established identity. Registry
// correlation survives a crash after node creation but before recording its ID.
func (s *Service) ReconcileEnrollments(ctx context.Context) (int, error) {
	sagas, err := s.repo.ListIncompleteEnrollmentSagas(ctx)
	if err != nil {
		return 0, err
	}
	resumed := 0
	for _, saga := range sagas {
		next, claimErr := s.claimEnrollment(ctx, saga)
		if claimErr != nil {
			if errors.Is(claimErr, ErrRequestDecided) || errors.Is(claimErr, ErrCodeUsed) ||
				errors.Is(claimErr, ErrRequestExpired) || errors.Is(claimErr, ErrCodeExpired) {
				continue
			}
			return resumed, claimErr
		}
		if _, err := s.continueEnrollment(ctx, next, recoverEnrollment); err != nil {
			if errors.Is(err, errPairingRetryRequired) {
				// Leave the claim available for an explicit retry.
				log.Printf("pairing: %v", errPairingRetryRequired)
				continue
			}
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
	request, err, _ := s.requesting.Do(nodePublicKeyB64, func() (any, error) {
		return s.ask(ctx, nodePublicKeyB64, facts)
	})
	if err != nil {
		return PairingRequest{}, err
	}
	r := request.(PairingRequest)
	if r.Name != strings.TrimSpace(facts.Name) || r.OS != facts.OS || r.Arch != facts.Arch ||
		r.MachineArch != facts.MachineArch || r.BinaryArch != facts.BinaryArch || r.Endpoint != facts.Endpoint ||
		r.MachineID != facts.MachineID || !slices.Equal(r.Capabilities, facts.Capabilities) {
		return PairingRequest{}, ErrInvalid{Field: "node_public_key", Reason: "a pending request has different device details. Decline that request or let it expire before trying again"}
	}
	return r, nil
}

func (s *Service) ask(ctx context.Context, nodePublicKeyB64 string, facts NodeFacts) (PairingRequest, error) {
	// A machine that asks again, after a restart or a second click, is the same
	// ask: it keeps one request, with one set of words.
	pending, err := s.ListRequests(ctx, false)
	if err != nil {
		return PairingRequest{}, err
	}
	for _, request := range pending {
		if request.PublicKey == nodePublicKeyB64 {
			return request, nil
		}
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
		MachineID:    facts.MachineID,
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
	request, err := s.repo.GetRequest(ctx, strings.TrimSpace(requestID))
	if err != nil {
		return PairingRequest{}, err
	}
	return request.at(s.clock.Now()), nil
}

// Approve approves (or rejects) a pending request. On approval it registers the
// node and stores its credential, then records the decision atomically.
func (s *Service) Approve(ctx context.Context, requestID string, approve bool, scopes []string) (status RequestStatus, nodeID string, err error) {
	return s.approve(ctx, requestID, approve, scopes, nil, false, "")
}

// ApproveWithConfirmation approves a request only after the operator supplies
// the key-derived confirmation words. Rejection does not require a
// confirmation because it creates no node or credential.
func (s *Service) ApproveWithConfirmation(ctx context.Context, requestID string, approve bool, scopes, confirmationWords []string) (status RequestStatus, nodeID string, err error) {
	return s.approve(ctx, requestID, approve, scopes, confirmationWords, approve, "")
}

func (s *Service) approve(ctx context.Context, requestID string, approve bool, scopes, confirmationWords []string, requireConfirmation bool, sameAs string) (status RequestStatus, nodeID string, err error) {
	if approve {
		if err := s.validateGrantScopes(scopes); err != nil {
			return "", "", err
		}
	}
	req, err := s.GetRequest(ctx, requestID)
	if err != nil {
		return "", "", err
	}
	if req.Status == RequestExpired {
		return "", "", ErrRequestExpired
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
	grants := normalizeScopes(scopes)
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
			Scopes:       grants,
			MachineID:    req.MachineID,
			SameAsNodeID: sameAs,
		},
	})
	if err != nil {
		return "", "", err
	}
	if saga.RequestID != req.ID || saga.PublicKey != req.PublicKey {
		return "", "", ErrInvalid{Field: "request_id", Reason: "does not match the original request"}
	}
	// An interrupted approval keeps the original facts. Never replay a
	// different grant or replace a key after the owner chose otherwise.
	if saga.Facts.SameAsNodeID != sameAs || !slices.Equal(saga.Facts.Scopes, grants) {
		return "", "", ErrInvalid{Field: "request_id", Reason: "the previous approval chose different access or identity. Start a new request"}
	}
	if saga.State == "completed" {
		return RequestApproved, saga.NodeID, nil
	}
	saga, err = s.claimEnrollment(ctx, saga)
	if err != nil {
		return "", "", err
	}
	nodeID, err = s.continueEnrollment(ctx, saga, requestedEnrollment)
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
	rows, err := s.repo.ListRequests(ctx, includeDecided)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	visible := rows[:0]
	for _, row := range rows {
		row = row.at(now)
		if includeDecided || row.Status == RequestPending {
			visible = append(visible, row)
		}
	}
	return visible, nil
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

// hashCode hashes a plaintext code with SHA-256; only the hash is stored. A
// long code is a 160-bit random token and a short one lives minutes under a
// guess limit, so neither needs a slow hash.
func hashCode(code string) string {
	sum := sha256.Sum256([]byte(normalizeCode(code)))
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
	if base64.StdEncoding.EncodeToString(raw) != b64 {
		return ErrInvalid{Field: "node_public_key", Reason: "must be canonical standard base64"}
	}
	return nil
}

// A server-issued enrollment code can carry an existing machine's empty
// grant list. Public pairing requests still treat omitted and empty alike.
func codeScopes(correlationID string, scopes []string) []string {
	normalized := normalizeScopes(scopes)
	if correlationID != "" && scopes != nil && normalized == nil {
		return []string{}
	}
	return normalized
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

// RecordMachine notes which computer an authenticated node runs on.
func (s *Service) RecordMachine(ctx context.Context, nodeID, machineID string) error {
	recorder, ok := s.repo.(interface {
		RecordMachine(context.Context, string, string) error
	})
	if !ok || machineID == "" {
		return nil
	}
	return recorder.RecordMachine(ctx, nodeID, machineID)
}
