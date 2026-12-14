// Package permissionpolicy owns Notification Hub's inspectable permission
// catalog, approval-gated change proposals, and atomic local persistence.
// Authorization of the calling identity belongs to the authenticated API
// boundary; this package validates policy state and approval evidence.
package permissionpolicy

import "time"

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
// once for every applied update, never for a proposal or approval alone.
type Policy struct {
	Revision                             int64              `json:"revision"`
	UpdatedAt                            string             `json:"updatedAt"`
	UpdatedBy                            string             `json:"updatedBy"`
	StewardChangePermissionDisabledUntil string             `json:"stewardChangePermissionDisabledUntil"`
	Permissions                          []Permission       `json:"permissions"`
	CatalogDigest                        string             `json:"catalogDigest,omitempty"`
	Status                               string             `json:"status,omitempty"`
	Diagnostic                           string             `json:"diagnostic,omitempty"`
	History                              []PermissionChange `json:"history,omitempty"`
}

// PermissionChange matches the proto PermissionChange projection.
type PermissionChange struct {
	Revision      int64  `json:"revision"`
	ChangedAt     string `json:"changedAt"`
	ChangedBy     string `json:"changedBy"`
	ApprovalAskID string `json:"approvalAskId"`
	Summary       string `json:"summary"`
}

// Allows returns true only for a matching enabled catalog entry whose
// disabled-until condition has elapsed. A timestamp never changes Enabled.
func (policy Policy) Allows(actor, resource, action string, now time.Time) bool {
	for _, permission := range policy.Permissions {
		if permission.Actor != actor || permission.Resource != resource {
			continue
		}
		if !permissionEnabled(policy, permission.ID, now.UTC()) {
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
	Status           ProposalStatus    `json:"status"`
	RequestedAt      string            `json:"requestedAt"`
	Approval         *ApprovalEvidence `json:"approval,omitempty"`
	AppliedAt        string            `json:"appliedAt,omitempty"`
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
	Policy    Policy       `json:"policy"`
	Proposals []Proposal   `json:"proposals"`
	History   []AuditEntry `json:"history"`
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
