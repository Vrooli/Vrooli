package registry

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/vrooli/api-core/nodereach/jobcase"
	"github.com/vrooli/api-core/scopecatalog"
)

// Service is the application-layer surface the registry handlers depend on.
// Owns validation, default substitution, and cross-handler policy. The handler
// stays thin around it: decode → call service → translate errors → apply the
// presence overlay.
type Service interface {
	// Register validates in (name/os/arch required after trim) and persists a
	// new node. Returns ErrInvalidNode on validation failure.
	Register(ctx context.Context, in RegisterInput) (Node, error)

	// List returns every node, newest-first.
	List(ctx context.Context) ([]Node, error)

	// Get returns the node with the digest of its active enrollment, when present.
	Get(ctx context.Context, id string) (Node, error)

	GetByPairingCorrelation(ctx context.Context, correlationID string) (Node, error)

	// Update validates (id + name required) and persists the editable surface.
	Update(ctx context.Context, in UpdateInput) (Node, error)
	UpdateCAS(ctx context.Context, in UpdateCASInput) (UpdateCASResult, error)
	UpdateArchitecture(ctx context.Context, id, machineArch, binaryArch string) error
	SetEnrollmentGeneration(ctx context.Context, id string, generation int64) (Node, error)

	// Revoke severs a node (idempotent). Returns ErrNodeNotFound when unknown.
	Revoke(ctx context.Context, id string) (Node, error)
	Remove(ctx context.Context, id string) error
}

const UpdateNodeSubject = "registry.node.owner-fields"

func (s *service) UpdateCAS(ctx context.Context, in UpdateCASInput) (UpdateCASResult, error) {
	id := strings.TrimSpace(in.Update.ID)
	if id == "" {
		return UpdateCASResult{}, ErrInvalidNode{Field: "id", Reason: "required"}
	}
	if in.ActorID == "" {
		return UpdateCASResult{}, ErrInvalidNode{Field: "actor_id", Reason: "authenticated owner identity required"}
	}
	if strings.TrimSpace(in.RequestID) == "" {
		return UpdateCASResult{}, ErrInvalidNode{Field: "request_id", Reason: "required"}
	}
	if in.ExpectedRevision <= 0 {
		return UpdateCASResult{}, ErrInvalidNode{Field: "expected_revision", Reason: "must be positive"}
	}
	name := strings.TrimSpace(in.Update.Name)
	if name == "" {
		return UpdateCASResult{}, ErrInvalidNode{Field: "name", Reason: "required"}
	}
	if err := s.validateScopes(in.Update.Scopes); err != nil {
		return UpdateCASResult{}, err
	}
	current, err := s.repo.Get(ctx, id)
	if err != nil {
		return UpdateCASResult{}, err
	}
	kind := strings.TrimSpace(in.Update.Kind)
	if kind == "" {
		kind = current.Kind
	}
	tier := strings.TrimSpace(in.Update.DeploymentTier)
	if tier == "" {
		tier = current.DeploymentTier
	}
	if !ValidKind(kind) {
		return UpdateCASResult{}, ErrInvalidNode{Field: "kind", Reason: "must be agent, ssh, attached, or control_plane"}
	}
	if tier != "" && !validDeploymentTier(tier) {
		return UpdateCASResult{}, ErrInvalidNode{Field: "deployment_tier", Reason: "must be local, vps, or test-device"}
	}
	caps, scopes := trimAll(in.Update.Capabilities), trimAll(in.Update.Scopes)
	payload := struct {
		ID, Name, Endpoint             string
		Capabilities, Scopes           []string
		Revision, Kind, DeploymentTier string
	}{id, name, strings.TrimSpace(in.Update.Endpoint), caps, scopes, strings.TrimSpace(in.Update.Revision), kind, tier}
	b, err := json.Marshal(payload)
	if err != nil {
		return UpdateCASResult{}, err
	}
	sum := sha256.Sum256(b)
	n := current
	n.Name = name
	n.Endpoint = payload.Endpoint
	n.Capabilities = caps
	n.Scopes = scopes
	n.Revision = payload.Revision
	n.Kind = kind
	n.DeploymentTier = tier
	return s.repo.UpdateCAS(ctx, CASMutation{ActorID: in.ActorID, RequestID: strings.TrimSpace(in.RequestID), TargetID: id, Subject: UpdateNodeSubject, ExpectedRevision: in.ExpectedRevision, PayloadDigest: hex.EncodeToString(sum[:]), Node: n})
}

