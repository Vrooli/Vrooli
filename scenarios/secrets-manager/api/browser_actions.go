package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/api-core/protectedbrowser"
)

func (p *PasswordManager) browserAction(ctx context.Context, workspace, actor, id string, input browserActionInput) (browserActionResult, error) {
	p.credentialUseMu.Lock()
	defer p.credentialUseMu.Unlock()
	return p.browserActionLocked(ctx, workspace, actor, id, input)
}

func (p *PasswordManager) recheckBrowserGrant(ctx context.Context, session browserSession) error {
	grant, err := p.getGrant(ctx, session.Workspace, session.GrantID)
	if err != nil {
		return errAccessDenied
	}
	meta, err := p.metadata(ctx, session.Workspace, grant.VaultID, session.ItemID)
	if err != nil || meta.Revision != session.ItemRevision || meta.Trashed {
		return errAccessDenied
	}
	if _, err := p.browserGrantChain(ctx, grant, session.Actor, session.ItemID); err != nil {
		return errAccessDenied
	}
	return nil
}

// Closing and clearing remain available after the grant is gone. Every other
// operation must recheck the original revision and every link of the grant.
func (p *PasswordManager) authorizeBrowserAction(ctx context.Context, session browserSession, input browserActionInput) error {
	if input.Action != "complete" && input.Action != "clear" {
		if err := p.recheckBrowserGrant(ctx, session); err != nil {
			return err
		}
	}
	if session.Submission != "" && (input.Action == "submit" || input.Action == "fill") {
		return errAccessDenied
	}
	switch input.Action {
	case "cookies", "evaluate", "secret_field", "dom":
		return fmt.Errorf("unsupported browser operation %q: protected executor denies cookies, DOM, and secret-field evaluation", input.Action)
	}
	return checkBrowserDocument(session, input)
}

func checkBrowserDocument(session browserSession, input browserActionInput) error {
	if strings.TrimSpace(input.Origin) == "" {
		input.Origin = session.Origin
	}
	if strings.TrimSpace(input.DocumentID) == "" {
		input.DocumentID = session.DocumentID
	}
	currentOrigin, err := normalizeCredentialOrigin(input.Origin)
	if err != nil || currentOrigin != session.Origin {
		return errBrowserAuthorizationRequired
	}
	if strings.TrimSpace(input.DocumentID) == "" || input.DocumentID != session.DocumentID {
		return errBrowserDocumentMismatch
	}
	return nil
}

func (p *PasswordManager) browserActionLocked(ctx context.Context, workspace, actor, id string, input browserActionInput) (browserActionResult, error) {
	session, err := p.browserSessionFor(workspace, actor, id)
	if err != nil {
		return browserActionResult{}, err
	}
	if err := p.authorizeBrowserAction(ctx, session, input); err != nil {
		return browserActionResult{}, err
	}
	p.mu.Lock()
	executor := p.browserExec
	p.mu.Unlock()
	if executor == nil {
		return browserActionResult{}, errCredentialExecutorUnsupported
	}
	return p.executeBrowserAction(ctx, session, executor, id, input)
}

// executeBrowserAction runs only while credentialUseMu is held. No executor
// callback may run while holding the manager's map lock.
func (p *PasswordManager) executeBrowserAction(ctx context.Context, session browserSession, executor trustedBrowserExecutor, id string, input browserActionInput) (browserActionResult, error) {
	switch input.Action {
	case "navigate":
		return p.checkBrowserNavigation(session, input)
	case "fill":
		return p.fillBrowserFields(ctx, session, executor)
	case "clear":
		return p.clearBrowserFields(ctx, session, executor)
	case "submit":
		return p.submitBrowserLogin(ctx, session, executor)
	case "confirm":
		return p.confirmBrowserLogin(ctx, session, executor, id)
	case "count-records":
		return p.countBrowserRecords(ctx, session, executor, id)
	case "complete":
		return p.closeBrowserSessionLocked(ctx, session.Workspace, session.Actor, id, "run_complete")
	default:
		return browserActionResult{}, fmt.Errorf("unsupported browser operation: %s", input.Action)
	}
}

