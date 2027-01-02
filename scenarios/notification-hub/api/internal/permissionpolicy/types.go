// Package permissionpolicy owns Notification Hub's inspectable permission
// catalog, approval-gated change proposals, and atomic local persistence.
// Authorization of the calling identity belongs to the authenticated API
// boundary; this package validates policy state and approval evidence.
package permissionpolicy

import (
	"os"
	"strings"
	"time"
)

const (
	OwnerActor                  = "owner"
	AgentActor                  = "agent"
	StewardActor                = "portfolio-steward"
	LevelRead                   = "read"
	LevelWrite                  = "write"
	StewardProposalPermissionID = "portfolio_steward.propose_permission_changes"
	ExpectedApprovalStatus      = "answered"
	ExpectedApprovalAnswer      = "approve"
)

// DefaultMaxProtectionSuspension bounds one protection-suspension window unless
// the host overrides it with MaxProtectionSuspensionEnv. It is a safety bound,
// not a policy: a repair window (for example two weeks) is a legitimate reason
// to suspend, but the window is never permanent and always expires on its own.
const DefaultMaxProtectionSuspension = 30 * 24 * time.Hour

// MaxProtectionSuspensionEnv overrides DefaultMaxProtectionSuspension with a Go
// duration string (for example "336h" for two weeks, "720h" for 30 days).
const MaxProtectionSuspensionEnv = "NOTIFICATION_HUB_MAX_PROTECTION_SUSPENSION"

// ProtectionsOffUntilEnv is a deployment-level protection window: an RFC3339
// instant. While it is set and in the future, the catalog's actor checks are
// suspended, exactly like an owner-set window, so whoever owns the deployment
// can relax protections by configuration without an owner API call. It is
// bounded by the same ceiling and is never persisted into the policy document.
const ProtectionsOffUntilEnv = "NOTIFICATION_HUB_PROTECTIONS_OFF_UNTIL"

// DeploymentProtectionWindow returns the deployment-configured window end and
// whether it is active at now. An absent, malformed, past, or over-ceiling
// value is inactive (fail closed to the catalog).
func DeploymentProtectionWindow(now time.Time) (time.Time, bool) {
	raw := strings.TrimSpace(os.Getenv(ProtectionsOffUntilEnv))
	if raw == "" {
		return time.Time{}, false
	}
	until, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		until, err = time.Parse(time.RFC3339Nano, raw)
	}
	if err != nil || !now.UTC().Before(until) {
		return time.Time{}, false
	}
	if until.Sub(now.UTC()) > maxProtectionSuspension() {
		return time.Time{}, false
	}
	return until, true
}

// Permission matches the proto Permission JSON shape.
type Permission struct {
	ID                       string `json:"id"`
	Title                    string `json:"title"`
	Description              string `json:"description"`
	Actor                    string `json:"actor"`
	Resource                 string `json:"resource"`
	Action                   string `json:"action"`
	Level                    string `json:"level"`
	Enabled                  bool   `json:"enabled"`
	EffectiveEnabled         bool   `json:"-"`
	OperatorApprovalRequired bool   `json:"operatorApprovalRequired"`
	DisabledUntil            string `json:"disabledUntil"`
	Rationale                string `json:"rationale"`
}

// Policy matches the proto PermissionPolicy JSON shape. Revision is advanced
// once for every applied update, never for a proposal or approval alone. The
// catalog's permissions are the single source of truth for what is enabled;
// the suspension window below is the one testing override.
type Policy struct {
	Revision    int64        `json:"revision"`
	UpdatedAt   string       `json:"updatedAt"`
	UpdatedBy   string       `json:"updatedBy"`
	Permissions []Permission `json:"permissions"`
	// ProtectionsSuspendedUntil is an RFC3339 instant; while it is strictly in
	// the future the catalog's actor checks are suspended, so every catalogued
	// action is allowed. Empty means no suspension. Authentication and coarse
	// capability are separate and are never suspended.
	ProtectionsSuspendedUntil  string             `json:"protectionsSuspendedUntil,omitempty"`
	ProtectionsSuspendedBy     string             `json:"protectionsSuspendedBy,omitempty"`
	ProtectionsSuspendedReason string             `json:"protectionsSuspendedReason,omitempty"`
	CatalogDigest              string             `json:"catalogDigest,omitempty"`
	Status                     string             `json:"status,omitempty"`
	Diagnostic                 string             `json:"diagnostic,omitempty"`
	History                    []PermissionChange `json:"history,omitempty"`
}

// PermissionChange matches the proto PermissionChange projection.
type PermissionChange struct {
	Revision      int64  `json:"revision"`
	ChangedAt     string `json:"changedAt"`
	ChangedBy     string `json:"changedBy"`
	ApprovalAskID string `json:"approvalAskId"`
	Summary       string `json:"summary"`
}

