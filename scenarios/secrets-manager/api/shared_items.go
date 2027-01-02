package main

import (
	"context"
	"net/http"
	"sort"
)

const sharedItemsPath = "/shared/items"

func sharedItemsRequest(r *http.Request) bool {
	return r.Method == http.MethodGet && r.URL.Path == "/api/v1"+sharedItemsPath
}

// Keep this public projection independent of VaultItem. Even its ordinary
// metadata includes account and site information that belongs to the owner.
type sharedItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	Who  string `json:"who"`
}

func (h *passwordManagerHandlers) sharedItems(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !workspaceAllowed("local") {
		writeVaultError(w, errAccessDenied)
		return
	}
	items, err := h.manager.sharedItems(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "shared_items_unavailable"})
		return
	}
	// The inventory carries identity, field, label, requirement, configured
	// flag, provider and consumers. In open testing mode each configured row
	// also carries its credential value so the operator can see and manage
	// everything; in strict mode the value is left empty. The list is identical
	// on every origin — direct or tunnel — so there is no origin-specific logic.
	// When the host authority is unavailable the list stays empty rather than
	// failing the whole discovery response.
	credentials := make([]projectCredential, 0)
	if h.hostCredentials != nil {
		if rows, credErr := h.hostCredentials(r.Context()); credErr == nil {
			credentials = rows
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "credentials": credentials})
}

// Discovery uses only the personal vault. Caller-supplied workspace, actor,
// policy mode and vault selectors cannot expand the public set.
func (p *PasswordManager) sharedItems(ctx context.Context) ([]sharedItem, error) {
	items := make([]sharedItem, 0)
	add := func(item sharedItem) {
		if _, _, err := applyItemTypeRules(item.Type, item.Who, false); err == nil && supportedVaultItemTypes[item.Type] {
			items = append(items, item)
		}
	}
	if p.memory {
		p.mu.RLock()
		for _, r := range p.items {
			m := r.Meta
			if r.Workspace == "local" && m.VaultID == "personal" && !m.Trashed && !m.ActsForYou && m.Who == itemWhoEveryAgent {
				add(sharedItem{m.ID, m.Name, m.Type, m.Who})
			}
		}
		p.mu.RUnlock()
	} else {
		rows, err := p.db.QueryContext(ctx, `SELECT id,name,item_type,who FROM pm_items
   WHERE workspace_id='local' AND vault_id='personal' AND trashed=FALSE AND acts_for_you=FALSE AND who=$1`, itemWhoEveryAgent)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var item sharedItem
			if err := rows.Scan(&item.ID, &item.Name, &item.Type, &item.Who); err != nil {
				return nil, err
			}
			add(item)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Name == items[j].Name {
			return items[i].ID < items[j].ID
		}
		return items[i].Name < items[j].Name
	})
	return items, nil
}
