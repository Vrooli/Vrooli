package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (p *PasswordManager) prepareGrant(ctx context.Context, workspace, actor string, input createGrantInput) (grantRecord, error) {
	if err := input.normalizeSelector(); err != nil {
		return grantRecord{}, err
	}
	if err := input.validateOperations(); err != nil {
		return grantRecord{}, err
	}
	if err := input.normalizeDeadline(); err != nil {
		return grantRecord{}, err
	}
	grant := grantRecord{ID: uuid.NewString(), WorkspaceID: workspace, VaultID: input.VaultID, ItemID: input.ItemID, ParentGrantID: strings.TrimSpace(input.ParentGrantID), PrincipalType: input.PrincipalType, PrincipalID: input.PrincipalID, SelectorMode: input.SelectorMode, Members: uniqueStrings(input.Members), Operations: uniqueStrings(input.Operations), Target: input.Target, ExpiresAt: input.ExpiresAt.UTC(), Status: "active", OneUse: input.OneUse, Rolling: input.Rolling, CreatedBy: actor, CreatedAt: time.Now().UTC()}
	if grant.ParentGrantID != "" {
		parent, parentErr := p.getGrant(ctx, workspace, grant.ParentGrantID)
		if parentErr != nil {
			return grantRecord{}, errAccessDenied
		}
		if !grantIsSubset(grant, parent) {
			return grantRecord{}, errors.New("child grant must be a subset of its parent grant")
		}
	}
	return grant, nil
}

func (p *PasswordManager) createGrant(ctx context.Context, workspace, actor string, input createGrantInput) (grantRecord, error) {
	grant, err := p.prepareGrant(ctx, workspace, actor, input)
	if err != nil {
		return grantRecord{}, err
	}
	// Use the same workspace serialization point as owner decisions and stops.
	err = p.changePolicy(ctx, workspace, nil, func(tx *sql.Tx) error {
		if !authorizationPolicy.Current().Open() && grant.PrincipalType == "agent" && strings.HasPrefix(grant.PrincipalID, planetPrincipalPrefix) {
			if err := p.checkAgentGrant(ctx, tx, grant); err != nil {
				return err
			}
		}
		if p.memory {
			p.grants[grant.ID] = grant
			return nil
		}
		return insertGrant(ctx, tx, grant)
	})
	return grant, err
}

func insertGrant(ctx context.Context, db sqlExecer, grant grantRecord) error {
	members, _ := json.Marshal(grant.Members)
	operations, _ := json.Marshal(grant.Operations)
	_, err := db.ExecContext(ctx, `INSERT INTO pm_grants(id,workspace_id,vault_id,item_id,parent_grant_id,principal_type,principal_id,selector_mode,members,operations,target,expires_at,status,one_use,use_count,rolling,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'active',$13,0,$14,$15)`, grant.ID, grant.WorkspaceID, grant.VaultID, grant.ItemID, grant.ParentGrantID, grant.PrincipalType, grant.PrincipalID, grant.SelectorMode, string(members), string(operations), grant.Target, grant.ExpiresAt, grant.OneUse, grant.Rolling, grant.CreatedBy)
	return err
}

func (p *PasswordManager) getGrant(ctx context.Context, workspace, id string) (grantRecord, error) {
	if p.memory {
		p.mu.RLock()
		grant, ok := p.grants[id]
		p.mu.RUnlock()
		if !ok || grant.WorkspaceID != workspace {
			return grantRecord{}, sql.ErrNoRows
		}
		return grant, nil
	}
	var grant grantRecord
	var members, operations string
	err := p.db.QueryRowContext(ctx, `SELECT id,workspace_id,vault_id,COALESCE(item_id,''),COALESCE(parent_grant_id,''),principal_type,principal_id,selector_mode,members,operations,COALESCE(target,''),expires_at,status,one_use,use_count,rolling,created_by,created_at FROM pm_grants WHERE id=$1 AND workspace_id=$2`, id, workspace).Scan(&grant.ID, &grant.WorkspaceID, &grant.VaultID, &grant.ItemID, &grant.ParentGrantID, &grant.PrincipalType, &grant.PrincipalID, &grant.SelectorMode, &members, &operations, &grant.Target, &grant.ExpiresAt, &grant.Status, &grant.OneUse, &grant.UseCount, &grant.Rolling, &grant.CreatedBy, &grant.CreatedAt)
	if err != nil {
		return grantRecord{}, err
	}
	_ = json.Unmarshal([]byte(members), &grant.Members)
	_ = json.Unmarshal([]byte(operations), &grant.Operations)
	return grant, nil
}