func (p *PasswordManager) checkBrowserNavigation(session browserSession, input browserActionInput) (browserActionResult, error) {
	navigationOrigin, navErr := browserTargetOrigin(input.NavigationURL)
	if navErr != nil || navigationOrigin != session.Origin {
		return browserActionResult{}, errBrowserAuthorizationRequired
	}
	return p.browserMetadata(session, "navigation_allowed", nil), nil
}

func (p *PasswordManager) fillBrowserFields(ctx context.Context, session browserSession, executor trustedBrowserExecutor) (browserActionResult, error) {
	fields, fieldErr := p.browserSecretFields(ctx, session)
	if fieldErr != nil {
		return browserActionResult{}, fieldErr
	}
	filled, fillErr := executor.Fill(ctx, session, fields)
	for name := range fields {
		fields[name] = ""
	}
	if fillErr != nil {
		return browserActionResult{}, fillErr
	}
	p.mu.Lock()
	current := p.browsers[session.ID]
	current.Filled = append([]string(nil), filled...)
	p.browsers[session.ID] = current
	p.mu.Unlock()
	return p.browserMetadata(session, "trusted_fill", nil), nil
}

func (p *PasswordManager) clearBrowserFields(ctx context.Context, session browserSession, executor trustedBrowserExecutor) (browserActionResult, error) {
	p.mu.Lock()
	current := p.browsers[session.ID]
	filled := append([]string(nil), current.Filled...)
	current.Filled = nil
	p.browsers[session.ID] = current
	p.mu.Unlock()
	if len(filled) == 0 {
		return p.browserMetadata(session, "fields_cleared", nil), nil
	}
	if clearErr := executor.Clear(ctx, session, filled); clearErr != nil {
		return browserActionResult{}, clearErr
	}
	return p.browserMetadata(session, "fields_cleared", filled), nil
}

func (p *PasswordManager) submitBrowserLogin(ctx context.Context, session browserSession, executor trustedBrowserExecutor) (browserActionResult, error) {
	p.mu.RLock()
	filledCount := len(p.browsers[session.ID].Filled)
	p.mu.RUnlock()
	if filledCount == 0 || !session.SubmitAllowed {
		return browserActionResult{}, errAccessDenied
	}
	submission := executor.Submit(ctx, session)
	p.mu.Lock()
	updated := p.browsers[session.ID]
	updated.Submission = submission
	updated.Filled = nil
	p.browsers[session.ID] = updated
	p.mu.Unlock()
	if submission == protectedbrowser.SubmissionUncertain {
		return p.browserMetadata(session, "protected_submit_uncertain", nil), nil
	}
	if submission == protectedbrowser.SubmissionDispatched {
		return p.browserMetadata(session, "protected_submit_dispatched", nil), nil
	}
	filled := session.Filled
	if clearErr := executor.Clear(ctx, session, filled); clearErr != nil {
		return browserActionResult{}, clearErr
	}
	return p.browserMetadata(session, "login_failed_fields_cleared", filled), nil
}

func (p *PasswordManager) confirmBrowserLogin(ctx context.Context, session browserSession, executor trustedBrowserExecutor, id string) (browserActionResult, error) {
	if session.Submission != protectedbrowser.SubmissionDispatched && session.Submission != protectedbrowser.SubmissionUncertain {
		return browserActionResult{}, errAccessDenied
	}
	if executor.Confirm(ctx, session) == protectedbrowser.ConfirmationMatched {
		p.mu.Lock()
		current := p.browsers[id]
		current.Confirmed = true
		p.browsers[id] = current
		p.mu.Unlock()
		return p.browserMetadata(session, "protected_confirm_matched", nil), nil
	}
	return p.browserMetadata(session, "protected_confirm_uncertain", nil), nil
}

