package main

import (
	"context"
	"sort"
	"time"
)

// Project live handles, never the bearer tokens. A worker can hold several
// handles for the same item and still counts once on the locked screen.
type liveAccess struct {
	sessions int
	byAgent  map[string]map[string]bool
}

func (p *PasswordManager) liveAccess(ctx context.Context, workspace string, now time.Time) (liveAccess, error) {
	live := liveAccess{byAgent: make(map[string]map[string]bool)}
	// A handle can outlive a revoked grant. Count only handles whose
	// backing permission still exists. One-use grants can be consumed by
	// issuance itself, so the handle owns its own remaining-use check.
	principals := map[string]string{}
	add := func(actor, item, grantID string) {
		kind, ok := principals[grantID]
		if !ok {
			return
		}
		live.sessions++
		if actor == "" || (kind != "agent" && kind != "workspace-agent") {
			return
		}
		if live.byAgent[actor] == nil {
			live.byAgent[actor] = make(map[string]bool)
		}
		if item != "" {
			live.byAgent[actor][item] = true
		}
	}
	if !p.memory {
		if err := p.loadLiveBrokers(ctx, workspace, now, principals, add); err != nil {
			return live, err
		}
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.memory {
		p.memoryLiveBrokersLocked(workspace, now, principals, add)
	}
	p.localHandlesLocked(workspace, now, add)
	return live, nil
}

type recordHandle func(actor, item, grantID string)

func (p *PasswordManager) loadLiveBrokers(ctx context.Context, workspace string, now time.Time, principals map[string]string, add recordHandle) error {
	rows, err := p.db.QueryContext(ctx, `SELECT id,principal_type,expires_at FROM pm_grants WHERE workspace_id=$1 AND status='active'`, workspace)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, kind, expires string
		if err := rows.Scan(&id, &kind, &expires); err != nil {
			return err
		}
		if now.Before(parseTime(expires)) {
			principals[id] = kind
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return p.readActiveSessions(ctx, workspace, now, add)
}

func (p *PasswordManager) readActiveSessions(ctx context.Context, workspace string, now time.Time, add recordHandle) error {
	rows, err := p.db.QueryContext(ctx, `SELECT actor_id,item_id,grant_id,expires_at FROM pm_broker_sessions
			WHERE workspace_id=$1 AND status='active' AND (one_use=FALSE OR use_count=0)`, workspace)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var actor, item, grantID, expires string
		if err := rows.Scan(&actor, &item, &grantID, &expires); err != nil {
			return err
		}
		if now.Before(parseTime(expires)) {
			add(actor, item, grantID)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return nil
}

func (p *PasswordManager) memoryLiveBrokersLocked(workspace string, now time.Time, principals map[string]string, add recordHandle) {
	for _, g := range p.grants {
		if g.WorkspaceID == workspace && g.Status == "active" && now.Before(g.ExpiresAt) {
			principals[g.ID] = g.PrincipalType
		}
	}
	p.recordMemorySessionsLocked(workspace, now, add)
}

func (p *PasswordManager) recordMemorySessionsLocked(workspace string, now time.Time, add recordHandle) {
	for _, s := range p.brokers {
		if s.Workspace == workspace && s.Status == "active" && now.Before(s.Expires) && (!s.OneUse || s.UseCount == 0) {
			add(s.Actor, s.ItemID, s.GrantID)
		}
	}
}

func (p *PasswordManager) localHandlesLocked(workspace string, now time.Time, add recordHandle) {
	for _, s := range p.browsers {
		if s.Workspace == workspace && s.Status == "active" && now.Before(s.Expires) {
			add(s.Actor, s.ItemID, s.GrantID)
		}
	}
	for _, s := range p.sshSigners {
		if s.Workspace == workspace && s.Status == "active" && now.Before(s.Expires) {
			add(s.Actor, s.ItemID, s.GrantID)
		}
	}
}

func (p *PasswordManager) addPlanetActivity(ctx context.Context, workspace string, agents []planetRecord) error {
	live, err := p.liveAccess(ctx, workspace, time.Now().UTC())
	if err != nil {
		return err
	}
	finished, err := p.finishedCounts(ctx, workspace)
	if err != nil {
		return err
	}
	for i := range agents {
		a := &agents[i]
		a.FinishedJobs = finished[a.PrincipalID]
		for item := range live.byAgent[a.PrincipalID] {
			a.InsideItemIDs = append(a.InsideItemIDs, item)
		}
		sort.Strings(a.InsideItemIDs)
	}
	return nil
}

func (p *PasswordManager) finishedCounts(ctx context.Context, workspace string) (map[string]int, error) {
	finished := map[string]int{}
	if p.memory {
		p.mu.RLock()
		for _, job := range p.requests {
			if job.WorkspaceID == workspace && job.Status == "finished" {
				finished[job.RequestedBy]++
			}
		}
		p.mu.RUnlock()
	} else {
		rows, err := p.db.QueryContext(ctx, `SELECT requested_by,COUNT(*) FROM pm_access_requests WHERE workspace_id=$1 AND status='finished' GROUP BY requested_by`, workspace)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var actor string
			var count int
			if err := rows.Scan(&actor, &count); err != nil {
				return nil, err
			}
			finished[actor] = count
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return finished, nil
}
