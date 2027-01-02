package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Approval is tied to the persisted deadline and the exact ordered list.
// Retries use a separate fingerprint because an identical retry has a new clock.
func (req accessRequest) approvalDigest(target string) string {
	data, _ := json.Marshal(stepDigestFields([]any{req.ID, req.WorkspaceID, req.ReplacesID, req.GrantID, target, req.RequestedBy, req.Places, req.Reason, req.ExpiresAt.UTC(), req.Rolling, req.Kind, req.Origin, req.Username, req.SensitiveAction, req.RefusedID}, req.Proposal, req.SessionID))
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func (p *PasswordManager) checkJobAgent(ctx context.Context, workspace, actor string) error {
	if !authorizationPolicy.Current().Open() && strings.HasPrefix(actor, planetPrincipalPrefix) {
		agent, err := p.getPlanet(ctx, workspace, actor)
		if err != nil || agent.Status == "stopped" {
			return errAccessDenied
		}
	}
	return nil
}

func (req *accessRequest) describeJob() {
	req.AlwaysAllowed = len(req.Places) > 0 && req.GrantID == "" && req.SensitiveAction == "" && (req.Kind == "job" || req.Kind == "scope_change")
	req.GrantIDs = nil
	for _, place := range req.Places {
		if place.Sensitive || (place.Operation != "use" && place.Operation != "inject") {
			req.AlwaysAllowed = false
		}
		if place.GrantID != "" {
			req.GrantIDs = append(req.GrantIDs, place.GrantID)
		}
	}
}

func (p *PasswordManager) jobItem(ctx context.Context, workspace, id string) (VaultItem, error) {
	if p.memory {
		p.mu.RLock()
		defer p.mu.RUnlock()
	}
	return p.readJobItem(ctx, p.db, workspace, id)
}

// The caller holds the memory lock or supplies the transaction deciding this job.
// Scheduling a job while locked only needs metadata.
func (p *PasswordManager) readJobItem(ctx context.Context, reader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, workspace, id string,
) (VaultItem, error) {
	var item VaultItem
	if p.memory {
		record, ok := p.items[id]
		if !ok || record.Workspace != workspace {
			return item, errAccessDenied
		}
		item = record.Meta
	} else {
		err := reader.QueryRowContext(ctx, `SELECT item_type,vault_id,version,COALESCE(uri,''),who,acts_for_you,trashed FROM pm_items WHERE workspace_id=$1 AND id=$2`, workspace, id).Scan(&item.Type, &item.VaultID, &item.Revision, &item.URI, &item.Who, &item.ActsForYou, &item.Trashed)
		if errors.Is(err, sql.ErrNoRows) {
			return item, errAccessDenied
		}
		if err != nil {
			return item, err
		}
	}
	if item.Trashed || !item.visibleForJob() {
		return VaultItem{}, errAccessDenied
	}
	return item, nil
}

func (p *PasswordManager) decideJob(ctx context.Context, workspace, actor, id, digest, decision, reason, duration string) (accessRequest, error) {
	return p.answerJob(ctx, workspace, actor, id, digest, decision, reason, duration, jobLoginInput{})
}

func (p *PasswordManager) answerJob(ctx context.Context, workspace, actor, id, digest, decision, reason, duration string, login jobLoginInput) (accessRequest, error) {
	p.policyMu.Lock()
	defer p.policyMu.Unlock()
	return p.answerUnderPolicy(ctx, workspace, actor, id, digest, decision, reason, duration, login)
}

func (p *PasswordManager) answerUnderPolicy(ctx context.Context, workspace, actor, id, digest, decision, reason, duration string, login jobLoginInput) (accessRequest, error) {
	req, err := p.getAccessRequest(ctx, workspace, id)
	if err != nil {
		return accessRequest{}, err
	}
	if err := req.checkDecision(actor, digest, decision); err != nil {
		return accessRequest{}, err
	}
	if err := p.checkApprovalScope(ctx, req, decision, duration); err != nil {
		return accessRequest{}, err
	}
	if err := req.applyDuration(duration, decision); err != nil {
		return accessRequest{}, err
	}
	reason, err = req.loginDecisionReason(login, reason, decision)
	if err != nil {
		return accessRequest{}, err
	}
	decision, err = req.decisionStatus(decision, duration)
	if err != nil {
		return accessRequest{}, err
	}
	saved, err := p.decisionLogin(req, decision, login)
	if err != nil {
		return accessRequest{}, err
	}
	now := time.Now().UTC()
	req.Status, req.DecidedBy, req.DecisionReason, req.DecidedAt = decision, actor, reason, &now
	req.Places = append([]accessRequestPlace(nil), req.Places...)
	if err := p.commitAnswer(ctx, &req, duration == "once", saved); err != nil {
		return accessRequest{}, err
	}
	if saved != nil {
		p.recordAudit(ctx, auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "item.create", ItemID: saved.Meta.ID, RequestID: req.ID, Outcome: "success"})
	}
	p.signalAccessRequestChange()
	p.recordAudit(ctx, auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "access." + decision, RequestID: req.ID, Outcome: decision})
	return req, nil
}