func (p *PasswordManager) countBrowserRecords(ctx context.Context, session browserSession, executor trustedBrowserExecutor, id string) (browserActionResult, error) {
	if !session.Confirmed {
		return browserActionResult{}, errAccessDenied
	}
	grant, err := p.getGrant(ctx, session.Workspace, session.GrantID)
	path := recordCountPath(grant.Operations)
	if err != nil || path == "" || !p.grantAllows(ctx, grant, session.Actor, session.ItemID, "count_records:"+path, time.Now().UTC()) {
		return browserActionResult{}, errAccessDenied
	}
	reader, ok := executor.(interface {
		CountRecords(context.Context, browserSession, string) (int, error)
	})
	if !ok {
		return browserActionResult{}, errCredentialExecutorUnsupported
	}
	count, err := reader.CountRecords(ctx, session, path)
	if err != nil {
		return browserActionResult{}, err
	}
	if _, err := p.browserSessionFor(session.Workspace, session.Actor, id); err != nil {
		return browserActionResult{}, err
	}
	result := p.browserMetadata(session, "protected_record_count", nil)
	result.RecordCount = &count
	return result, nil
}

func (p *PasswordManager) browserSecretFields(ctx context.Context, session browserSession) (map[string]string, error) {
	grant, err := p.getGrant(ctx, session.Workspace, session.GrantID)
	if err != nil || !p.grantAllows(ctx, grant, session.Actor, session.ItemID, "inject", time.Now().UTC()) {
		return nil, errAccessDenied
	}
	item, err := p.loadItemRecord(ctx, session.Workspace, grant.VaultID, session.ItemID)
	if err != nil {
		return nil, err
	}
	if item.Meta.Revision != session.ItemRevision || item.Meta.Trashed {
		return nil, errAccessDenied
	}
	vault, err := p.ensureVault(ctx, session.Workspace, grant.VaultID)
	if err != nil {
		return nil, err
	}
	if vault.Status == "locked" {
		return nil, errVaultLocked
	}
	fields, err := p.decrypt(grant.VaultID, session.ItemID, item.Ciphertext)
	if err != nil {
		return nil, err
	}
	return browserLoginFields(item.Meta.Username, fields)
}

func browserLoginFields(username string, fields map[string]string) (map[string]string, error) {
	defer func() {
		for name := range fields {
			fields[name] = ""
		}
	}()
	result := map[string]string{"username": username}
	if value := fields["password"]; value != "" {
		result["password"] = value
	}
	if value := fields["totp"]; value != "" {
		code, codeErr := generateTOTPCode(value, time.Now().UTC(), 30, 6, "SHA1")
		if codeErr != nil {
			return nil, codeErr
		}
		result["totp"] = code
	}
	return result, nil
}

func (p *PasswordManager) browserMetadata(session browserSession, operation string, cleared []string) browserActionResult {
	return browserActionResult{SessionID: session.ID, Status: "active", Origin: session.Origin, DocumentID: session.DocumentID, Exposure: session.Exposure, ClearedFields: append([]string(nil), cleared...), OperationClass: operation}
}

func (p *PasswordManager) closeBrowserSession(ctx context.Context, workspace, actor, id, reason string) (browserActionResult, error) {
	p.credentialUseMu.Lock()
	defer p.credentialUseMu.Unlock()
	return p.closeBrowserSessionLocked(ctx, workspace, actor, id, reason)
}

// revokeGrant revokes a grant and immediately invalidates every capability
// derived from it, including protected browser sessions.
func (p *PasswordManager) revokeGrant(ctx context.Context, workspace, id string) error {
	if p.memory {
		p.mu.Lock()
		grant, ok := p.grants[id]
		if !ok || grant.WorkspaceID != workspace {
			p.mu.Unlock()
			return sql.ErrNoRows
		}
		grant.Status = "revoked"
		p.grants[id] = grant
		p.mu.Unlock()
	} else {
		if _, err := p.getGrant(ctx, workspace, id); err != nil {
			return err
		}
		if _, err := p.db.ExecContext(ctx, `UPDATE pm_grants SET status='revoked' WHERE id=$1 AND workspace_id=$2`, id, workspace); err != nil {
			return err
		}
	}
	p.terminateCredentialUse(ctx, workspace, id, "", "grant_revoked")
	return nil
}

