package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
)

// Finish is a worker report, never a verification of the external outcome.
// Only grants minted for this job can be retired here. A standing permission
// or a grant supplied by the worker predates or outlives this decision.
func (p *PasswordManager) finishJob(ctx context.Context, workspace, actor, id, report string) (accessRequest, error) {
	report, err := jobReport(report)
	if err != nil {
		return accessRequest{}, err
	}
	req, err := p.getAccessRequest(ctx, workspace, id)
	if err != nil {
		return accessRequest{}, err
	}
	if req.RequestedBy != actor {
		return accessRequest{}, sql.ErrNoRows
	}
	if req.Status == "finished" {
		return req, nil
	}
	if req.Status != "approved" {
		return accessRequest{}, errDecisionConflict
	}
	event := auditEvent{WorkspaceID: workspace, ActorID: actor, RequestID: id, Action: "job.finished", EventKey: "job.finished:" + id, Outcome: "reported", Detail: report}
	req.Status = "finished"
	if p.memory {
		if err := p.finishMemoryJob(req); err != nil {
			return accessRequest{}, err
		}

		p.recordAudit(ctx, event)
	} else {
		if err := p.finishStoredJob(ctx, req, event); err != nil {
			return accessRequest{}, err
		}
	}
	for _, grantID := range req.GrantIDs {
		p.terminateCredentialUse(ctx, workspace, grantID, "", "job_finished")
	}
	p.signalAccessRequestChange()
	return req, nil
}

func (h *passwordManagerHandlers) finishJob(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var body struct {
		Report string `json:"report"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			writeVaultError(w, err)
			return
		}
	}
	workspace, actor := requestIdentity(r)
	job, err := h.manager.finishJob(r.Context(), workspace, actor, mux.Vars(r)["id"], body.Report)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (p *PasswordManager) finishMemoryJob(req accessRequest) error {
	id, workspace := req.ID, req.WorkspaceID
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.requests[id].Status != "approved" {
		return errDecisionConflict
	}
	p.requests[id] = req
	for _, grantID := range req.GrantIDs {
		if !req.Rolling {
			g := p.grants[grantID]
			g.Status = "revoked"
			p.grants[grantID] = g
		}
		for key, s := range p.brokers {
			if s.Workspace == workspace && s.GrantID == grantID && s.Status == "active" {
				s.Status = "revoked"
				p.brokers[key] = s
			}
		}
	}

	return nil
}

func (p *PasswordManager) finishStoredJob(ctx context.Context, req accessRequest, event auditEvent) error {
	id, workspace, actor := req.ID, req.WorkspaceID, req.RequestedBy
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE pm_access_requests SET status='finished' WHERE workspace_id=$1 AND id=$2 AND requested_by=$3 AND status='approved'`, workspace, id, actor)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errDecisionConflict
	}
	if !req.Rolling {
		if _, err = tx.ExecContext(ctx, `UPDATE pm_grants SET status='revoked' WHERE workspace_id=$1 AND status='active' AND id IN (SELECT grant_id FROM pm_access_request_items WHERE request_id=$2)`, workspace, id); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE pm_broker_sessions SET status='revoked' WHERE workspace_id=$1 AND status='active' AND grant_id IN (SELECT grant_id FROM pm_access_request_items WHERE request_id=$2)`, workspace, id); err != nil {
		return err
	}
	if err = insertAudit(ctx, tx, prepareAudit(event)); err != nil {
		return err
	}
	return tx.Commit()
}

func jobReport(report string) (string, error) {
	report = strings.TrimSpace(report)
	if len([]rune(report)) > 512 || strings.ContainsRune(report, 0) {
		return "", errors.New("report must fit in 512 characters without NUL")
	}
	return report, nil
}
