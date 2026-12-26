//nolint:gofumpt // golangci-lint's bundled formatter disagrees with the pinned formatter.
package main

import (
	"context"
	"net/http"
	"time"

	"github.com/gorilla/mux"
)

// accessExitReport is the result of "Everyone out": how many grants and live
// sessions were ended. It carries counts only, never names.
type accessExitReport struct {
	DisabledRules   int `json:"disabled_rules"`
	RestrictedItems int `json:"restricted_items"`
	RevokedGrants   int `json:"revoked_grants"`
	ClosedSessions  int `json:"closed_sessions"`
}

// accessSummary answers "is anything waiting, and who is inside" without a
// single name, so a locked vault can still say how many. Every field is a
// count.
type accessSummary struct {
	InsideAgents int `json:"inside_agents"`
	PendingAsks  int `json:"pending_asks"`
	ActiveGrants int `json:"active_grants"`
	OpenSessions int `json:"open_sessions"`
}

// exitEveryone ends every grant and every live session for one workspace. It is
// the redesign's "Everyone out": one action, and it deliberately does not read
// or change the vault lock, because shutting a door is always safe. It returns
// counts so the screen can say what it did.
func (p *PasswordManager) exitEveryone(ctx context.Context, workspace string) (accessExitReport, error) {
	p.policyMu.Lock()
	defer p.policyMu.Unlock()
	report := accessExitReport{}
	// Browser and SSH sessions live only in memory in both storage modes, so
	// the sweep runs regardless. A trusted executor is asked to close any it
	// was driving, after the handle state is already terminal, so a late fill
	// cannot race the close.
	p.credentialUseMu.Lock()
	// Commit revocations while new sessions are excluded. Release this lock
	// before calling the browser driver, which can block on a remote device.
	if !p.memory {
		if err := p.revokeWorkspaceSQL(ctx, workspace, &report); err != nil {
			p.credentialUseMu.Unlock()
			return report, err
		}
	}
	p.mu.Lock()
	toClose := p.endActiveHandles(workspace, &report)
	if p.memory {
		_ = p.revokeSteps(ctx, nil, workspace, "")
		p.demoteAutomaticAccess(workspace, &report)
		p.revokeWorkspaceMemory(workspace, &report)
	}
	executor := p.browserExec
	p.mu.Unlock()
	p.credentialUseMu.Unlock()
	if executor != nil {
		for _, session := range toClose {
			_ = executor.Close(ctx, session)
		}
	}
	return report, nil
}

