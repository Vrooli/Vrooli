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

	"github.com/google/uuid"
)

// requestPlaces returns a request's places, synthesizing the single place from
// the legacy ItemID/Operation pair when the list is empty.
func requestPlaces(req accessRequest) []accessRequestPlace {
	if len(req.Places) > 0 {
		return req.Places
	}
	if strings.TrimSpace(req.ItemID) == "" {
		return nil
	}
	return []accessRequestPlace{{ItemID: req.ItemID, Operation: req.Operation}}
}

// sqlExecer is the shared write surface for place inserts: the routed database
// on the ordinary path and a transaction when the request is idempotent.
type sqlExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func insertAccessRequestPlaces(ctx context.Context, exec sqlExecer, requestID string, places []accessRequestPlace) error {
	for position, place := range places {
		if _, err := exec.ExecContext(ctx, `INSERT INTO pm_access_request_items(request_id,position,item_id,operation,item_revision,sensitive) VALUES($1,$2,$3,$4,$5,$6)`, requestID, position, place.ItemID, place.Operation, place.Revision, place.Sensitive); err != nil {
			return err
		}
	}
	return nil
}

// accessRequestPlaces reads one request's ordered places.
func (p *PasswordManager) accessRequestPlaces(ctx context.Context, requestID string) ([]accessRequestPlace, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT item_id,operation,item_revision,sensitive,COALESCE(grant_id,'') FROM pm_access_request_items WHERE request_id=$1 ORDER BY position`, requestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	places := make([]accessRequestPlace, 0)
	for rows.Next() {
		var place accessRequestPlace
		if err := rows.Scan(&place.ItemID, &place.Operation, &place.Revision, &place.Sensitive, &place.GrantID); err != nil {
			return nil, err
		}
		places = append(places, place)
	}
	return places, rows.Err()
}

// accessRequestPlacesForWorkspace reads every place for one workspace's recent
// requests in one query, so a list does not become N round trips.
func (p *PasswordManager) accessRequestPlacesForWorkspace(ctx context.Context, workspace string) (map[string][]accessRequestPlace, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT i.request_id,i.item_id,i.operation,i.item_revision,i.sensitive,COALESCE(i.grant_id,'') FROM pm_access_request_items i WHERE i.request_id IN (SELECT id FROM pm_access_requests WHERE `+jobQueueFilter+`) ORDER BY i.request_id,i.position`, workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byRequest := make(map[string][]accessRequestPlace)
	for rows.Next() {
		var requestID string
		var place accessRequestPlace
		if err := rows.Scan(&requestID, &place.ItemID, &place.Operation, &place.Revision, &place.Sensitive, &place.GrantID); err != nil {
			return nil, err
		}
		byRequest[requestID] = append(byRequest[requestID], place)
	}
	return byRequest, rows.Err()
}

func (p *PasswordManager) createAccessRequest(ctx context.Context, workspace, actor string, input createAccessRequestInput) (accessRequest, error) {
	if err := p.checkJobAgent(ctx, workspace, actor); err != nil {
		return accessRequest{}, err
	}
	places, err := p.validateRequest(ctx, workspace, actor, &input)
	if err != nil {
		return accessRequest{}, err
	}
	normalized, err := normalizePlaces(places)
	if err != nil {
		return accessRequest{}, err
	}
	input.Reason = strings.TrimSpace(input.Reason)
	if len([]rune(input.Reason)) > maxAccessRequestReason {
		return accessRequest{}, errors.New("reason must be at most 2000 characters")
	}
	grantID, target, err := p.bindPlaces(ctx, workspace, actor, input.GrantID, normalized)
	if err != nil {
		return accessRequest{}, err
	}
	if input.DurationSec < 0 || input.DurationSec > maxAccessRequestTTLSeconds {
		return accessRequest{}, errors.New("duration_seconds must be between 1 and 86400 when set")
	}
	fingerprint, _ := json.Marshal(stepDigestFields([]any{workspace, grantID, target, actor, normalized, input.Reason, input.DurationSec, input.Rolling, input.ReplacesID, input.Kind, input.Origin, input.Username, input.SensitiveAction, input.RefusedID}, input.Proposal, input.SessionID))
	digestBytes := sha256.Sum256(fingerprint)
	retryDigest := hex.EncodeToString(digestBytes[:])
	req, err := input.newJob(workspace, actor, grantID, target, normalized, places)
	if err != nil {
		return accessRequest{}, err
	}
	return p.storeJob(ctx, req, input.IdempotencyKey, retryDigest, !input.narrowDeadline.IsZero())
}

func (p *PasswordManager) signalAccessRequestChange() {
	if p.requestWake == nil {
		return
	}
	select {
	case p.requestWake <- struct{}{}:
	default:
	}
}

