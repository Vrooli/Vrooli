package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

func (p *PasswordManager) metadata(ctx context.Context, workspace, vaultID, id string) (VaultItem, error) {
	if p.memory {
		p.mu.RLock()
		defer p.mu.RUnlock()
		item, ok := p.items[id]
		if !ok || item.Workspace != workspace || item.Meta.VaultID != vaultID {
			return VaultItem{}, sql.ErrNoRows
		}
		return item.Meta, nil
	}
	var item VaultItem
	var tags, created, updated string
	err := p.db.QueryRowContext(ctx, `SELECT id,vault_id,item_type,name,username,uri,folder,tags,favorite,trashed,who,acts_for_you,version,created_at,updated_at FROM pm_items WHERE id=$1 AND workspace_id=$2 AND vault_id=$3`, id, workspace, vaultID).Scan(&item.ID, &item.VaultID, &item.Type, &item.Name, &item.Username, &item.URI, &item.Folder, &tags, &item.Favorite, &item.Trashed, &item.Who, &item.ActsForYou, &item.Revision, &created, &updated)
	if err != nil {
		return VaultItem{}, err
	}
	_ = json.Unmarshal([]byte(tags), &item.Tags)
	item.CreatedAt, item.UpdatedAt = parseTime(created), parseTime(updated)
	return item, nil
}

// Only item-bound use evidence contributes to the picture. Editing, asking
// and receiving permission do not establish that someone used a login.
var itemUseActions = []string{"item.reveal", "broker.operation", "native_host.fill", "browser.session.create", "credential_use.ssh.signer"}

func (p *PasswordManager) listItems(ctx context.Context, workspace, vaultID, query string, includeTrashed bool, page, limit int) ([]VaultItem, error) {
	if page < 1 || page > 2147483647 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	if p.memory {
		return itemPage(p.matchingItems(workspace, vaultID, query, includeTrashed), page, limit), nil
	}
	return p.queryItems(ctx, workspace, vaultID, query, includeTrashed, page, limit)
}

func itemPage(items []VaultItem, page, limit int) []VaultItem {
	sort.Slice(items, func(i, j int) bool {
		if items[i].UpdatedAt.Equal(items[j].UpdatedAt) {
			return items[i].ID < items[j].ID
		}
		return items[i].UpdatedAt.After(items[j].UpdatedAt)
	})
	start := (page - 1) * limit
	if start >= len(items) {
		return []VaultItem{}
	}
	end := start + limit
	if end > len(items) {
		end = len(items)
	}
	return items[start:end]
}

func (p *PasswordManager) matchingItems(workspace, vaultID, query string, includeTrashed bool) []VaultItem {
	p.mu.RLock()
	defer p.mu.RUnlock()
	counts := p.itemUseCountsLocked(workspace)
	query = strings.ToLower(query)
	var items []VaultItem
	for _, record := range p.items {
		if record.Workspace != workspace || record.Meta.VaultID != vaultID {
			continue
		}
		item := record.Meta
		if item.Trashed && !includeTrashed {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(item.Name+" "+item.Username+" "+item.URI), query) {
			continue
		}
		item.UseCount = counts[item.ID]
		items = append(items, item)
	}
	return items
}

func (p *PasswordManager) itemUseCountsLocked(workspace string) map[string]int {
	counts := map[string]int{}
	for _, event := range p.events {
		if event.WorkspaceID == workspace && event.Outcome == "success" && slices.Contains(itemUseActions, event.Action) {
			counts[event.ItemID]++
		}
	}
	return counts
}

func (p *PasswordManager) queryItems(ctx context.Context, workspace, vaultID, query string, includeTrashed bool, page, limit int) ([]VaultItem, error) {
	// Search is deliberately metadata-only. The encrypted payload is never
	// loaded for an ordinary list operation.
	like := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(query) + "%"
	args := []any{workspace, vaultID, includeTrashed, query, like, limit, (page - 1) * limit}
	binds := make([]string, len(itemUseActions))
	for i, action := range itemUseActions {
		args = append(args, action)
		binds[i] = fmt.Sprintf("$%d", len(args))
	}
	rows, err := p.db.QueryContext(ctx, `SELECT id,vault_id,item_type,name,username,uri,folder,tags,favorite,trashed,who,acts_for_you,version,created_at,updated_at,
    (SELECT COUNT(*) FROM pm_audit_events e WHERE e.workspace_id=pm_items.workspace_id
     AND e.item_id=pm_items.id AND e.outcome='success' AND e.action IN (`+strings.Join(binds, ",")+`))
    FROM pm_items WHERE workspace_id=$1 AND vault_id=$2 AND ($3 OR trashed=FALSE) AND ($4='' OR LOWER(name) LIKE LOWER($5) ESCAPE '!' OR LOWER(COALESCE(username,'')) LIKE LOWER($5) ESCAPE '!' OR LOWER(COALESCE(uri,'')) LIKE LOWER($5) ESCAPE '!') ORDER BY updated_at DESC,id LIMIT $6 OFFSET $7`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]VaultItem, 0)
	for rows.Next() {
		var item VaultItem
		var tags, created, updated string
		if err := rows.Scan(&item.ID, &item.VaultID, &item.Type, &item.Name, &item.Username, &item.URI, &item.Folder, &tags, &item.Favorite, &item.Trashed, &item.Who, &item.ActsForYou, &item.Revision, &created, &updated, &item.UseCount); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(tags), &item.Tags)
		item.CreatedAt, item.UpdatedAt = parseTime(created), parseTime(updated)
		items = append(items, item)
	}
	return items, rows.Err()
}
