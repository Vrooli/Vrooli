// Package authority holds the Research Desk's operator-configurable authority
// policy: which research operations the Desk honours beyond an exact
// per-commission operator grant. The policy is data, embedded from
// commissioning_authority.json, so it is reviewed and changed by editing one
// file. It is consulted at the point of use (the launch admit), never baked
// into a request, and it fails closed: an unreadable default means the broad
// authority is denied and only exact per-commission grants remain.
package authority

import (
	_ "embed"
	"encoding/json"
	"strings"
	"time"
)

//go:embed commissioning_authority.json
var commissioningAuthorityJSON []byte

// CommissioningAuthority is the decoded policy document.
type CommissioningAuthority struct {
	AgentApprovals map[string]AgentApproval `json:"agentApprovals"`
	SchemaVersion  int                      `json:"schemaVersion"`
	Reviewed       string                   `json:"reviewed"`
	// ReviewAfter is the date the operator set to revisit the policy by hand.
	ReviewAfter        string `json:"reviewAfter"`
	WholeCommissioning struct {
		// Enabled delegates commissioning as a whole (any prepared commission,
		// without a per-commission grant). It is off in the shipped policy.
		Enabled bool   `json:"enabled"`
		Reason  string `json:"reason"`
	} `json:"wholeCommissioning"`
}

// defaultCommissioningAuthority decodes the embedded policy once. It is a
// variable so tests and other hosts can substitute a policy, mirroring the
// agent-harness floor-defaults seam. A decode failure yields the zero document,
// which keeps WholeCommissioningEnabled false.
var defaultCommissioningAuthority = func() CommissioningAuthority {
	var doc CommissioningAuthority
	if err := json.Unmarshal(commissioningAuthorityJSON, &doc); err != nil {
		return CommissioningAuthority{}
	}
	return doc
}

// CommissioningAuthorityData returns the embedded policy bytes so a caller can
// inspect or report the exact document the Desk honours.
func CommissioningAuthorityData() []byte { return commissioningAuthorityJSON }

// WholeCommissioningEnabled reports whether the operator's policy currently
// delegates commissioning as a whole. It is false unless the reviewed policy
// sets it true, so an exact per-commission grant stays the default route.
func WholeCommissioningEnabled() bool {
	return defaultCommissioningAuthority().WholeCommissioning.Enabled
}

// WholeCommissioningReviewAfter is the date the operator set to revisit the
// whole-commissioning authority, or "" when the policy names none.
func WholeCommissioningReviewAfter() string {
	return strings.TrimSpace(defaultCommissioningAuthority().ReviewAfter)
}

// WholeCommissioningReason is the operator's stated reason, shown in a refusal.
func WholeCommissioningReason() string {
	return strings.TrimSpace(defaultCommissioningAuthority().WholeCommissioning.Reason)
}

// DeskOwned permits verified runs to request Desk-owned work only during the exception.
type AgentApproval struct {
	DeskOwned     bool       `json:"deskOwned,omitempty"`
	Required      *bool      `json:"required"`
	OptionalUntil *time.Time `json:"optionalUntil,omitempty"`
}

func (d CommissioningAuthority) AllowsBaseline(operation string, now time.Time) bool {
	if d.SchemaVersion != 1 || (operation != "research.launch" && operation != "research.control") {
		return false
	}
	rule := d.AgentApprovals[operation]
	return rule.Required != nil && (!*rule.Required || (rule.OptionalUntil != nil && now.Before(*rule.OptionalUntil)))
}

func AllowsBaseline(operation string, now time.Time) bool {
	return defaultCommissioningAuthority().AllowsBaseline(operation, now)
}

// DeskWindow is evaluated on every admission, including the dispatch callback.
// A missing deadline can never enable standing ownerless access.
func (d CommissioningAuthority) DeskWindow(operation string, now time.Time) (time.Time, bool) {
	rule := d.AgentApprovals[operation]
	if !rule.DeskOwned || rule.OptionalUntil == nil || !now.Before(*rule.OptionalUntil) || !d.AllowsBaseline(operation, now) {
		return time.Time{}, false
	}
	return *rule.OptionalUntil, true
}

func DeskWindow(operation string, now time.Time) (time.Time, bool) {
	return defaultCommissioningAuthority().DeskWindow(operation, now)
}