func (p *PasswordManager) getAccessRequest(ctx context.Context, workspace, id string) (accessRequest, error) {
	request, err := p.loadAccessRequest(ctx, workspace, id)
	if err != nil {
		return accessRequest{}, err
	}
	// Apply the same visibility rule on every wake of a waiting caller.
	auth, _ := ctx.Value(ownerAuthContextKey{}).(ownerAuthContext)
	if (auth.Role == "agent" || auth.Role == "machine") && auth.PrincipalID != request.RequestedBy {
		return accessRequest{}, sql.ErrNoRows
	}
	return request, nil
}

func (p *PasswordManager) loadAccessRequest(ctx context.Context, workspace, id string) (accessRequest, error) {
	if p.memory {
		return p.loadMemoryRequest(workspace, id)
	}
	request, err := scanJob(p.db.QueryRowContext(ctx, selectJob+` WHERE id=$1 AND workspace_id=$2`, id, workspace))
	if err != nil {
		return accessRequest{}, err
	}
	places, err := p.accessRequestPlaces(ctx, id)
	if err != nil {
		return accessRequest{}, err
	}
	request.attachPlaces(places)
	if waitingStep(request.Status) && time.Now().UTC().After(request.ExpiresAt) {
		_, _ = p.db.ExecContext(ctx, `UPDATE pm_access_requests SET status='expired' WHERE id=$1 AND workspace_id=$2 AND status IN ('pending','authorized','owner_turn')`, id, workspace)
		request.Status = "expired"
	}
	return request, nil
}