// Lock the pending request first. Waiters see either a pending ask or the
// complete answer, even if creating the last grant fails.
func (p *PasswordManager) commitJob(ctx context.Context, req *accessRequest, once bool, saved *vaultRecord) error {
	var tx *sql.Tx
	if p.memory {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.requests[req.ID].Status != "pending" {
			return errDecisionConflict
		}
	} else {
		var err error
		tx, err = p.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if err := p.persistDecision(ctx, tx, req); err != nil {
			return err
		}
	}
	if err := p.stageDecisionLogin(ctx, tx, req, saved); err != nil {
		return err
	}
	grants, err := p.stageJobGrants(ctx, tx, req, once, saved)
	if err != nil {
		return err
	}
	if !time.Now().Before(req.ExpiresAt) {
		return errAccessDenied
	}
	if p.memory {
		p.publishMemoryDecision(req, saved, grants)

		return nil
	}
	return tx.Commit()
}

// replaceJob runs after idempotency has resolved and before publishing the
// replacement. A worker can retire only its own job, and only the grants
// created by that job. Each existing session checks its grant on use.
func (p *PasswordManager) replaceJob(ctx context.Context, tx *sql.Tx, next accessRequest, narrow bool) error {
	if next.ReplacesID == "" {
		return nil
	}
	if p.memory {
		return p.replaceMemoryJob(next, narrow)
	}
	result, err := tx.ExecContext(ctx, `UPDATE pm_access_requests SET status='superseded' WHERE id=$1 AND workspace_id=$2 AND requested_by=$3 AND (status='pending' OR (status='approved' AND NOT $4))`, next.ReplacesID, next.WorkspaceID, next.RequestedBy, narrow)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return errDecisionConflict
	}
	for _, stmt := range []string{
		`UPDATE pm_grants SET status='revoked' WHERE workspace_id=$1 AND id IN (SELECT grant_id FROM pm_access_request_items WHERE request_id=$2)`,
		`UPDATE pm_broker_sessions SET status='revoked' WHERE workspace_id=$1 AND grant_id IN (SELECT grant_id FROM pm_access_request_items WHERE request_id=$2)`,
	} {
		if _, err := tx.ExecContext(ctx, stmt, next.WorkspaceID, next.ReplacesID); err != nil {
			return err
		}
	}
	return nil
}

func (p *PasswordManager) publishJob(ctx context.Context, req accessRequest) {
	p.signalAccessRequestChange()
	if req.ReplacesID != "" {
		if old, err := p.getAccessRequest(ctx, req.WorkspaceID, req.ReplacesID); err == nil {
			for _, id := range old.GrantIDs {
				p.terminateCredentialUse(ctx, req.WorkspaceID, id, "", "job_superseded")
			}
		}
	}
	p.recordAudit(ctx, auditEvent{WorkspaceID: req.WorkspaceID, ActorID: req.RequestedBy, Action: "access.requested", RequestID: req.ID, Outcome: "pending"})
}

func (req accessRequest) checkDecision(actor, digest, decision string) error {
	if decision != "approved" && decision != "denied" {
		return errors.New("invalid access decision")
	}
	if req.RequestedBy == actor && !authorizationPolicy.Current().selfApprovalAllowed() {
		return errAccessDenied
	}
	if req.Status == "expired" || !time.Now().Before(req.ExpiresAt) {
		return errAccessDenied
	}
	if req.Status != "pending" {
		return errDecisionConflict
	}
	if !req.acceptsApprovalDigest(digest) {
		return errItemConflict
	}
	return nil
}

func (p *PasswordManager) checkJobPlaces(ctx context.Context, req accessRequest) error {
	workspace := req.WorkspaceID
	for _, place := range req.Places {
		mode, err := p.ruleMode(ctx, workspace, req.RequestedBy, place.ItemID)
		if err != nil || mode == "never" || place.Operation != "use" && p.brokerOnly(ctx, workspace, place.ItemID) {
			return errAccessDenied
		}
	}
	return p.checkJobAgent(ctx, workspace, req.RequestedBy)
}

