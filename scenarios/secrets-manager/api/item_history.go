package main

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
)

func (p *PasswordManager) historicalPayload(ctx context.Context, id string, version int) (string, error) {
	if p.memory {
		p.mu.RLock()
		defer p.mu.RUnlock()
		for _, record := range p.history[id] {
			if record.Version == version {
				return record.Ciphertext, nil
			}
		}
		return "", sql.ErrNoRows
	}
	var sealed string
	err := p.db.QueryRowContext(ctx, `SELECT encrypted_payload FROM pm_item_history WHERE item_id=$1 AND version=$2`, id, version).Scan(&sealed)
	return sealed, err
}

// A restore is a new version. Keep today's title, folder and permissions,
// and never move historical credentials to another account or address.
func (p *PasswordManager) restoreVersion(ctx context.Context, workspace, vaultID, actor, id string, version, revision int) (VaultItem, error) {
	item, err := p.metadata(ctx, workspace, vaultID, id)
	if err != nil {
		return VaultItem{}, err
	}
	if item.Revision != revision || item.Trashed {
		return VaultItem{}, errItemConflict
	}
	sealed, err := p.historicalPayload(ctx, id, version)
	if err != nil {
		return VaultItem{}, err
	}
	fields, err := p.decrypt(vaultID, id, sealed)
	if err != nil {
		return VaultItem{}, err
	}
	if fields["username"] != item.Username || fields["uri"] != item.URI {
		return VaultItem{}, errors.New("invalid restore: the account or address changed")
	}
	updated, err := p.updateItem(ctx, workspace, vaultID, actor, id, revision, createItemInput{
		Type: item.Type, Name: item.Name, Username: item.Username, URI: item.URI, Folder: item.Folder, Tags: item.Tags, Favorite: item.Favorite, Fields: fields,
	})
	if err == nil {
		p.recordAudit(ctx, auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "item.restore_version", ItemID: id, Outcome: "success", Detail: "restored version " + strconv.Itoa(version)})
	}
	return updated, err
}