func (p *PasswordManager) waitForAccessRequest(ctx context.Context, workspace, id string, timeout time.Duration) (accessRequest, bool, error) {
	if timeout <= 0 || timeout > 10*time.Minute {
		timeout = 30 * time.Second
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	// A different process can answer this ask. The local wake channel also
	// wakes only one of several concurrent waiters.
	refresh := time.NewTicker(time.Second)
	defer refresh.Stop()
	for {
		request, err := p.currentJob(ctx, workspace, id)
		if err != nil {
			return accessRequest{}, false, err
		}
		id = request.ID
		if !request.awaitingOwner() {
			return request, false, nil
		}
		select {
		case <-ctx.Done():
			return request, true, ctx.Err()
		case <-deadline.C:
			return request, true, nil
		case <-p.requestWake:
		case <-refresh.C:
		}
	}
}

func (p *PasswordManager) decideAccessRequest(ctx context.Context, workspace, actor, id, expectedDigest, decision, reason string) (accessRequest, error) {
	duration := ""
	return p.decideJob(ctx, workspace, actor, id, expectedDigest, decision, reason, duration)
}

func (p *PasswordManager) validateRequest(ctx context.Context, workspace, actor string, input *createAccessRequestInput) ([]accessRequestPlace, error) {
	input.ReplacesID = strings.TrimSpace(input.ReplacesID)
	if input.ReplacesID != "" && input.GrantID != "" {
		return nil, errAccessDenied
	}
	input.IdempotencyKey = strings.TrimSpace(input.IdempotencyKey)
	if len(input.IdempotencyKey) > 200 {
		return nil, errors.New("Idempotency-Key must be at most 200 characters")
	}
	places := input.Places
	if len(places) == 0 && strings.TrimSpace(input.ItemID) != "" {
		places = []accessRequestPlace{{ItemID: input.ItemID, Operation: input.Operation}}
	}
	if err := p.validateJob(ctx, workspace, actor, input, places); err != nil {
		return nil, err
	}
	return places, nil
}

func normalizePlaces(places []accessRequestPlace) ([]accessRequestPlace, error) {
	if len(places) > maxAccessRequestPlaces {
		return nil, errors.New("a job may name at most 32 places")
	}
	seen := make(map[string]struct{}, len(places))
	normalized := make([]accessRequestPlace, 0, len(places))
	for _, place := range places {
		itemID := strings.TrimSpace(place.ItemID)
		operation := strings.TrimSpace(place.Operation)
		if itemID == "" {
			return nil, errors.New("each place needs an item")
		}
		if !supportedGrantOperations[operation] {
			return nil, errors.New("unsupported access operation")
		}
		key := itemID + "\x1f" + operation
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		normalized = append(normalized, accessRequestPlace{ItemID: itemID, Operation: operation})
	}
	return normalized, nil
}

func (p *PasswordManager) bindPlaces(ctx context.Context, workspace, actor, priorGrant string, normalized []accessRequestPlace) (string, string, error) {
	// Asking comes before any grant. When the agent names a grant, every place
	// must stay inside it. When it names none, the agent is asking for places it
	// cannot open yet; a yes creates one grant per place.
	grantID, target := "", ""
	if strings.TrimSpace(priorGrant) != "" {
		grant, err := p.getGrant(ctx, workspace, priorGrant)
		if err != nil {
			return "", "", err
		}
		if !grantAvailable(grant) {
			return "", "", errAccessDenied
		}
		for _, place := range normalized {
			if !p.grantAllows(ctx, grant, actor, place.ItemID, place.Operation, time.Now().UTC()) {
				return "", "", errAccessDenied
			}
		}
		grantID, target = grant.ID, grant.Target
	} else {
		for i := range normalized {
			item, err := p.jobItem(ctx, workspace, normalized[i].ItemID)
			if err != nil {
				return "", "", err
			}
			normalized[i].Revision = item.Revision
			normalized[i].Sensitive = item.ActsForYou
		}
	}
	return grantID, target, nil
}

func (input createAccessRequestInput) newJob(workspace, actor, grantID, target string, normalized, places []accessRequestPlace) (accessRequest, error) {
	var first accessRequestPlace
	if len(normalized) > 0 {
		first = normalized[0]
	} else {
		normalized = nil
	}
	req := accessRequest{Proposal: input.Proposal, SessionID: input.SessionID, Kind: input.Kind, Origin: input.Origin, Username: input.Username, SensitiveAction: input.SensitiveAction, RefusedID: input.RefusedID, ReplacesID: input.ReplacesID, ID: uuid.NewString(), WorkspaceID: workspace, GrantID: grantID, ItemID: first.ItemID, Operation: first.Operation, Places: normalized, Rolling: input.Rolling, Status: "pending", RequestedBy: actor, Reason: input.Reason, ExpiresAt: time.Now().UTC().Add(defaultAccessRequestTTL), CreatedAt: time.Now().UTC()}
	req.describeJob()
	if input.DurationSec > 0 {
		req.ExpiresAt = time.Now().UTC().Add(time.Duration(input.DurationSec) * time.Second)
	}
	narrow := !input.narrowDeadline.IsZero()
	if narrow {
		if !time.Now().Before(input.narrowDeadline) {
			return accessRequest{}, errDecisionConflict
		}
		for i, p := range normalized {
			if p != places[i] {
				return accessRequest{}, errItemConflict
			}
		}
		req.ExpiresAt = input.narrowDeadline
	}
	req.ExpiresAt = req.ExpiresAt.Truncate(time.Microsecond)
	req.RequestDigest = req.approvalDigest(target)
	return req, nil
}

func (p *PasswordManager) storeMemoryJob(ctx context.Context, req accessRequest, narrow bool, token, retryDigest string) (accessRequest, error) {
	p.mu.Lock()
	key := "access:" + req.WorkspaceID + ":" + req.RequestedBy + ":" + token
	if token != "" {
		if knownID := p.idempotent[key]; knownID != "" {
			known := p.requests[knownID]
			knownDigest := p.idempotent["retry:"+key]
			p.mu.Unlock()
			if knownDigest != retryDigest {
				return accessRequest{}, errItemConflict
			}
			return known, nil
		}
	}
	if err := p.replaceJob(ctx, nil, req, narrow); err != nil {
		p.mu.Unlock()
		return accessRequest{}, err
	}
	if token != "" {
		p.idempotent[key] = req.ID
		p.idempotent["retry:"+key] = retryDigest
	}
	p.requests[req.ID] = req
	p.mu.Unlock()
	p.publishJob(ctx, req)
	return p.evaluateJob(ctx, req)
}

func insertPendingJob(ctx context.Context, tx *sql.Tx, req accessRequest) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO pm_access_requests(id,workspace_id,grant_id,item_id,operation,request_digest,status,requested_by,reason,rolling,expires_at,replaces_id,kind,origin,username,sensitive_action,refused_id) VALUES($1,$2,NULLIF($3,''),$4,$5,$6,'pending',$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`, req.ID, req.WorkspaceID, req.GrantID, req.ItemID, req.Operation, req.RequestDigest, req.RequestedBy, req.Reason, req.Rolling, req.ExpiresAt, req.ReplacesID, req.Kind, req.Origin, req.Username, req.SensitiveAction, req.RefusedID); err != nil {
		return err
	}
	if req.Proposal != nil || req.SessionID != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO pm_job_steps(request_id,workspace_id,session_id,proposal) VALUES($1,$2,$3,$4)`, req.ID, req.WorkspaceID, req.SessionID, req.storedProposal()); err != nil {
			return err
		}
	}
	return insertAccessRequestPlaces(ctx, tx, req.ID, req.Places)
}

