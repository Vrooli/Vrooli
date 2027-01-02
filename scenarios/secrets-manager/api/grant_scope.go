package main

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// consumeGrantUse records one protected use. A one-use grant remains active so
// the session that consumed it can finish its own bound operation; new
// sessions are rejected by grantAvailable once UseCount is non-zero. A rolling
// ("Always") grant rolls its 30-quiet-day window forward here, so only an
// unused grant reaches its end.
func (p *PasswordManager) consumeGrantUse(ctx context.Context, workspace, id string) error {
	if p.memory {
		p.mu.Lock()
		defer p.mu.Unlock()
		grant, ok := p.grants[id]
		if !ok || grant.WorkspaceID != workspace || grant.Status != "active" || !grant.ExpiresAt.After(time.Now()) || (grant.OneUse && grant.UseCount > 0) {
			return errAccessDenied
		}
		grant.UseCount++
		if grant.Rolling {
			grant.ExpiresAt = time.Now().UTC().Add(rollingGrantQuietWindow)
		}
		key := [3]string{workspace, grant.PrincipalID, grant.ItemID}
		if rule := p.agentRules[key].current(); grant.CreatedBy == "access-rule" && rule.Mode == "always" {
			until := time.Now().UTC().Add(rollingGrantQuietWindow).Truncate(time.Second)
			rule.Expires = &until
			p.agentRules[key] = rule
		}
		p.grants[id] = grant
		return nil
	}
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockAgentPolicy(ctx, tx, workspace); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE pm_grants SET use_count=use_count+1, expires_at=CASE WHEN rolling THEN $3 ELSE expires_at END WHERE id=$1 AND workspace_id=$2 AND status='active' AND expires_at>CURRENT_TIMESTAMP AND (one_use=FALSE OR use_count=0)`, id, workspace, time.Now().UTC().Add(rollingGrantQuietWindow))
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return errAccessDenied
	}
	now := time.Now().UTC()
	_, err = tx.ExecContext(ctx, `UPDATE pm_agent_rules SET expires_unix=$1 WHERE workspace_id=$2 AND mode='always' AND expires_unix>$3 AND EXISTS (SELECT 1 FROM pm_grants g WHERE g.workspace_id=$2 AND g.id=$4 AND g.created_by='access-rule' AND g.principal_id=pm_agent_rules.agent_id AND g.item_id=pm_agent_rules.item_id)`, now.Add(rollingGrantQuietWindow).Unix(), workspace, now.Unix(), id)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func grantAvailable(grant grantRecord) bool {
	return !(grant.OneUse && grant.UseCount > 0)
}

func grantAllows(grant grantRecord, actor, itemID, operation string, now time.Time) bool {
	if grant.Status != "active" || now.After(grant.ExpiresAt) || (grant.ItemID != "" && grant.ItemID != itemID) {
		return false
	}
	foundOperation := false
	for _, candidate := range grant.Operations {
		if candidate == operation {
			foundOperation = true
			break
		}
	}
	if !foundOperation {
		return false
	}
	if grant.SelectorMode == "dynamic" {
		if actor == grant.PrincipalID || contains(grant.Members, actor) {
			return true
		}
		return grant.PrincipalID == "*" || (grant.PrincipalType == "workspace-agent" && grant.PrincipalID == "workspace-agent:*")
	}
	return contains(grant.Members, actor)
}

func (p *PasswordManager) grantAllows(ctx context.Context, grant grantRecord, actor, itemID, operation string, now time.Time) bool {
	_, err := p.checkedGrantChain(ctx, grant, actor, itemID, operation, now)
	return err == nil
}

// Every protected path rechecks the full chain. Retiring an approval therefore
// also stops a helper that still has its own, otherwise valid grant.
func (p *PasswordManager) checkedGrantChain(ctx context.Context, grant grantRecord, actor, itemID, operation string, now time.Time) ([]string, error) {
	if !p.allowsByRule(ctx, grant, actor, itemID, operation) {
		return nil, errAccessDenied
	}
	var chain []string
	for {
		if contains(chain, grant.ID) || !p.allowsGrantMember(ctx, grant, actor, itemID, operation, now) {
			return nil, errAccessDenied
		}
		chain = append(chain, grant.ID)
		if grant.ParentGrantID == "" {
			return chain, nil
		}
		parent, err := p.getGrant(ctx, grant.WorkspaceID, grant.ParentGrantID)
		if err != nil || !grantIsSubset(grant, parent) || (parent.CreatedBy == "access-rule" && !p.allowsByRule(ctx, parent, actor, itemID, operation)) {
			return nil, errAccessDenied
		}
		grant = parent
	}
}

func (p *PasswordManager) allowsGrantMember(ctx context.Context, grant grantRecord, actor, itemID, operation string, now time.Time) bool {
	if !grantAllows(grant, actor, itemID, operation, now) {
		return false
	}
	if grant.SelectorMode != "dynamic" || (grant.PrincipalID != "*" && !(grant.PrincipalType == "workspace-agent" && grant.PrincipalID == "workspace-agent:*")) {
		return true
	}
	if p.memory {
		p.mu.RLock()
		defer p.mu.RUnlock()
		hasMembers := false
		for _, member := range p.members {
			if member.WorkspaceID == grant.WorkspaceID {
				hasMembers = true
				if member.PrincipalID == actor && member.Status == "active" {
					return true
				}
			}
		}
		return !hasMembers && strings.TrimSpace(actor) != ""
	}
	var total, active int
	if err := p.db.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(*) FILTER (WHERE principal_id=$2 AND status='active') FROM pm_workspace_members WHERE workspace_id=$1`, grant.WorkspaceID, actor).Scan(&total, &active); err != nil {
		return false
	}
	return (total == 0 && strings.TrimSpace(actor) != "") || active > 0
}

