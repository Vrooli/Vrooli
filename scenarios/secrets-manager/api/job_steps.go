package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/gorilla/mux"
)

// Keep exact decimal text in the proof. No float conversion or rounding.
type moneyProposal struct {
	Amount       string `json:"amount"`
	Currency     string `json:"currency"`
	Purpose      string `json:"purpose"`
	Counterparty string `json:"counterparty"`
	Reference    string `json:"reference"`
}

var (
	proposalAmount   = regexp.MustCompile(`^(0|[1-9][0-9]{0,14})(\.[0-9]{1,6})?$`)
	proposalCurrency = regexp.MustCompile(`^[A-Z]{3}$`)
	proposalRef      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,127}$`)
)

func (v *moneyProposal) valid() bool {
	if v == nil || !proposalAmount.MatchString(v.Amount) || strings.Trim(v.Amount, "0.") == "" || !proposalCurrency.MatchString(v.Currency) || !proposalRef.MatchString(v.Reference) {
		return false
	}
	return validProposalLabel(v.Purpose) && validProposalLabel(v.Counterparty)
}

func validProposalLabel(field string) bool {
	if field == "" || strings.TrimSpace(field) != field || len(field) > 512 {
		return false
	}
	return strings.IndexFunc(field, func(c rune) bool { return unicode.IsControl(c) || unicode.Is(unicode.Cf, c) }) < 0
}

func stepDigestFields(base []any, proposal *moneyProposal, session string) []any {
	if proposal != nil || session != "" {
		return append(base, proposal, session)
	}
	return base
}

func (r accessRequest) storedProposal() string {
	if r.Proposal == nil {
		return ""
	}
	b, _ := json.Marshal(r.Proposal)
	return string(b)
}

func (r *accessRequest) readProposal(raw string) error {
	if raw == "" {
		return nil
	}
	return json.Unmarshal([]byte(raw), &r.Proposal)
}

const stepColumns = `,COALESCE((SELECT proposal FROM pm_job_steps WHERE request_id=pm_access_requests.id),''),COALESCE((SELECT session_id FROM pm_job_steps WHERE request_id=pm_access_requests.id),''),COALESCE((SELECT result FROM pm_job_steps WHERE request_id=pm_access_requests.id),'')`

func waitingStep(status string) bool {
	return status == "pending" || status == "owner_turn" || status == "authorized"
}

// A receipt records an owner's decision and a worker's report. It never
// executes a transaction, gives the worker credentials or confirms a charge.
func (p *PasswordManager) consumeReceipt(ctx context.Context, workspace, actor, id, digest string, proposal *moneyProposal, result string) (accessRequest, error) {
	p.policyMu.Lock()
	defer p.policyMu.Unlock()
	r, err := p.getAccessRequest(ctx, workspace, id)
	if err != nil {
		return accessRequest{}, err
	}
	if r.RequestedBy != actor || r.Kind != "money" || !proposal.valid() || r.Proposal == nil || *proposal != *r.Proposal {
		return accessRequest{}, errAccessDenied
	}
	switch result {
	case "simulated", "failed", "succeeded", "cancelled":
	default:
		return accessRequest{}, errors.New("a transaction result is required")
	}
	r.Result = result
	return p.completeStep(ctx, r, actor, digest, "authorized", "consumed")
}

func (p *PasswordManager) completeStep(ctx context.Context, r accessRequest, actor, digest, from, to string) (accessRequest, error) {
	if r.Status != from {
		return accessRequest{}, errDecisionConflict
	}
	if r.RequestDigest != digest || digest != r.approvalDigest("") || !time.Now().Before(r.ExpiresAt) || p.checkJobAgent(ctx, r.WorkspaceID, r.RequestedBy) != nil {
		return accessRequest{}, errAccessDenied
	}
	r.Status = to
	if p.memory {
		if err := p.completeMemoryStep(r, from); err != nil {
			return accessRequest{}, err
		}
	} else {
		if err := p.completeStoredStep(ctx, r, from); err != nil {
			return accessRequest{}, err
		}
	}
	p.signalAccessRequestChange()
	p.recordAudit(ctx, auditEvent{WorkspaceID: r.WorkspaceID, ActorID: actor, RequestID: r.ID, Action: "access." + to, Outcome: to, Detail: r.Result})
	return r, nil
}

func (h *passwordManagerHandlers) consumeReceipt(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var b struct {
		Digest   string         `json:"request_digest"`
		Proposal *moneyProposal `json:"proposal"`
		Result   string         `json:"result"`
	}
	if err := decodeJSON(r, &b); err != nil {
		writeVaultError(w, err)
		return
	}
	ws, actor := requestIdentity(r)
	req, err := h.manager.consumeReceipt(r.Context(), ws, actor, mux.Vars(r)["id"], b.Digest, b.Proposal, b.Result)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, 200, req)
}

// An emergency exit or agent stop revokes unused receipts and handoffs
// together with ordinary grants. The caller holds the policy and store locks.
func (p *PasswordManager) revokeSteps(ctx context.Context, tx *sql.Tx, ws, agent string) error {
	if p.memory {
		for id, r := range p.requests {
			if r.WorkspaceID == ws && (agent == "" || agent == r.RequestedBy) && (r.Status == "authorized" || r.Status == "owner_turn") {
				r.Status = "revoked"
				p.requests[id] = r
			}
		}
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE pm_access_requests SET status='revoked' WHERE workspace_id=$1 AND ($2='' OR requested_by=$2) AND status IN ('authorized','owner_turn')`, ws, agent)
	return err
}

func (p *PasswordManager) completeMemoryStep(r accessRequest, from string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.requests[r.ID].Status != from || !time.Now().Before(r.ExpiresAt) {
		return errDecisionConflict
	}
	if r.Proposal != nil {
		for _, old := range p.requests {
			if old.WorkspaceID == r.WorkspaceID && old.Status == "consumed" && old.Proposal != nil && old.Proposal.Reference == r.Proposal.Reference {
				return errDecisionConflict
			}
		}
	}
	p.requests[r.ID] = r

	return nil
}

func (p *PasswordManager) completeStoredStep(ctx context.Context, r accessRequest, from string) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := p.checkDecisionPolicy(ctx, tx, &r); err != nil {
		return err
	}
	if !time.Now().Before(r.ExpiresAt) {
		return errDecisionConflict
	}
	updated, err := tx.ExecContext(ctx, `UPDATE pm_access_requests SET status=$1 WHERE id=$2 AND workspace_id=$3 AND requested_by=$4 AND status=$5 AND request_digest=$6 AND expires_at>CURRENT_TIMESTAMP`, r.Status, r.ID, r.WorkspaceID, r.RequestedBy, from, r.RequestDigest)
	if err != nil {
		return err
	}
	if n, _ := updated.RowsAffected(); n != 1 {
		return errDecisionConflict
	}
	if r.Proposal != nil {
		updated, err = tx.ExecContext(ctx, `UPDATE pm_job_steps SET result=$1,consumed_reference=$2 WHERE request_id=$3 AND workspace_id=$4 AND proposal=$5 AND consumed_reference IS NULL AND NOT EXISTS(SELECT 1 FROM pm_job_steps WHERE workspace_id=$4 AND consumed_reference=$2)`, r.Result, r.Proposal.Reference, r.ID, r.WorkspaceID, r.storedProposal())
		if err != nil {
			return err
		}
		if n, _ := updated.RowsAffected(); n != 1 {
			return errDecisionConflict
		}
	}
	return tx.Commit()
}