func (p *PasswordManager) listGrants(ctx context.Context, workspace string) ([]grantRecord, error) {
	if p.memory {
		p.mu.RLock()
		defer p.mu.RUnlock()
		result := make([]grantRecord, 0)
		for _, grant := range p.grants {
			if grant.WorkspaceID == workspace {
				result = append(result, grant)
			}
		}
		sort.Slice(result, func(i, j int) bool { return result[i].CreatedAt.After(result[j].CreatedAt) })
		return result, nil
	}
	rows, err := p.db.QueryContext(ctx, `SELECT id,workspace_id,vault_id,COALESCE(item_id,''),COALESCE(parent_grant_id,''),principal_type,principal_id,selector_mode,members,operations,COALESCE(target,''),expires_at,status,one_use,use_count,rolling,created_by,created_at FROM pm_grants WHERE workspace_id=$1 AND (status='active' OR id IN
 (SELECT id FROM pm_grants WHERE workspace_id=$1 AND status<>'active' ORDER BY created_at DESC,id LIMIT 200))
 ORDER BY created_at DESC,id`, workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]grantRecord, 0)
	for rows.Next() {
		var grant grantRecord
		var members, operations, expires, created string
		if err := rows.Scan(&grant.ID, &grant.WorkspaceID, &grant.VaultID, &grant.ItemID, &grant.ParentGrantID, &grant.PrincipalType, &grant.PrincipalID, &grant.SelectorMode, &members, &operations, &grant.Target, &expires, &grant.Status, &grant.OneUse, &grant.UseCount, &grant.Rolling, &grant.CreatedBy, &created); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(members), &grant.Members)
		_ = json.Unmarshal([]byte(operations), &grant.Operations)
		grant.ExpiresAt, grant.CreatedAt = parseTime(expires), parseTime(created)
		result = append(result, grant)
	}
	return result, rows.Err()
}

func (input *createGrantInput) normalizeSelector() error {
	if input.VaultID == "" || input.PrincipalType == "" || input.PrincipalID == "" {
		return errors.New("vault, principal type, and principal id are required")
	}
	if input.SelectorMode == "" {
		input.SelectorMode = "current_snapshot"
	}
	if input.SelectorMode != "current_snapshot" && input.SelectorMode != "dynamic" {
		return errors.New("selector_mode must be current_snapshot or dynamic")
	}
	if input.SelectorMode == "current_snapshot" && len(input.Members) == 0 {
		input.Members = []string{input.PrincipalID}
	}
	return nil
}

func (input *createGrantInput) validateOperations() error {
	if len(input.Operations) == 0 {
		return errors.New("at least one grant operation is required")
	}
	for _, operation := range input.Operations {
		if !supportedGrantOperations[operation] && !recordCountPermission.MatchString(operation) {
			return fmt.Errorf("unsupported grant operation %q", operation)
		}
	}

	for _, operation := range input.Operations {
		if accountOperation(operation) {
			if !input.fixedAccountScope() {
				return errors.New("invalid account grant: a fixed item, origin and named agent are required")
			}
			input.OneUse = true
		}
	}
	return nil
}

func (input createGrantInput) fixedAccountScope() bool {
	return !input.Rolling && !input.Permanent && len(input.Operations) == 1 && input.ItemID != "" && input.Target != "" && input.ParentGrantID == "" && input.SelectorMode != "dynamic" && input.PrincipalType == "agent" && input.soleMember()
}

func (input createGrantInput) soleMember() bool {
	return len(input.Members) == 1 && input.Members[0] == input.PrincipalID
}

func (input *createGrantInput) normalizeDeadline() error {
	always := input.Rolling || input.Permanent
	if input.OneUse && always {
		return errors.New("a one-use grant cannot be always")
	}
	if always {
		// The design's "Always": no fixed end, but it lapses after 30 quiet
		// days. Each protected use rolls the window forward, so only an unused
		// grant reaches its end. A rolling child of a time-bounded parent stays
		// bounded by that parent through the subset check below.
		input.ExpiresAt = time.Now().UTC().Add(rollingGrantQuietWindow)
	} else if input.ExpiresAt.IsZero() {
		input.ExpiresAt = time.Now().UTC().Add(24 * time.Hour)
	}
	if input.ExpiresAt.Before(time.Now().UTC()) || input.ExpiresAt.After(time.Now().UTC().Add(365*24*time.Hour)) {
		return errors.New("grant expiry must be in the future and within one year")
	}
	input.Rolling = always
	return nil
}

func (p *PasswordManager) checkAgentGrant(ctx context.Context, tx *sql.Tx, grant grantRecord) error {
	workspace := grant.WorkspaceID
	if p.memory {
		a, ok := p.planets[grant.PrincipalID]
		if !ok || a.Status == "stopped" || a.WorkspaceID != workspace || p.agentRules[[3]string{workspace, grant.PrincipalID, grant.ItemID}].Mode == "never" {
			return errAccessDenied
		}
	} else {
		if !activePlanet(ctx, tx, workspace, grant.PrincipalID) {
			return errAccessDenied
		}
		var denied bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pm_agent_rules WHERE workspace_id=$1 AND agent_id=$2 AND item_id=$3 AND mode='never')`, workspace, grant.PrincipalID, grant.ItemID).Scan(&denied); err != nil {
			return err
		}
		if denied {
			return errAccessDenied
		}
	}
	return nil
}