type service struct {
	repo          Repository
	validateGrant func([]string) error
	keys          EnrollmentKeys
}

type Option func(*service)

// EnrollmentKeys reads the public half of the active pairing. The registry
// never persists another copy or accepts a key digest from an update.
type EnrollmentKeys interface {
	ActivePublicKey(context.Context, string) (ed25519.PublicKey, bool, error)
}

// EnrollmentRegistry is the source for authenticated node requests. Using
// the pairing table alone would leave a revoked node able to reconnect if
// its key cleanup were interrupted.
type EnrollmentRegistry interface {
	Service
	EnrollmentKeys
	PresenceKeys() EnrollmentKeys
}

func WithEnrollmentKeys(keys EnrollmentKeys) Option {
	return func(s *service) { s.keys = keys }
}

// WithGrantValidator supplies the catalog-derived write-time authority gate.
func WithGrantValidator(validate func([]string) error) Option {
	return func(s *service) { s.validateGrant = validate }
}

// NewService constructs the production Service. Non-empty grants fail closed
// unless the caller supplies the repository catalog validator.
func NewService(repo Repository, opts ...Option) EnrollmentRegistry {
	s := &service{repo: repo}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Compile-time guarantee.
var _ Service = (*service)(nil)

func (s *service) Register(ctx context.Context, in RegisterInput) (Node, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Node{}, ErrInvalidNode{Field: "name", Reason: "required"}
	}
	os := strings.TrimSpace(in.OS)
	if os == "" {
		return Node{}, ErrInvalidNode{Field: "os", Reason: "required"}
	}
	arch := strings.TrimSpace(in.Arch)
	if arch == "" {
		return Node{}, ErrInvalidNode{Field: "arch", Reason: "required"}
	}
	machineArch := strings.TrimSpace(in.MachineArch)
	if machineArch != "" {
		// Keep the legacy arch projection useful to older consumers: it is the
		// host architecture, never the translated agent binary architecture.
		arch = machineArch
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = KindAgent
	}
	if !ValidKind(kind) {
		return Node{}, ErrInvalidNode{Field: "kind", Reason: "must be agent, ssh, attached, or control_plane"}
	}
	tier := strings.TrimSpace(in.DeploymentTier)
	if tier != "" && !validDeploymentTier(tier) {
		return Node{}, ErrInvalidNode{Field: "deployment_tier", Reason: "must be local, vps, or test-device"}
	}
	if err := s.validateScopes(in.Scopes); err != nil {
		return Node{}, err
	}
	correlationID := strings.TrimSpace(in.PairingCorrelationID)
	node, err := s.repo.Create(ctx, Node{
		Name:                 name,
		Kind:                 kind,
		DeploymentTier:       tier,
		OS:                   os,
		Arch:                 arch,
		MachineArch:          machineArch,
		BinaryArch:           strings.TrimSpace(in.BinaryArch),
		Endpoint:             strings.TrimSpace(in.Endpoint),
		Capabilities:         trimAll(in.Capabilities),
		Scopes:               trimAll(in.Scopes),
		PairingCorrelationID: correlationID,
	})
	if err != nil && correlationID != "" {
		// Enrollment correlation is the idempotency key for node creation:
		// concurrent or retried pairing sagas converge on the first node the
		// unique index accepted instead of surfacing a constraint error or
		// minting a duplicate node.
		if existing, getErr := s.repo.GetByPairingCorrelation(ctx, correlationID); getErr == nil {
			return existing, nil
		}
	}
	return node, err
}

