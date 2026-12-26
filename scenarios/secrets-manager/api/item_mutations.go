package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

func (p *PasswordManager) updateItem(ctx context.Context, workspace, vaultID, actor, id string, expected int, input createItemInput) (VaultItem, error) {
	if input.Fields == nil {
		input.Fields = map[string]string{}
	}
	input.Fields["username"], input.Fields["uri"] = input.Username, input.URI
	if err := validateItemInput(input.Type, input.Name, input.Fields); err != nil {
		return VaultItem{}, err
	}
	v, err := p.ensureVault(ctx, workspace, vaultID)
	if err != nil {
		return VaultItem{}, err
	}
	if v.Status == "locked" {
		return VaultItem{}, errVaultLocked
	}
	var item VaultItem
	if p.memory {
		item, err = p.updateMemoryItem(workspace, vaultID, actor, id, expected, input)
	} else {
		err = p.persistItemUpdate(ctx, workspace, vaultID, actor, id, expected, input)
	}
	if err != nil {
		return VaultItem{}, err
	}
	p.recordAudit(ctx, auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "item.update", ItemID: id, Outcome: "success"})
	if p.memory {
		return item, nil
	}
	return p.metadata(ctx, workspace, vaultID, id)
}

// Derive both stores' next revision from the same item and sharing rules.
func (p *PasswordManager) nextItemRevision(old vaultRecord, expected int, input createItemInput) (vaultRecord, bool, error) {
	item := old.Meta
	if item.Type != input.Type {
		return vaultRecord{}, false, errors.New("invalid change of item type")
	}
	if item.Revision != expected {
		return vaultRecord{}, false, errItemConflict
	}
	prior, err := p.decrypt(item.VaultID, item.ID, old.Ciphertext)
	if err != nil {
		return vaultRecord{}, false, err
	}
	next := old
	next.Ciphertext, err = p.encrypt(item.VaultID, item.ID, input.Fields)
	if err != nil {
		return vaultRecord{}, false, err
	}
	item.Who, item.ActsForYou, err = applyItemTypeRules(item.Type, item.Who, item.ActsForYou || input.ActsForYou)
	if err != nil {
		return vaultRecord{}, false, err
	}
	item.Name, item.Username, item.URI = input.Name, input.Username, input.URI
	item.Folder, item.Tags, item.Favorite = input.Folder, normalizeTags(input.Tags), input.Favorite
	item.Revision++
	item.UpdatedAt = time.Now().UTC()
	changed := prior["password"] != input.Fields["password"]
	if changed {
		next.PasswordChangedAt = item.UpdatedAt
	}
	next.Meta = item
	return next, changed, nil
}

func (p *PasswordManager) updateMemoryItem(workspace, vaultID, actor, id string, expected int, input createItemInput) (VaultItem, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	old, ok := p.items[id]
	if !ok || old.Workspace != workspace || old.Meta.VaultID != vaultID {
		return VaultItem{}, sql.ErrNoRows
	}
	next, _, err := p.nextItemRevision(old, expected, input)
	if err != nil {
		return VaultItem{}, err
	}
	history := append(p.history[id], itemHistoryRecord{ID: uuid.NewString(), ItemID: id, Version: old.Meta.Revision, ChangedBy: actor, Ciphertext: old.Ciphertext, ChangedAt: next.Meta.UpdatedAt})
	if len(history) > 20 {
		history = history[len(history)-20:]
	}
	p.history[id] = history
	p.items[id] = next
	return next.Meta, nil
}

func (p *PasswordManager) persistItemUpdate(ctx context.Context, workspace, vaultID, actor, id string, expected int, input createItemInput) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if input.rotationReceipt != "" {
		result, err := tx.ExecContext(ctx, `DELETE FROM pm_password_rotations WHERE item_id=$1 AND receipt_id=$2 AND revision=$3 AND status='unconfirmed'`, id, input.rotationReceipt, input.rotationRevision)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errItemConflict
		}
	}
	old, err := scanItemRecord(tx.QueryRowContext(ctx, recordSelect+` WHERE id=$1 AND workspace_id=$2 AND vault_id=$3`, id, workspace, vaultID), workspace)
	if err != nil {
		return err
	}
	record, changed, err := p.nextItemRevision(old, expected, input)
	if err != nil {
		return err
	}
	if err := saveItemRevision(ctx, tx, actor, record, changed); err != nil {
		return err
	}
	return tx.Commit()
}

func saveItemRevision(ctx context.Context, tx *sql.Tx, actor string, record vaultRecord, passwordChanged bool) error {
	item := record.Meta
	id, workspace, expected := item.ID, record.Workspace, item.Revision-1
	tags, _ := json.Marshal(item.Tags)
	if _, err := tx.ExecContext(ctx, `INSERT INTO pm_item_history(id,item_id,version,encrypted_payload,changed_by) SELECT $1,id,version,encrypted_payload,$2 FROM pm_items WHERE id=$3`, uuid.NewString(), actor, id); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE pm_items SET item_type=$1,name=$2,username=$3,uri=$4,folder=$5,tags=$6,favorite=$7,version=$8,encrypted_payload=$9,who=$13,acts_for_you=$14,password_changed_at=CASE WHEN $15 THEN CURRENT_TIMESTAMP ELSE password_changed_at END,updated_at=CURRENT_TIMESTAMP WHERE id=$10 AND workspace_id=$11 AND version=$12 AND NOT EXISTS(SELECT 1 FROM pm_password_rotations WHERE item_id=$10)`, item.Type, item.Name, item.Username, item.URI, item.Folder, string(tags), item.Favorite, item.Revision, record.Ciphertext, id, workspace, expected, item.Who, item.ActsForYou, passwordChanged)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return errItemConflict
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM pm_item_history WHERE item_id=$1 AND id NOT IN (SELECT id FROM pm_item_history WHERE item_id=$1 ORDER BY version DESC LIMIT 20)`, id); err != nil {
		return err
	}

	return nil
}