func (p *PasswordManager) commitPendingJob(ctx context.Context, tx *sql.Tx, req accessRequest, narrow bool, token, retryDigest string) (accessRequest, error) {
	workspace, actor := req.WorkspaceID, req.RequestedBy
	if token != "" {
		result, err := tx.ExecContext(ctx, `INSERT INTO pm_access_request_idempotency(workspace_id,requester_id,idempotency_key,request_id,request_digest) VALUES($1,$2,$3,$4,$5) ON CONFLICT (workspace_id,requester_id,idempotency_key) DO NOTHING`, workspace, actor, token, req.ID, retryDigest)
		if err != nil {
			return accessRequest{}, err
		}
		if count, _ := result.RowsAffected(); count == 0 {
			var knownID, knownDigest string
			if err := tx.QueryRowContext(ctx, `SELECT request_id,request_digest FROM pm_access_request_idempotency WHERE workspace_id=$1 AND requester_id=$2 AND idempotency_key=$3`, workspace, actor, token).Scan(&knownID, &knownDigest); err != nil {
				return accessRequest{}, err
			}
			if knownDigest != retryDigest {
				return accessRequest{}, errItemConflict
			}
			if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
				return accessRequest{}, err
			}
			return p.getAccessRequest(ctx, workspace, knownID)
		}
	}
	if err := p.replaceJob(ctx, tx, req, narrow); err != nil {
		return accessRequest{}, err
	}
	if err := tx.Commit(); err != nil {
		return accessRequest{}, err
	}
	p.publishJob(ctx, req)
	return p.evaluateJob(ctx, req)
}

func (p *PasswordManager) storeJob(ctx context.Context, req accessRequest, token, retryDigest string, narrow bool) (accessRequest, error) {
	if p.memory {
		return p.storeMemoryJob(ctx, req, narrow, token, retryDigest)
	}
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return accessRequest{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertPendingJob(ctx, tx, req); err != nil {
		return accessRequest{}, err
	}
	return p.commitPendingJob(ctx, tx, req, narrow, token, retryDigest)
}

const selectJob = `SELECT id,workspace_id,COALESCE(grant_id,''),item_id,operation,request_digest,status,requested_by,COALESCE(reason,''),rolling,COALESCE(decided_by,''),COALESCE(decision_reason,''),expires_at,created_at,decided_at,COALESCE(replaces_id,''),kind,origin,username,sensitive_action,refused_id` + stepColumns + ` FROM pm_access_requests`

func scanJob(row interface{ Scan(...any) error }) (accessRequest, error) {
	var request accessRequest
	var expires, created, rawProposal string
	var decidedAt sql.NullString
	err := row.Scan(&request.ID, &request.WorkspaceID, &request.GrantID, &request.ItemID, &request.Operation, &request.RequestDigest, &request.Status, &request.RequestedBy, &request.Reason, &request.Rolling, &request.DecidedBy, &request.DecisionReason, &expires, &created, &decidedAt, &request.ReplacesID, &request.Kind, &request.Origin, &request.Username, &request.SensitiveAction, &request.RefusedID, &rawProposal, &request.SessionID, &request.Result)
	if err != nil {
		return accessRequest{}, err
	}
	if err := request.readProposal(rawProposal); err != nil {
		return accessRequest{}, err
	}
	request.ExpiresAt, request.CreatedAt = parseTime(expires), parseTime(created)
	if decidedAt.Valid && decidedAt.String != "" {
		value := parseTime(decidedAt.String)
		request.DecidedAt = &value
	}
	return request, nil
}

func (r *accessRequest) attachPlaces(places []accessRequestPlace) {
	if len(places) == 0 {
		r.Places = requestPlaces(*r)
		return
	}
	r.Places = places
	r.describeJob()
}

func (p *PasswordManager) loadMemoryRequest(workspace, id string) (accessRequest, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	request, ok := p.requests[id]
	if !ok || request.WorkspaceID != workspace {
		return accessRequest{}, sql.ErrNoRows
	}
	if waitingStep(request.Status) && time.Now().UTC().After(request.ExpiresAt) {
		request.Status = "expired"
		p.requests[id] = request
	}
	return request, nil
}

func (p *PasswordManager) currentJob(ctx context.Context, workspace, id string) (accessRequest, error) {
	for {
		request, err := p.getAccessRequest(ctx, workspace, id)
		if err != nil || request.Status != "superseded" {
			return request, err
		}
		next, err := p.replacementID(ctx, request)
		if err != nil || next == "" {
			return request, err
		}
		id = next
	}
}

func (req accessRequest) awaitingOwner() bool {
	return req.Status == "pending" || req.Status == "owner_turn"
}