func (s *service) UpdateArchitecture(ctx context.Context, id, machineArch, binaryArch string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrInvalidNode{Field: "id", Reason: "required"}
	}
	return s.repo.UpdateArchitecture(ctx, id, strings.TrimSpace(machineArch), strings.TrimSpace(binaryArch))
}

// SetEnrollmentGeneration is an internal owner operation called only after
// Machine lineage has assigned its generation. Callers cannot choose a value
// through RegisterNode or UpdateNode.
func (s *service) SetEnrollmentGeneration(ctx context.Context, id string, generation int64) (Node, error) {
	id = strings.TrimSpace(id)
	if id == "" || generation <= 0 {
		return Node{}, ErrInvalidNode{Field: "enrollment_generation", Reason: "node id and positive Bridge-assigned generation are required"}
	}
	return s.repo.SetEnrollmentGeneration(ctx, id, generation)
}

func (s *service) List(ctx context.Context) ([]Node, error) {
	return s.repo.List(ctx)
}

func (s *service) Get(ctx context.Context, id string) (Node, error) {
	node, key, err := s.enrollment(ctx, id, false)
	node.EnrollmentKeyDigest = jobcase.KeyDigest(key)
	return node, err
}

func (s *service) ActivePublicKey(ctx context.Context, id string) (ed25519.PublicKey, bool, error) {
	return s.activeKey(ctx, id, false)
}

// PresenceKeys also accepts the controller's paired presence agent. Its key
// never becomes a worker enrollment digest or authenticates a work request.
func (s *service) PresenceKeys() EnrollmentKeys { return presenceKeys{s} }

type presenceKeys struct{ registry *service }

func (p presenceKeys) ActivePublicKey(ctx context.Context, id string) (ed25519.PublicKey, bool, error) {
	return p.registry.activeKey(ctx, id, true)
}

func (s *service) activeKey(ctx context.Context, id string, presence bool) (ed25519.PublicKey, bool, error) {
	_, key, err := s.enrollment(ctx, id, presence)
	var missing ErrNodeNotFound
	if errors.As(err, &missing) {
		return nil, false, nil
	}
	return key, len(key) == ed25519.PublicKeySize, err
}

func (s *service) enrollment(ctx context.Context, id string, presence bool) (Node, ed25519.PublicKey, error) {
	node, err := s.repo.Get(ctx, id)
	eligible := node.Kind == KindAgent || (presence && node.Kind == KindControlPlane)
	if err != nil || node.ID != id || node.Revoked() || !eligible || s.keys == nil {
		return node, nil, err
	}
	key, active, err := s.keys.ActivePublicKey(ctx, id)
	if err != nil {
		return Node{}, nil, fmt.Errorf("read active enrollment: %w", err)
	}
	if !active || len(key) != ed25519.PublicKeySize {
		return node, nil, nil
	}
	return node, key, nil
}

func (s *service) GetByPairingCorrelation(ctx context.Context, correlationID string) (Node, error) {
	return s.repo.GetByPairingCorrelation(ctx, strings.TrimSpace(correlationID))
}

func (s *service) Update(ctx context.Context, in UpdateInput) (Node, error) {
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return Node{}, ErrInvalidNode{Field: "id", Reason: "required"}
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Node{}, ErrInvalidNode{Field: "name", Reason: "required"}
	}
	if err := s.validateScopes(in.Scopes); err != nil {
		return Node{}, err
	}
	kind := strings.TrimSpace(in.Kind)
	tier := strings.TrimSpace(in.DeploymentTier)
	if kind == "" || tier == "" {
		current, err := s.repo.Get(ctx, id)
		if err != nil {
			return Node{}, err
		}
		if kind == "" {
			kind = current.Kind
		}
		if tier == "" {
			tier = current.DeploymentTier
		}
	}
	if tier != "" && !validDeploymentTier(tier) {
		return Node{}, ErrInvalidNode{Field: "deployment_tier", Reason: "must be local, vps, or test-device"}
	}
	if !ValidKind(kind) {
		return Node{}, ErrInvalidNode{Field: "kind", Reason: "must be agent, ssh, attached, or control_plane"}
	}
	return s.repo.Update(ctx, Node{
		ID:                 id,
		Name:               name,
		Endpoint:           strings.TrimSpace(in.Endpoint),
		Capabilities:       trimAll(in.Capabilities),
		Scopes:             trimAll(in.Scopes),
		Revision:           strings.TrimSpace(in.Revision),
		Kind:               kind,
		DeploymentTier:     tier,
		ConfigurationOpID:  strings.TrimSpace(in.ConfigurationOpID),
		ConfigurationState: strings.TrimSpace(in.ConfigurationState),
		ConfigurationAt:    in.ConfigurationAt,
		ConfigurationUnmet: trimAll(in.ConfigurationUnmet),
	})
}