func (p *PasswordManager) listHistory(ctx context.Context, workspace, vaultID, itemID string) ([]map[string]any, error) {
	if _, err := p.metadata(ctx, workspace, vaultID, itemID); err != nil {
		return nil, err
	}
	if p.memory {
		p.mu.RLock()
		records := append([]itemHistoryRecord(nil), p.history[itemID]...)
		p.mu.RUnlock()
		result := make([]map[string]any, 0, len(records))
		for i := len(records) - 1; i >= 0; i-- {
			record := records[i]
			result = append(result, map[string]any{"id": record.ID, "item_id": record.ItemID, "version": record.Version, "changed_by": record.ChangedBy, "changed_at": record.ChangedAt})
		}
		return result, nil
	}
	rows, err := p.db.QueryContext(ctx, `SELECT id,item_id,version,changed_at,changed_by FROM pm_item_history WHERE item_id=$1 ORDER BY version DESC LIMIT 20`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]map[string]any, 0)
	for rows.Next() {
		var id, changedAt, changedBy string
		var version int
		if err := rows.Scan(&id, &itemID, &version, &changedAt, &changedBy); err != nil {
			return nil, err
		}
		result = append(result, map[string]any{"id": id, "item_id": itemID, "version": version, "changed_by": changedBy, "changed_at": parseTime(changedAt)})
	}
	return result, rows.Err()
}

func (p *PasswordManager) setTrashed(ctx context.Context, workspace, vaultID, id string, trashed bool) error {
	return p.setTrashedAtRevision(ctx, workspace, vaultID, id, trashed, 0)
}

func (p *PasswordManager) setTrashedAtRevision(ctx context.Context, workspace, vaultID, id string, trashed bool, expected int) error {
	if p.memory {
		return p.setMemoryTrashed(workspace, vaultID, id, trashed, expected)
	}
	result, err := p.db.ExecContext(ctx, `UPDATE pm_items SET trashed=$1,version=version+1,updated_at=CURRENT_TIMESTAMP WHERE id=$2 AND workspace_id=$3 AND vault_id=$4 AND ($5=0 OR version=$5)`, trashed, id, workspace, vaultID, expected)
	if err == nil && expected != 0 {
		if n, e := result.RowsAffected(); e != nil || n != 1 {
			return errItemConflict
		}
	}
	return err
}

func (p *PasswordManager) reveal(ctx context.Context, workspace, vaultID, id, actor, assurance, requestDigest string, fields []string) (map[string]string, error) {
	v, err := p.ensureVault(ctx, workspace, vaultID)
	if err != nil {
		return nil, err
	}
	if v.Status == "locked" {
		return nil, errVaultLocked
	}
	if err := p.consumeAssurance(ctx, workspace, actor, "reveal:"+id, requestDigest, assurance); err != nil {
		return nil, err
	}
	record, err := p.loadItemRecord(ctx, workspace, vaultID, id)
	if err != nil {
		return nil, err
	}
	if record.Meta.Trashed {
		return nil, errors.New("trashed items cannot be revealed until restored")
	}
	result, err := p.decrypt(vaultID, id, record.Ciphertext)
	if err != nil {
		return nil, err
	}
	p.recordAudit(ctx, auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "item.reveal", ItemID: id, Outcome: "success", Detail: "selected fields only"})
	if len(fields) == 0 {
		return result, nil
	}
	selected := make(map[string]string, len(fields))
	for _, field := range fields {
		if value, ok := result[field]; ok {
			selected[field] = value
		}
	}
	return selected, nil
}

func (p *PasswordManager) lock(ctx context.Context, workspace, vaultID string, locked bool) error {
	if _, err := p.ensureVault(ctx, workspace, vaultID); err != nil {
		return err
	}
	if p.memory {
		p.mu.Lock()
		v, ok := p.vaults[vaultID]
		if !ok || v.Workspace != workspace {
			p.mu.Unlock()
			return sql.ErrNoRows
		}
		if locked {
			v.Status = "locked"
		} else {
			v.Status = "unlocked"
		}
		p.vaults[vaultID] = v
		p.mu.Unlock()
		if locked {
			p.terminateCredentialUse(ctx, workspace, "", vaultID, "vault_locked")
		}
		return nil
	}
	status := "locked"
	if !locked {
		status = "unlocked"
	}
	_, err := p.db.ExecContext(ctx, `UPDATE pm_vaults SET status=$1,updated_at=CURRENT_TIMESTAMP WHERE id=$2 AND workspace_id=$3`, status, vaultID, workspace)
	if err == nil && locked {
		if workspace == "local" && vaultID == "personal" {
			p.personal.clear()
		}
		p.terminateCredentialUse(ctx, workspace, "", vaultID, "vault_locked")
	}
	return err
}

func (p *PasswordManager) setMemoryTrashed(workspace, vaultID, id string, trashed bool, expected int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	item, ok := p.items[id]
	if !ok || item.Workspace != workspace || item.Meta.VaultID != vaultID {
		return sql.ErrNoRows
	}
	if expected != 0 && item.Meta.Revision != expected {
		return errItemConflict
	}
	item.Meta.Trashed = trashed
	item.Meta.Revision++
	item.Meta.UpdatedAt = time.Now().UTC()
	p.items[id] = item
	return nil
}
