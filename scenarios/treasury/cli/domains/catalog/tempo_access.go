package catalog

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliutil"
)

// Diagnostic only. Agent Manager still verifies the identity pair and Treasury
// enforces the budget, mandate, wallet binding and settlement signature.
type runAccess struct {
	RunID    string `json:"run_id,omitempty"`
	selector string
	State    string `json:"state"`
	Next     string `json:"next_action"`
}

func currentRunAccess() runAccess {
	env := cliutil.DetectIdentity()
	if !env.IsIdentityPresent() {
		return runAccess{State: "no_agent_identity", Next: "Use an owner-bound Agent Manager run with treasury:write for managed payments."}
	}
	result, err := env.VerifyIdentity()
	if err != nil {
		result = nil
	}
	return resolveRunSelector(result, time.Now(), os.Getenv(cliutil.AgentSessionEnv), os.Getenv("TREASURY_BUDGET_ID"), func() ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, "vrooli", "agent", "list", "--json").Output()
	})
}

func assessRun(result *cliutil.VerifyResult, now time.Time, session, budget string) runAccess {
	if result == nil || !result.Valid || result.Claims == nil || strings.TrimSpace(result.Claims.RunID) == "" || result.Claims.ExpiresAt <= now.Unix() {
		return runAccess{State: "identity_unverified", Next: "Check Agent Manager availability and renew the run identity before requesting review."}
	}
	claims := result.Claims
	if strings.TrimSpace(claims.Subject) == "" {
		return runAccess{State: "owner_missing", Next: "Launch an owner-bound Agent Manager run with treasury:write. Approval alone cannot give this session an owner."}
	}
	// Recognize the capability forms accepted by Agent Manager for this one scope.
	if !slices.ContainsFunc(claims.Scopes, func(scope string) bool {
		switch scope {
		case "treasury:write", "treasury:*", "*:write", "*:*", "*":
			return true
		}
		return false
	}) {
		return runAccess{State: "capability_missing", Next: "Use an owner-bound run commissioned with treasury:write for Treasury session signing."}
	}
	if !mandateID.MatchString(session) {
		return runAccess{State: "session_missing", Next: "Owner and capability verified. No unique active host lease found for this run. Check vrooli agent list --json before requesting review."}
	}
	if !mandateID.MatchString(budget) {
		return runAccess{State: "budget_missing", Next: "Set TREASURY_BUDGET_ID to the single budget covered by the mandate."}
	}
	return runAccess{State: "identity_checked", Next: "Check the mandate and budget wallet. Identity verification alone does not authorize payments."}
}

// vrooli agent authorize accepts a run ID for a unique active run-owned
// lease. Never infer an operator from another session or a matching PID.
func resolveRunSelector(result *cliutil.VerifyResult, now time.Time, session, budget string, list func() ([]byte, error)) runAccess {
	access := assessRun(result, now, session, budget)
	if access.State == "no_agent_identity" || access.State == "identity_unverified" {
		return access
	}
	id := result.Claims.RunID
	if access.State == "session_missing" && session == "" && launchID.MatchString(id) {
		var page struct {
			Sessions []struct {
				Status string `json:"lease_status"`
				Owner  struct{ Kind, Ref string }
			}
		}
		raw, err := list()
		if err == nil && json.Unmarshal(raw, &page) == nil {
			count := 0
			for _, lease := range page.Sessions {
				if lease.Status == "active" && lease.Owner.Kind == "agent-manager-run" && lease.Owner.Ref == id {
					count++
				}
			}
			if count == 1 {
				session = id
				access = assessRun(result, now, session, budget)
			}
		}
	}
	access.RunID = id
	access.selector = session
	return access
}
