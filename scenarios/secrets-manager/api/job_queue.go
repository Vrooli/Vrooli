package main

import (
	"context"
	"sort"
	"time"
)

// Keep the whole queue visible even after hundreds of completed decisions.
const jobQueueFilter = `workspace_id=$1 AND (status IN ('pending','authorized','owner_turn') OR id IN (
SELECT id FROM pm_access_requests WHERE workspace_id=$1 AND status<>'pending' ORDER BY created_at DESC,id LIMIT 200))`

func (p *PasswordManager) listAccessRequests(ctx context.Context, workspace string) ([]accessRequest, error) {
	if p.memory {
		return p.memoryJobQueue(workspace), nil
	}
	_, _ = p.db.ExecContext(ctx, `UPDATE pm_access_requests SET status='expired' WHERE workspace_id=$1 AND status IN ('pending','authorized','owner_turn') AND expires_at <= CURRENT_TIMESTAMP`, workspace)
	rows, err := p.db.QueryContext(ctx, selectJob+` WHERE `+jobQueueFilter+` ORDER BY created_at DESC`, workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]accessRequest, 0)
	for rows.Next() {
		request, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, request)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	// Load every place for these requests in one query after the row cursor is
	// closed, so the list does not become one query per request.
	placesByRequest, err := p.accessRequestPlacesForWorkspace(ctx, workspace)
	if err != nil {
		return nil, err
	}
	for i := range result {
		result[i].attachPlaces(placesByRequest[result[i].ID])
	}
	return result, nil
}

func (p *PasswordManager) memoryJobQueue(workspace string) []accessRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	result := make([]accessRequest, 0)
	now := time.Now().UTC()
	for id, request := range p.requests {
		if waitingStep(request.Status) && now.After(request.ExpiresAt) {
			request.Status = "expired"
			p.requests[id] = request
		}
		if request.WorkspaceID == workspace {
			if len(request.Places) == 0 {
				request.Places = requestPlaces(request)
			}
			result = append(result, request)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].CreatedAt.After(result[j].CreatedAt) })
	return result
}