func (p *PasswordManager) closeBrowserSessionLocked(ctx context.Context, workspace, actor, id, reason string) (browserActionResult, error) {
	session, err := p.browserSessionFor(workspace, actor, id)
	if err != nil {
		return browserActionResult{}, err
	}
	p.mu.Lock()
	executor := p.browserExec
	session.Status = "closed"
	session.Filled = nil
	p.browsers[id] = session
	p.mu.Unlock()
	if executor != nil {
		if closeErr := executor.Close(ctx, session); closeErr != nil {
			return browserActionResult{}, closeErr
		}
	}
	p.recordAudit(ctx, auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "browser.session.close", ItemID: session.ItemID, Outcome: "success", Detail: reason})
	return p.browserMetadata(session, "closed", nil), nil
}

// A grant or vault change affects browsers and SSH signers. A verified run
// ending also invalidates the HTTP broker handles belonging to that run.
type credentialRevocation struct {
	workspace, grantID, vaultID, runID, reason string
}

func (r credentialRevocation) matches(grantID, vaultID, runID string, chain []string) bool {
	if r.runID != "" {
		return runID == r.runID
	}
	if r.vaultID != "" && vaultID == r.vaultID {
		return true
	}
	return r.grantID != "" && (grantID == r.grantID || contains(chain, r.grantID))
}

func (p *PasswordManager) terminateCredentialUse(ctx context.Context, workspace, grantID, vaultID, reason string) {
	p.invalidateCredentialHandles(ctx, credentialRevocation{workspace: workspace, grantID: grantID, vaultID: vaultID, reason: reason})
}

func (p *PasswordManager) terminateCredentialUseForRun(ctx context.Context, workspace, runID, reason string) {
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return
	}
	p.invalidateCredentialHandles(ctx, credentialRevocation{workspace: workspace, runID: runID, reason: reason})
}

// Caller holds mu. Clear all related handles before invoking any executor.
func (p *PasswordManager) invalidateBrowserAndSSHLocked(r credentialRevocation) []browserSession {
	var toClose []browserSession
	for id, session := range p.browsers {
		if session.Workspace != r.workspace || session.Status != "active" || !r.matches(session.GrantID, session.VaultID, session.RunID, session.GrantChain) {
			continue
		}
		session.Status = r.reason
		session.Filled = nil
		p.browsers[id] = session
		toClose = append(toClose, session)
	}
	for id, session := range p.sshSigners {
		if session.Workspace != r.workspace || session.Status != "active" || !r.matches(session.GrantID, session.VaultID, session.RunID, nil) {
			continue
		}
		session.Status = r.reason
		p.sshSigners[id] = session
	}
	return toClose
}

func (p *PasswordManager) invalidateRunBrokersLocked(r credentialRevocation) {
	for id, session := range p.brokers {
		if session.Workspace == r.workspace && session.RunID == r.runID && session.Status == "active" {
			session.Status = r.reason
			p.brokers[id] = session
		}
	}
}

// Keep credentialUseMu through the database update and executor teardown.
// Executor callbacks may acquire mu and must run after its release.
func (p *PasswordManager) invalidateCredentialHandles(ctx context.Context, r credentialRevocation) {
	p.credentialUseMu.Lock()
	defer p.credentialUseMu.Unlock()
	p.mu.Lock()
	executor := p.browserExec
	toClose := p.invalidateBrowserAndSSHLocked(r)
	if r.runID != "" {
		p.invalidateRunBrokersLocked(r)
	}
	p.mu.Unlock()
	if r.runID != "" && p.db != nil && !p.memory {
		_, _ = p.db.ExecContext(ctx, `UPDATE pm_broker_sessions SET status=$1 WHERE workspace_id=$2 AND run_id=$3 AND status='active'`, r.reason, r.workspace, r.runID)
	}
	if executor != nil {
		for _, session := range toClose {
			_ = executor.Close(ctx, session)
		}
	}
}
