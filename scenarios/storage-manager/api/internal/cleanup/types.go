package cleanup

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

// SafetyTier describes the highest-risk effect a provider may perform.
type SafetyTier string

const (
	SafetyTierSafe SafetyTier = "safe"
	// SafetyTierRegenerable is autonomous only when the provider also proves
	// that its root is contained, derived, and not protected by a lease.
	SafetyTierRegenerable   SafetyTier = "regenerable"
	SafetyTierSafeWithOwner SafetyTier = "safe_with_owner"
	SafetyTierConditional   SafetyTier = "conditional"
	SafetyTierForbidden     SafetyTier = "forbidden"
)

// ApprovalMode is the policy gate required before Apply can run.
type ApprovalMode string

const (
	ApprovalModeNone     ApprovalMode = "none"
	ApprovalModeOwner    ApprovalMode = "owner"
	ApprovalModeOperator ApprovalMode = "operator"
	ApprovalModeDisabled ApprovalMode = "disabled"
)

// ProviderMode describes whether a provider is enabled by default.
type ProviderMode string

const (
	ProviderModeEnabled  ProviderMode = "enabled"
	ProviderModeDisabled ProviderMode = "disabled"
)

type ProviderMetadata struct {
	ID                  string
	Name                string
	Version             string
	OwnerScenario       string
	SafetyTier          SafetyTier
	DefaultMode         ProviderMode
	DefaultApproval     ApprovalMode
	SupportedPlatforms  []string
	RequiredPrivileges  []string
	IrreversibleEffects []string
	TestSubstitute      string
	// NoLease is an explicit provider proof required for the regenerable tier.
	// A provider must not claim regenerability while a live handle can protect
	// or mutate the same bytes.
	NoLease          bool
	RegenerableProof RegenerableProof
	// OwnerBudget is an explicit owner declaration that authorizes bounded
	// pressure cleanup for a safe_with_owner provider.
	OwnerBudget bool
	// ProvenOrphanRoots names directories, inside contract-protected runtime
	// home entries, where this provider is authorized to surface individual
	// proven orphans.
	//
	// Protection exists to stop bulk age-or-size rules from walking a tree
	// whose entries are load-bearing while they exist. It was never meant to
	// stop a provider that proves a SPECIFIC entry has no owner -- the
	// repository contract says as much in its rationale for `bin`. Without
	// this declaration such a provider runs, finds the orphan, and has its
	// finding silently dropped at the orchestration boundary, which is how a
	// detector ends up reporting nothing while the bytes stay on disk.
	//
	// The exemption is strict containment only: an item equal to, or an
	// ancestor of, a protected root is never exempt.
	ProvenOrphanRoots []string
}

// RegenerableProof records why an autonomous cache deletion is safe. All four
// properties are required; NoLease alone is not enough to establish that a
// tool can recreate the bytes or that the configured root is contained.
type RegenerableProof struct {
	Derived       bool
	ToolRecreates bool
	ExactRoot     bool
	NoLease       bool
}

