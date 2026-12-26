package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

func (p *PasswordManager) loadItemRecord(ctx context.Context, workspace, vaultID, itemID string) (vaultRecord, error) {
	if p.memory {
		p.mu.RLock()
		item, ok := p.items[itemID]
		p.mu.RUnlock()
		if !ok || item.Workspace != workspace || item.Meta.VaultID != vaultID {
			return vaultRecord{}, sql.ErrNoRows
		}
		return item, nil
	}
	return scanItemRecord(p.db.QueryRowContext(ctx, recordSelect+` WHERE id=$1 AND workspace_id=$2 AND vault_id=$3`, itemID, workspace, vaultID), workspace)
}

// Older stores recorded only the last edit. It gives a lower bound on
// password age, which later metadata changes must never move forward.
const backfillItemChangeTimes = `UPDATE pm_items SET password_changed_at=updated_at WHERE password_changed_at IS NULL`

const recordSelect = `SELECT id,vault_id,item_type,name,username,uri,folder,tags,favorite,trashed,who,acts_for_you,version,encrypted_payload,created_at,updated_at,password_changed_at FROM pm_items`

func scanItemRecord(row interface{ Scan(...any) error }, workspace string) (vaultRecord, error) {
	var record vaultRecord
	item := &record.Meta
	var tags, created, updated, passwordChanged string
	if err := row.Scan(&item.ID, &item.VaultID, &item.Type, &item.Name, &item.Username, &item.URI, &item.Folder, &tags, &item.Favorite, &item.Trashed, &item.Who, &item.ActsForYou, &item.Revision, &record.Ciphertext, &created, &updated, &passwordChanged); err != nil {
		return vaultRecord{}, err
	}
	if err := json.Unmarshal([]byte(tags), &item.Tags); err != nil {
		return vaultRecord{}, err
	}
	record.PasswordChangedAt = parseTime(passwordChanged)
	item.CreatedAt, item.UpdatedAt, record.Workspace = parseTime(created), parseTime(updated), workspace
	return record, nil
}

// Reads must never create a vault. Missing and foreign vaults both have
// empty scoped lists and missing item details, independent of their lock.
func (p *PasswordManager) checkVaultRead(ctx context.Context, workspace, vaultID string) error {
	var status string
	if p.memory {
		p.mu.RLock()
		v := p.vaults[vaultID]
		p.mu.RUnlock()
		if v.Workspace != workspace {
			return nil
		}
		status = v.Status
	} else {
		err := p.db.QueryRowContext(ctx, `SELECT status FROM pm_vaults WHERE id=$1 AND workspace_id=$2`, vaultID, workspace).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	if status != "unlocked" {
		return errVaultLocked
	}
	return nil
}

// Checkup and export stream encrypted rows. Ordinary list and search
// queries stay metadata-only. The visitor must not acquire the pool or lock.
func (p *PasswordManager) visitActiveRecords(ctx context.Context, workspace, vaultID string, visit func(vaultRecord) error) error {
	if p.memory {
		return p.visitMemoryRecords(workspace, vaultID, visit)
	}
	rows, err := p.db.QueryContext(ctx, recordSelect+` WHERE workspace_id=$1 AND vault_id=$2 AND trashed=FALSE ORDER BY updated_at DESC,id`, workspace, vaultID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		record, err := scanItemRecord(rows, workspace)
		if err != nil {
			return err
		}
		if err := visit(record); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (p *PasswordManager) visitMemoryRecords(workspace, vaultID string, visit func(vaultRecord) error) error {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, record := range p.items {
		if record.Workspace == workspace && record.Meta.VaultID == vaultID && !record.Meta.Trashed {
			if err := visit(record); err != nil {
				return err
			}
		}
	}
	return nil
}