func (p *PasswordManager) checkApprovalScope(ctx context.Context, req accessRequest, decision, duration string) error {
	workspace := req.WorkspaceID
	target := ""
	if decision != "approved" {
		return nil
	}
	if err := p.checkJobPlaces(ctx, req); err != nil {
		return err
	}
	if req.GrantID != "" {
		grant, err := p.getGrant(ctx, workspace, req.GrantID)
		if err != nil || !grantAvailable(grant) || duration == "once" {
			return errAccessDenied
		}
		target = grant.Target
		for _, place := range req.Places {
			if !p.grantAllows(ctx, grant, req.RequestedBy, place.ItemID, place.Operation, time.Now()) {
				return errAccessDenied
			}
		}
	}
	if req.RequestDigest != req.approvalDigest(target) {
		return errItemConflict
	}
	return nil
}

func (req *accessRequest) applyDuration(duration, decision string) error {
	switch duration {
	case "once", "job":
		req.Rolling = false
	case "always":
		req.Rolling = true
	case "": // Internal callers may carry an explicit choice on the original ask.
	default:
		return errors.New("invalid approval duration")
	}
	if decision == "approved" && req.Rolling && !req.AlwaysAllowed {
		return errAccessDenied
	}
	return nil
}

func (req accessRequest) loginDecisionReason(login jobLoginInput, reason, decision string) (string, error) {
	if login.LoginNewAccount {
		if req.Kind != "missing_login" || decision != "approved" {
			return "", errAccessDenied
		}
		reason = "new_account"
	} else if req.Kind == "missing_login" && reason == "new_account" {
		return "", errAccessDenied
	}
	return reason, nil
}

func (req accessRequest) decisionStatus(decision, duration string) (string, error) {
	if decision == "approved" && acknowledgementJob(req.Kind) {
		if duration == "once" {
			return "", errAccessDenied
		}
		switch req.Kind {
		case "money":
			if !req.Proposal.valid() {
				return "", errAccessDenied
			}
			decision = "authorized"
		case "hands":
			decision = "owner_turn"
		default:
			decision = "acknowledged"
		}
	}
	return decision, nil
}

func (p *PasswordManager) commitAnswer(ctx context.Context, req *accessRequest, once bool, saved *vaultRecord) error {
	var err error
	var handoff browserSession
	if req.Status == "owner_turn" && req.SessionID != "" {
		p.credentialUseMu.Lock()
		defer p.credentialUseMu.Unlock()
		handoff, err = p.handoffSession(ctx, *req, false)
		if err != nil {
			return err
		}
		p.setHandoff(handoff, req.ID)
	}
	if err := p.commitJob(ctx, req, once, saved); err != nil {
		if handoff.ID != "" {
			p.setHandoff(handoff, "")
		}
		return err
	}
	return nil
}

func (p *PasswordManager) decisionLogin(req accessRequest, decision string, login jobLoginInput) (*vaultRecord, error) {
	var saved *vaultRecord
	if decision == "approved" && loginJob(req.Kind) {
		record, err := p.prepareJobLogin(req, login)
		if err != nil {
			return nil, err
		}
		saved = &record
	} else if login.LoginPassword != "" {
		return nil, errors.New("unexpected login password")
	}
	return saved, nil
}