func grantIsSubset(child, parent grantRecord) bool {
	// A single use cannot be duplicated by minting children. A child also
	// cannot roll its own deadline past a fixed parent.
	return grantDeadlineWithin(child, parent) && grantResourcesWithin(child, parent) && grantMembersWithin(child, parent) && grantPrincipalWithin(child, parent)
}

func grantDeadlineWithin(child, parent grantRecord) bool {
	return !parent.OneUse && (!child.Rolling || parent.Rolling) && !child.ExpiresAt.After(parent.ExpiresAt)
}

func grantResourcesWithin(child, parent grantRecord) bool {
	if child.WorkspaceID != parent.WorkspaceID || child.VaultID != parent.VaultID || parent.Status != "active" {
		return false
	}
	if parent.ItemID != "" && child.ItemID != parent.ItemID {
		return false
	}
	if !containsAll(parent.Operations, child.Operations) {
		return false
	}
	if parent.Target != "" && child.Target != parent.Target {
		return false
	}
	return true
}

func grantMembersWithin(child, parent grantRecord) bool {
	if parent.SelectorMode == "current_snapshot" {
		if child.SelectorMode != "current_snapshot" || !containsAll(parent.Members, child.Members) {
			return false
		}
	} else if child.SelectorMode == "dynamic" && parent.PrincipalID != "*" && child.PrincipalID != parent.PrincipalID {
		return false
	}
	return true
}

func grantPrincipalWithin(child, parent grantRecord) bool {
	if parent.PrincipalType != child.PrincipalType && parent.PrincipalID != "*" {
		return false
	}
	if parent.PrincipalID != "*" && child.PrincipalID != parent.PrincipalID && !contains(parent.Members, child.PrincipalID) {
		return false
	}
	return true
}

func containsAll(haystack, values []string) bool {
	for _, value := range values {
		if !contains(haystack, value) {
			return false
		}
	}
	return true
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// revokeAgentGrantsForItem ends every active grant an agent holds on one login.
// It is how the dial enforces "everything starts at Only you": turning a login
// back to the owner takes away what agents already had.
func (p *PasswordManager) revokeAgentGrantsForItem(ctx context.Context, workspace, itemID string) {
	if p.memory {
		p.mu.Lock()
		for id, grant := range p.grants {
			if grant.WorkspaceID == workspace && grant.ItemID == itemID && grant.PrincipalType == "agent" && grant.Status == "active" {
				grant.Status = "revoked"
				p.grants[id] = grant
			}
		}
		p.mu.Unlock()
		return
	}
	_, _ = p.db.ExecContext(ctx, `UPDATE pm_grants SET status='revoked' WHERE workspace_id=$1 AND item_id=$2 AND principal_type='agent' AND status='active'`, workspace, itemID)
}

// setItemWho turns the dial on one login. Moving a login to every_agent is
// refused for a login that acts for you; moving it back to only_me ends every
// agent grant on it.
func (p *PasswordManager) setItemWho(ctx context.Context, workspace, vaultID, actor, id, who string) (VaultItem, error) {
	return p.setItemWhoAtRevision(ctx, workspace, vaultID, actor, id, who, 0)
}

func (p *PasswordManager) setItemWhoAtRevision(ctx context.Context, workspace, vaultID, actor, id, who string, expected int) (VaultItem, error) {
	p.policyMu.Lock()
	defer p.policyMu.Unlock()
	normalized, err := normalizeItemWho(who)
	if err != nil {
		return VaultItem{}, err
	}
	item, err := p.metadata(ctx, workspace, vaultID, id)
	if err != nil {
		return VaultItem{}, err
	}
	if expected != 0 && (item.Revision != expected || item.Trashed) {
		return VaultItem{}, errItemConflict
	}
	normalized, _, err = applyItemTypeRules(item.Type, normalized, item.ActsForYou)
	if err != nil {
		return VaultItem{}, err
	}

	var reset []agentRule
	if normalized != item.Who || normalized == itemWhoOnlyMe {
		reset = []agentRule{{Item: id}}
	}
	err = p.changePolicy(ctx, workspace, reset, func(tx *sql.Tx) error {
		if p.memory {
			record := p.items[id]
			if record.Meta.Revision != item.Revision {
				return errItemConflict
			}
			record.Meta.Revision++
			record.Meta.Who = normalized
			p.items[id] = record
			return nil
		}
		result, err := tx.ExecContext(ctx, `UPDATE pm_items SET who=$1,version=version+1 WHERE id=$2 AND workspace_id=$3 AND vault_id=$4 AND version=$5`, normalized, id, workspace, vaultID, item.Revision)
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return errItemConflict
		}
		return nil
	})
	if err != nil {
		return VaultItem{}, err
	}
	item.Revision++
	item.Who = normalized
	p.recordAudit(ctx, auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "item.sharing", ItemID: id, Outcome: "success", Detail: "login sharing set to " + normalized})
	return item, nil
}