func (m ProviderMetadata) Validate() error {
	checks := []func() error{
		m.validateIdentity,
		m.validateDefaults,
		m.validateSafetyPolicy,
		m.validateDeclarations,
	}
	for _, check := range checks {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

func (m ProviderMetadata) validateIdentity() error {
	switch {
	case m.ID == "":
		return errors.New("provider id is required")
	case m.Name == "":
		return fmt.Errorf("provider %q name is required", m.ID)
	case m.Version == "":
		return fmt.Errorf("provider %q version is required", m.ID)
	case m.OwnerScenario == "":
		return fmt.Errorf("provider %q owner scenario is required", m.ID)
	default:
		return nil
	}
}

func (m ProviderMetadata) validateDefaults() error {
	if !validSafetyTier(m.SafetyTier) {
		return fmt.Errorf("provider %q has invalid safety tier %q", m.ID, m.SafetyTier)
	}
	if !validProviderMode(m.DefaultMode) {
		return fmt.Errorf("provider %q has invalid default mode %q", m.ID, m.DefaultMode)
	}
	if !validApprovalMode(m.DefaultApproval) {
		return fmt.Errorf("provider %q has invalid approval mode %q", m.ID, m.DefaultApproval)
	}
	return nil
}

func (m ProviderMetadata) validateSafetyPolicy() error {
	if m.SafetyTier == SafetyTierRegenerable && !m.NoLease {
		return fmt.Errorf("regenerable provider %q must declare NoLease proof", m.ID)
	}
	if m.SafetyTier == SafetyTierRegenerable {
		proof := m.RegenerableProof
		if !proof.Derived {
			return fmt.Errorf("regenerable provider %q missing Derived proof", m.ID)
		}
		if !proof.ToolRecreates {
			return fmt.Errorf("regenerable provider %q missing ToolRecreates proof", m.ID)
		}
		if !proof.ExactRoot {
			return fmt.Errorf("regenerable provider %q missing ExactRoot proof", m.ID)
		}
		if !proof.NoLease {
			return fmt.Errorf("regenerable provider %q missing NoLease proof", m.ID)
		}
	}
	if m.SafetyTier == SafetyTierConditional && m.DefaultApproval != ApprovalModeOperator && m.DefaultApproval != ApprovalModeDisabled {
		return fmt.Errorf("conditional provider %q must require operator approval or be disabled", m.ID)
	}
	if m.SafetyTier == SafetyTierForbidden && (m.DefaultMode != ProviderModeDisabled || m.DefaultApproval != ApprovalModeDisabled) {
		return fmt.Errorf("forbidden provider %q must be disabled", m.ID)
	}
	return m.validateProvenOrphanRoots()
}

// validateProvenOrphanRoots keeps the protection exemption narrow. It is an
// authority to delete inside a tree the contract protects, so it is available
// only to an owner-approved provider and only for absolute roots.
func (m ProviderMetadata) validateProvenOrphanRoots() error {
	if len(m.ProvenOrphanRoots) == 0 {
		return nil
	}
	if m.SafetyTier != SafetyTierSafeWithOwner {
		return fmt.Errorf("provider %q may declare proven orphan roots only at the safe_with_owner tier", m.ID)
	}
	if m.DefaultApproval != ApprovalModeOwner && m.DefaultApproval != ApprovalModeOperator {
		return fmt.Errorf("provider %q must require owner or operator approval to declare proven orphan roots", m.ID)
	}
	for _, root := range m.ProvenOrphanRoots {
		if !filepath.IsAbs(root) {
			return fmt.Errorf("provider %q proven orphan root %q must be absolute", m.ID, root)
		}
	}
	return nil
}

func (m ProviderMetadata) validateDeclarations() error {
	switch {
	case len(m.SupportedPlatforms) == 0:
		return fmt.Errorf("provider %q must declare supported platforms", m.ID)
	case len(m.IrreversibleEffects) == 0:
		return fmt.Errorf("provider %q must declare irreversible effects", m.ID)
	case m.TestSubstitute == "":
		return fmt.Errorf("provider %q must declare a test substitute", m.ID)
	default:
		return nil
	}
}

func validSafetyTier(t SafetyTier) bool {
	switch t {
	case SafetyTierSafe, SafetyTierRegenerable, SafetyTierSafeWithOwner, SafetyTierConditional, SafetyTierForbidden:
		return true
	default:
		return false
	}
}

func validProviderMode(m ProviderMode) bool {
	switch m {
	case ProviderModeEnabled, ProviderModeDisabled:
		return true
	default:
		return false
	}
}

func validApprovalMode(m ApprovalMode) bool {
	switch m {
	case ApprovalModeNone, ApprovalModeOwner, ApprovalModeOperator, ApprovalModeDisabled:
		return true
	default:
		return false
	}
}

type ObservationScope struct {
	RootPaths []string
	Now       time.Time

	// CompleteCensus lets a server-owned census run without the short
	// request-oriented measurement budget. Providers still observe context
	// cancellation and safety filters; this only removes the HTTP-timeout
	// ceiling from a tracked job.
	CompleteCensus bool

	// Recovery selects the bounded pressure path. Providers may use a
	// recovery-specific, coarse-grained measurement strategy so the first
	// deletion does not wait for an exhaustive census of a large cache.
	Recovery bool
}

type EstimateRequest struct {
	Scope  ObservationScope
	Policy ProviderPolicy
}

type Estimate struct {
	ProviderID       string
	ProviderVersion  string
	EstimatedBytes   int64
	ItemCount        int
	RequiresApproval bool
	BlockedReason    string
	ObservedAt       time.Time
	MinAge           time.Duration
	KeepCount        int
	MaxBytes         int64
	// Notices are one-time operator facts found while measuring, such as
	// entries that need elevation. They never block or explain a skip.
	Notices []string
}

type PreviewRequest struct {
	Scope    ObservationScope
	Policy   ProviderPolicy
	Estimate Estimate
}

type PreviewItem struct {
	ID          string
	Path        string
	Description string
	Bytes       int64
	Action      string
	SafetyTier  SafetyTier
	Identity    string
	ModTime     time.Time
}

type Preview struct {
	ProviderID      string
	ProviderVersion string
	Items           []PreviewItem
	Warnings        []string
	BlockedReason   string
	// Notices carry one-time operator facts; see Estimate.Notices.
	Notices []string
	// OwnerPolicy preserves the exact policy the owner used to produce the
	// preview so Apply can revalidate against the same bounds.
	MinAge time.Duration
	// TemporaryDisposableMinAge is the pressure-only freshness horizon for
	// marked build snapshots and numbered private Go work directories.
	TemporaryDisposableMinAge time.Duration
	KeepCount                 int
	MaxBytes                  int64
	// AllowSingleOvershoot permits one indivisible, provider-owned item to
	// exceed the controller batch cap. It is for atomic operations such as a
	// same-filesystem quarantine rename, a tool's own prune command, a whole
	// expired temporary tree, or one whole unit of a regenerable root proven
	// over its declared ceiling; ordinary file batches remain capped.
	AllowSingleOvershoot bool
}

type ApplyRequest struct {
	PlanID          string
	PolicyVersion   string
	ProviderVersion string
	ApprovalMode    ApprovalMode
	IdempotencyKey  string
	Preview         Preview
}

type ApplyResult struct {
	ProviderID     string
	Applied        bool
	AlreadyDone    bool
	AppliedItems   []string
	ReclaimedBytes int64
	SkippedItems   []string
	Warnings       []string
	RepairAttempts uint64
	Repairs        uint64
	RetryAttempts  uint64
}

type VerifyRequest struct {
	ApplyResult ApplyResult
}

type VerifyResult struct {
	Verified bool
	Message  string
}

type ProviderPolicy struct {
	Enabled bool
	MinAge  time.Duration
	// TemporaryDisposableMinAge is controller supplied and only applies to
	// marked build snapshots and numbered private Go work directories under pressure.
	TemporaryDisposableMinAge time.Duration `json:"-"`
	MaxBytes                  int64
	ApprovalMode              ApprovalMode
	// AllowFreshReclaim is an internal controller capability used only for a
	// named hot child of the governed temporary root. It is never operator
	// configurable and is not part of any wire contract.
	AllowFreshReclaim bool `json:"-"`
}

// Provider is intentionally preview-first. Apply-only implementations cannot
// satisfy this interface.
type Provider interface {
	Metadata() ProviderMetadata
	Estimate(ctx context.Context, req EstimateRequest) (Estimate, error)
	Preview(ctx context.Context, req PreviewRequest) (Preview, error)
	Apply(ctx context.Context, req ApplyRequest) (ApplyResult, error)
	Verify(ctx context.Context, req VerifyRequest) (VerifyResult, error)
}

func ValidateProvider(p Provider) error {
	if p == nil {
		return errors.New("provider is nil")
	}
	return p.Metadata().Validate()
}

// Clone returns a deep-enough copy of a Preview that the caller may append to
// or modify its slices without affecting the original.
//
// This exists because a cached measurement is handed to more than one caller
// (a plan asks for an estimate and a preview from the same result). Returning
// the same backing arrays would let one caller's append corrupt what the other
// sees — the classic aliasing bug, and a particularly bad one here because the
// slice in question is a list of files about to be deleted.
func (p Preview) Clone() Preview {
	out := p
	if p.Items != nil {
		out.Items = append([]PreviewItem(nil), p.Items...)
	}
	if p.Warnings != nil {
		out.Warnings = append([]string(nil), p.Warnings...)
	}
	if p.Notices != nil {
		out.Notices = append([]string(nil), p.Notices...)
	}
	return out
}