// ProtectionsSuspended reports whether the catalog's actor checks are suspended
// at now. A malformed instant is treated as not suspended (fail closed to the
// catalog), never as an open door.
func (policy Policy) ProtectionsSuspended(now time.Time) bool {
	until := strings.TrimSpace(policy.ProtectionsSuspendedUntil)
	if until == "" {
		return false
	}
	parsed, err := time.Parse(time.RFC3339Nano, until)
	if err != nil {
		return false
	}
	return now.UTC().Before(parsed)
}

// Allows returns true while a protection suspension is active, otherwise only
// for a matching enabled catalog entry whose disabled-until condition has
// elapsed. A timestamp never changes Enabled.
func (policy Policy) Allows(actor, resource, action string, now time.Time) bool {
	suspended := policy.ProtectionsSuspended(now)
	for _, permission := range policy.Permissions {
		if permission.Actor != actor || permission.Resource != resource {
			continue
		}
		if !suspended && !permissionEnabled(policy, permission.ID, now.UTC()) {
			continue
		}
		if permission.Action == action || (action == "read" && permission.Level == LevelWrite) {
			return true
		}
	}
	return false
}

type PermissionGrant struct {
	PermissionID string `json:"permissionId"`
	Enabled      bool   `json:"enabled"`
}

type ProposalStatus string

const (
	ProposalPending  ProposalStatus = "pending"
	ProposalApproved ProposalStatus = "approved"
	ProposalApplied  ProposalStatus = "applied"
)

type Proposal struct {
	AskID            string            `json:"askId"`
	ExpectedRevision int64             `json:"expectedRevision"`
	Requester        string            `json:"requester"`
	RequesterSource  string            `json:"requesterSource"`
	Recipient        string            `json:"recipient"`
	Reason           string            `json:"reason"`
	Changes          []PermissionGrant `json:"changes"`
	// SuspendedForSeconds, when non-zero, makes this a protection-suspension
	// proposal; Changes is then empty and the window opens only after approval.
	SuspendedForSeconds int               `json:"suspendedForSeconds,omitempty"`
	Status              ProposalStatus    `json:"status"`
	RequestedAt         string            `json:"requestedAt"`
	Approval            *ApprovalEvidence `json:"approval,omitempty"`
	AppliedAt           string            `json:"appliedAt,omitempty"`
}

// ApprovalEvidence is populated only after the API has read the exact Hub ask
// and verified its owner answer. The store independently checks all fields
// against the stored proposal and the configured owner identity.
type ApprovalEvidence struct {
	AskID           string `json:"askId"`
	Recipient       string `json:"recipient"`
	RequesterSource string `json:"requesterSource"`
	Status          string `json:"status"`
	Answer          string `json:"answer"`
	ApprovedBy      string `json:"approvedBy"`
	ApprovedAt      string `json:"approvedAt"`
}

type AuditEntry struct {
	At               string            `json:"at"`
	Actor            string            `json:"actor"`
	Action           string            `json:"action"`
	FromRevision     int64             `json:"fromRevision"`
	ToRevision       int64             `json:"toRevision"`
	AskID            string            `json:"askId,omitempty"`
	Reason           string            `json:"reason,omitempty"`
	Changes          []PermissionGrant `json:"changes,omitempty"`
	ApprovalEvidence *ApprovalEvidence `json:"approvalEvidence,omitempty"`
	Summary          string            `json:"summary"`
}

type document struct {
	// An explicit owner decision supersedes this particular deployment window.
	OverriddenDeploymentUntil string       `json:"overriddenDeploymentUntil,omitempty"`
	Policy                    Policy       `json:"policy"`
	Proposals                 []Proposal   `json:"proposals"`
	History                   []AuditEntry `json:"history"`
}

func clonePolicy(policy Policy) Policy {
	policy.Permissions = append([]Permission(nil), policy.Permissions...)
	return policy
}

func cloneGrants(grants []PermissionGrant) []PermissionGrant {
	return append([]PermissionGrant(nil), grants...)
}

func cloneApproval(value *ApprovalEvidence) *ApprovalEvidence {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneProposal(value Proposal) Proposal {
	value.Changes = cloneGrants(value.Changes)
	value.Approval = cloneApproval(value.Approval)
	return value
}

func cloneDocument(value document) document {
	value.Policy = clonePolicy(value.Policy)
	value.Proposals = append([]Proposal(nil), value.Proposals...)
	for i := range value.Proposals {
		value.Proposals[i] = cloneProposal(value.Proposals[i])
	}
	value.History = append([]AuditEntry(nil), value.History...)
	for i := range value.History {
		value.History[i].Changes = cloneGrants(value.History[i].Changes)
		value.History[i].ApprovalEvidence = cloneApproval(value.History[i].ApprovalEvidence)
	}
	return value
}

func formatTime(value time.Time) string { return value.UTC().Format(time.RFC3339Nano) }
