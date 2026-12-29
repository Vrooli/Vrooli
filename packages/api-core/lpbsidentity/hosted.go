package lpbsidentity

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/principalrole"
)

// HostedAccount identifies a registered installation. Its only authority is
// the approval protocol, never inference, billing, or a website session.
var HostedAccount = principalrole.NewRole(Audience, "lpbs:account.hosted-read", Resource, "-hosted-account", "Scoped read-only account approval")

const HostedAccountPath = "/api/v1/auth/hosted/device"

// Hosted grant scopes share one approval protocol. The scope is part of every
// binding, so a request approved for one scope never redeems as another.
const (
	// HostedScopeRead shares plan and balance for one hour. It cannot spend.
	HostedScopeRead = "account:read"
	// HostedScopeConnect signs the requesting machine in with an ordinary,
	// refreshable customer session. It spends credits only through the
	// account's own spending caps and is revocable from either side.
	HostedScopeConnect = "account:connect"
)

// ReaderScopeMetricsRead is what an LPBS reader token may do: read metrics.
const ReaderScopeMetricsRead = "metrics:read"

// GrantScopes lists every scope LPBS itself issues. No CLI manifest declares
// them, so checks of the scope vocabulary read them here.
func GrantScopes() []string {
	return []string{HostedScopeRead, HostedScopeConnect, ReaderScopeMetricsRead}
}

// hostedConnectClients may request HostedScopeConnect. Only products that run
// metered work on the customer's behalf belong here; a registration must also
// list the scope before LPBS accepts it.
var hostedConnectClients = map[string]bool{"web-console": true}

// HostedScopeAllowed is the closed product policy for a hosted grant scope.
func HostedScopeAllowed(client, scope string) bool {
	if HostedClientName(client) == "" {
		return false
	}
	switch scope {
	case HostedScopeRead:
		return true
	case HostedScopeConnect:
		return hostedConnectClients[client]
	}
	return false
}

// HostedRequest is a server-to-server message. Tenant and installation are
// derived by LPBS from the authenticated caller's registration.
type HostedRequest struct {
	Action string `json:"action"`
	// Scope selects the grant. Empty means HostedScopeRead for older clients.
	Scope     string `json:"scope,omitempty"`
	Principal string `json:"principal"`
	Workspace string `json:"workspace"`
	Challenge string `json:"challenge,omitempty"`
	RequestID string `json:"request_id,omitempty"`
	Verifier  string `json:"verifier,omitempty"`
	Secret    string `json:"secret,omitempty"`
}

// HostedSummary is the read-only account projection. Encode ledger units as
// decimal text so a browser cannot silently round an int64 balance.
type HostedSummary struct {
	PlanTier                 string  `json:"plan_tier"`
	SubscriptionState        string  `json:"subscription_state"`
	BalanceCredits           int64   `json:"balance_credits,string"`
	DisplayCreditsMultiplier float64 `json:"display_credits_multiplier"`
	DisplayCreditsLabel      string  `json:"display_credits_label"`
	// Supporter is true when the owner verified a completed one-time supporter
	// contribution receipt for this account. It does not imply a subscription.
	Supporter bool `json:"supporter"`
}

// A missing ledger value must never become an authoritative zero when
// a hosted client decodes and forwards the issuer response.
func (s *HostedSummary) UnmarshalJSON(data []byte) error {
	type fields HostedSummary
	var wire struct {
		fields
		Balance *int64 `json:"balance_credits,string"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if wire.Balance == nil {
		return errors.New("missing hosted credit balance")
	}
	*s = HostedSummary(wire.fields)
	s.BalanceCredits = *wire.Balance
	return nil
}

type HostedResponse struct {
	Summary   *HostedSummary `json:"summary,omitempty"`
	Status    string         `json:"status"`
	RequestID string         `json:"request_id,omitempty"`
	ExpiresAt *time.Time     `json:"expires_at,omitempty"`
	Secret    string         `json:"secret,omitempty"`
	// RefreshToken is returned once, to the registered server, when a
	// HostedScopeConnect approval is consumed. It never reaches a browser.
	RefreshToken string `json:"refresh_token,omitempty"`
}

// HostedClientName is the closed set of products allowed to request an
// account summary. The caller must also verify the installation registration.
var hostedClients = map[string]string{
	"web-console":    "Aquila",
	"system-monitor": "Vega",
	"prompt-manager": "Prompt Manager",
}

func HostedClientName(client string) string { return hostedClients[client] }

// HostedClientFromSource identifies a product from a verified installation principal.
func HostedClientFromSource(source string) string {
	for client := range hostedClients {
		if suffix, ok := strings.CutPrefix(source, client+"-"); ok && strings.TrimSpace(suffix) != "" {
			return client
		}
	}
	return ""
}