func (p *PasswordManager) persistDecision(ctx context.Context, tx *sql.Tx, req *accessRequest) error {
	if err := p.checkDecisionPolicy(ctx, tx, req); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE pm_access_requests SET status=$1,decided_by=$2,decision_reason=$3,decided_at=CURRENT_TIMESTAMP,rolling=$4 WHERE id=$5 AND workspace_id=$6 AND status='pending' AND expires_at>CURRENT_TIMESTAMP AND request_digest=$7`, req.Status, req.DecidedBy, req.DecisionReason, req.Rolling, req.ID, req.WorkspaceID, req.RequestDigest)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return errDecisionConflict
	}
	return nil
}

func (p *PasswordManager) preparePlaceGrant(ctx context.Context, tx *sql.Tx, req *accessRequest, place accessRequestPlace, saved *vaultRecord, once bool) (grantRecord, error) {
	var item VaultItem
	if saved != nil {
		item = saved.Meta
	} else {
		var err error
		item, err = p.readJobItem(ctx, tx, req.WorkspaceID, place.ItemID)
		if err != nil {
			return grantRecord{}, err
		}
	}
	if item.Revision != place.Revision || item.ActsForYou != place.Sensitive {
		return grantRecord{}, errItemConflict
	}
	origin, _ := credentialTarget(item.URI)
	return p.prepareGrant(ctx, req.WorkspaceID, req.DecidedBy, createGrantInput{
		VaultID: item.VaultID, ItemID: place.ItemID, PrincipalID: req.RequestedBy, PrincipalType: "agent",
		Target: origin, Operations: []string{place.Operation}, ExpiresAt: req.ExpiresAt, Rolling: req.Rolling, OneUse: once,
	})
}

func savePlaceGrant(ctx context.Context, tx *sql.Tx, req *accessRequest, i int, place accessRequestPlace, grant grantRecord) error {
	if err := insertGrant(ctx, tx, grant); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE pm_access_request_items SET grant_id=$1 WHERE request_id=$2 AND position=$3 AND item_id=$4 AND operation=$5 AND item_revision=$6`, grant.ID, req.ID, i, place.ItemID, place.Operation, place.Revision)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errItemConflict
	}
	return nil
}

func (p *PasswordManager) stageDecisionLogin(ctx context.Context, tx *sql.Tx, req *accessRequest, saved *vaultRecord) error {
	if saved != nil {
		if err := p.stageJobLogin(ctx, tx, *saved); err != nil {
			return err
		}
		req.ItemID, req.Operation = saved.Meta.ID, "inject"
		req.Places = []accessRequestPlace{{ItemID: req.ItemID, Operation: req.Operation, Revision: saved.Meta.Revision, Sensitive: saved.Meta.ActsForYou}}
		if !p.memory {
			if err := insertAccessRequestPlaces(ctx, tx, req.ID, req.Places); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *PasswordManager) stageJobGrants(ctx context.Context, tx *sql.Tx, req *accessRequest, once bool, saved *vaultRecord) ([]grantRecord, error) {
	var grants []grantRecord
	if req.Status == "approved" && req.GrantID == "" {
		for i, place := range req.Places {
			grant, err := p.preparePlaceGrant(ctx, tx, req, place, saved, once)
			if err != nil {
				return nil, err
			}
			grants = append(grants, grant)
			req.Places[i].GrantID = grant.ID
			if !p.memory {
				if err := savePlaceGrant(ctx, tx, req, i, place, grant); err != nil {
					return nil, err
				}
			}
		}
		if len(grants) == 0 {
			return nil, errAccessDenied
		}
		req.GrantID = grants[0].ID
		req.describeJob()
		if !p.memory {
			if _, err := tx.ExecContext(ctx, `UPDATE pm_access_requests SET grant_id=$1,item_id=$3,operation=$4 WHERE id=$2`, req.GrantID, req.ID, req.ItemID, req.Operation); err != nil {
				return nil, err
			}
		}
	}
	return grants, nil
}

func (p *PasswordManager) publishMemoryDecision(req *accessRequest, saved *vaultRecord, grants []grantRecord) {
	if saved != nil {
		p.items[saved.Meta.ID] = *saved
	}
	for _, grant := range grants {
		p.grants[grant.ID] = grant
	}
	p.requests[req.ID] = *req
}

func (p *PasswordManager) replaceMemoryJob(next accessRequest, narrow bool) error {
	previous, ok := p.requests[next.ReplacesID]
	if !ok || previous.WorkspaceID != next.WorkspaceID || previous.RequestedBy != next.RequestedBy || (previous.Status != "pending" && (narrow || previous.Status != "approved")) {
		return errDecisionConflict
	}
	previous.Status = "superseded"
	p.requests[previous.ID] = previous
	p.retireReplacedGrants(previous.GrantIDs)

	return nil
}

func (p *PasswordManager) retireReplacedGrants(ids []string) {
	for _, id := range ids {
		grant := p.grants[id]
		grant.Status = "revoked"
		p.grants[id] = grant
		for key, session := range p.brokers {
			if session.GrantID == id {
				session.Status = "revoked"
				p.brokers[key] = session
			}
		}
	}
}

func (req accessRequest) acceptsApprovalDigest(digest string) bool {
	return req.RequestDigest == digest || digest == "" && authorizationPolicy.Current().Open()
}

func (item VaultItem) visibleForJob() bool {
	return authorizationPolicy.Current().Open() || item.Who == itemWhoSomeAgents || item.Who == itemWhoEveryAgent && !item.ActsForYou
}