// summarizeAccess counts what is waiting and open for one workspace. It never
// returns a principal, an item, or an origin, so it is safe to show while the
// vault is locked.
func (p *PasswordManager) summarizeAccess(ctx context.Context, workspace string) (accessSummary, error) {
	now := time.Now().UTC()
	live, err := p.liveAccess(ctx, workspace, now)
	if err != nil {
		return accessSummary{}, err
	}
	summary := accessSummary{InsideAgents: len(live.byAgent), OpenSessions: live.sessions}
	if p.memory {
		p.mu.RLock()
		defer p.mu.RUnlock()
		summary.PendingAsks = p.pendingAskCount(workspace, now)
		for _, grant := range p.grants {
			if grant.WorkspaceID == workspace && grant.Status == "active" && grantAvailable(grant) && now.Before(grant.ExpiresAt) {
				summary.ActiveGrants++
			}
		}
		return summary, nil
	}
	err = p.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM pm_access_requests WHERE workspace_id=$1 AND status IN ('pending','owner_turn') AND expires_at > CURRENT_TIMESTAMP),
		(SELECT COUNT(*) FROM pm_grants WHERE workspace_id=$1 AND status='active' AND (one_use=FALSE OR use_count=0) AND expires_at > CURRENT_TIMESTAMP)`,
		workspace).Scan(&summary.PendingAsks, &summary.ActiveGrants)
	return summary, err
}

// exitAllAccess is the handler for "Everyone out". It needs the same approver
// role as a grant, is recorded, and works whether the vault is locked or open.
func (h *passwordManagerHandlers) exitAllAccess(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	report, err := h.manager.exitEveryone(r.Context(), workspace)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), auditEvent{
		WorkspaceID: workspace, ActorID: actor, Action: "access.exit_all", Outcome: "success",
		Detail: "every grant and live session ended on request",
	})
	writeJSON(w, http.StatusOK, report)
}

// accessSummaryHandler reports the counts behind the lock screen.
func (h *passwordManagerHandlers) accessSummaryHandler(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	summary, err := h.manager.summarizeAccess(r.Context(), workspace)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

// registerAccessControlRoutes wires "Everyone out" and the names-free summary.
func (h *passwordManagerHandlers) registerAccessControlRoutes(r *mux.Router) {
	r.HandleFunc("/access/exit-all", h.exitAllAccess).Methods(http.MethodPost)
	r.HandleFunc("/access/summary", h.accessSummaryHandler).Methods(http.MethodGet)
}

func (p *PasswordManager) revokeWorkspaceSQL(ctx context.Context, workspace string, report *accessExitReport) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockAgentPolicy(ctx, tx, workspace); err != nil {
		return err
	}
	if err := p.revokeSteps(ctx, tx, workspace, ""); err != nil {
		return err
	}
	for _, change := range []struct {
		query string
		count *int
	}{
		{`UPDATE pm_grants SET status='revoked' WHERE workspace_id=$1 AND status='active'`, &report.RevokedGrants},
		{`UPDATE pm_broker_sessions SET status='revoked' WHERE workspace_id=$1 AND status='active'`, &report.ClosedSessions},
		{`UPDATE pm_agent_rules SET mode='ask_first',expires_unix=0 WHERE workspace_id=$1 AND mode='always'`, &report.DisabledRules},
		{`UPDATE pm_items SET who='some_agents',version=version+1 WHERE workspace_id=$1 AND who='every_agent'`, &report.RestrictedItems},
	} {
		result, err := tx.ExecContext(ctx, change.query, workspace)
		if err != nil {
			return err
		}
		n, _ := result.RowsAffected()
		*change.count = int(n)
	}
	return tx.Commit()
}

func (p *PasswordManager) demoteAutomaticAccess(workspace string, report *accessExitReport) {
	for key, r := range p.agentRules {
		if key[0] == workspace && r.Mode == "always" {
			r.Mode = "ask_first"
			r.Expires = nil
			p.agentRules[key] = r
			report.DisabledRules++
		}
	}
	for id, item := range p.items {
		if item.Workspace == workspace && item.Meta.Who == itemWhoEveryAgent {
			item.Meta.Who = itemWhoSomeAgents
			item.Meta.Revision++
			p.items[id] = item
			report.RestrictedItems++
		}
	}
}

func (p *PasswordManager) revokeWorkspaceMemory(workspace string, report *accessExitReport) {
	for id, grant := range p.grants {
		if grant.WorkspaceID == workspace && grant.Status == "active" {
			grant.Status = "revoked"
			p.grants[id] = grant
			report.RevokedGrants++
		}
	}
	for id, session := range p.brokers {
		if session.Workspace == workspace && session.Status == "active" {
			session.Status = "revoked"
			p.brokers[id] = session
			report.ClosedSessions++
		}
	}
}

func (p *PasswordManager) endActiveHandles(workspace string, report *accessExitReport) []browserSession {
	toClose := make([]browserSession, 0)
	for id, session := range p.browsers {
		if session.Workspace == workspace && session.Status == "active" {
			session.Status = "revoked"
			session.Filled = nil
			p.browsers[id] = session
			toClose = append(toClose, session)
			report.ClosedSessions++
		}
	}
	for id, session := range p.sshSigners {
		if session.Workspace == workspace && session.Status == "active" {
			session.Status = "revoked"
			p.sshSigners[id] = session
			report.ClosedSessions++
		}
	}
	return toClose
}

func (p *PasswordManager) pendingAskCount(workspace string, now time.Time) int {
	count := 0
	for _, request := range p.requests {
		if request.WorkspaceID == workspace && request.awaitingOwner() && now.Before(request.ExpiresAt) {
			count++
		}
	}
	return count
}