func validDeploymentTier(tier string) bool {
	switch tier {
	case "local", "vps", "test-device":
		return true
	default:
		return false
	}
}

func (s *service) validateScopes(scopes []string) error {
	if len(scopes) == 0 {
		return nil
	}
	if s.validateGrant == nil {
		return ErrInvalidGrant{Scope: scopes[0], Reason: "catalog grant validator is not configured"}
	}
	return s.validateGrant(scopes)
}

// NewCatalogGrantValidator creates the one write-time vocabulary gate used by
// registry and pairing. Catalog scopes and their two wildcard forms are valid;
// Bridge's session transport capability is the sole non-command grant.
func NewCatalogGrantValidator(catalog scopecatalog.Catalog) func([]string) error {
	namespaces := make(map[string]struct{})
	for _, scope := range catalog.Scopes {
		namespaces[scope.Scenario] = struct{}{}
	}
	for _, omitted := range catalog.OmittedResolutions {
		namespaces[omitted.Scenario] = struct{}{}
	}
	return func(scopes []string) error {
		for _, scope := range scopes {
			if err := validateGrant(scope, catalog, namespaces); err != nil {
				return err
			}
		}
		return nil
	}
}

func validateGrant(scope string, catalog scopecatalog.Catalog, namespaces map[string]struct{}) error {
	if scope == "" {
		return ErrInvalidGrant{Scope: scope, Reason: "empty grants are not allowed"}
	}
	if scope != strings.TrimSpace(scope) {
		return ErrInvalidGrant{Scope: scope, Reason: "leading or trailing whitespace is not allowed"}
	}
	if strings.Contains(scope, " ") {
		return ErrInvalidGrant{Scope: scope, Reason: "command-named grants are not allowed; use <namespace>:<effect>"}
	}
	if scope == "*" || catalog.HasScope(scope) {
		return nil
	}
	namespace, effect, ok := strings.Cut(scope, ":")
	if !ok || namespace == "" || effect == "" || strings.Contains(effect, ":") {
		return ErrInvalidGrant{Scope: scope, Reason: "must be *, <namespace>:<effect>, <namespace>:*, or *:<effect>"}
	}
	if effect == "*" {
		if _, exists := namespaces[namespace]; exists && namespace != "*" {
			return nil
		}
		return ErrInvalidGrant{Scope: scope, Reason: fmt.Sprintf("namespace %q does not exist in the derived catalog", namespace)}
	}
	if namespace == "*" && validEffect(effect) {
		return nil
	}
	return ErrInvalidGrant{Scope: scope, Reason: "scope is not present in the derived catalog"}
}

func validEffect(effect string) bool {
	return effect == string(scopecatalog.EffectRead) || effect == string(scopecatalog.EffectWrite) || effect == string(scopecatalog.EffectDestructive)
}

func (s *service) Revoke(ctx context.Context, id string) (Node, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Node{}, ErrInvalidNode{Field: "id", Reason: "required"}
	}
	return s.repo.Revoke(ctx, id)
}

func (s *service) Remove(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrInvalidNode{Field: "id", Reason: "required"}
	}
	return s.repo.Remove(ctx, id)
}

// trimAll trims each element and drops empties. Scope inputs have already
// passed the strict non-normalizing validator before they reach this helper.
func trimAll(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, v := range in {
		if t := strings.TrimSpace(v); t != "" {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
