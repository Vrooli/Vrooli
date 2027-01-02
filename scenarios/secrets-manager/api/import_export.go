package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

const (
	maxPortableItems   = 1000
	maxPortablePayload = 8 * 1024 * 1024
)

type portableItem struct {
	Metadata   VaultItem         `json:"metadata"`
	Ciphertext string            `json:"ciphertext,omitempty"`
	Fields     map[string]string `json:"fields,omitempty"`
}

type portableBundle struct {
	Version int            `json:"version"`
	Format  string         `json:"format"`
	VaultID string         `json:"vault_id"`
	Items   []portableItem `json:"items"`
}

type exportHandle struct {
	ID, Workspace, VaultID, Format, CapabilityDigest, EncryptedPayload string
	Expires                                                            time.Time
	Used                                                               bool
}

type exportInput struct {
	Format        string   `json:"format"`
	ItemIDs       []string `json:"item_ids"`
	RequestDigest string   `json:"request_digest,omitempty"`
}

type importPreviewInput struct {
	Bundle string `json:"bundle"`
}

type importCommitInput struct {
	Bundle          string `json:"bundle"`
	DuplicatePolicy string `json:"duplicate_policy"`
}

func randomCapability() (string, string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	digest := sha256.Sum256([]byte(token))
	return token, base64.RawURLEncoding.EncodeToString(digest[:]), nil
}

func (p *PasswordManager) exportBundle(ctx context.Context, workspace, actor, vaultID string, input exportInput, assurance string) (exportHandle, string, error) {
	vault, err := p.ensureVault(ctx, workspace, vaultID)
	if err != nil {
		return exportHandle{}, "", err
	}
	if vault.Status == "locked" {
		return exportHandle{}, "", errVaultLocked
	}
	switch input.Format {
	case "", "native":
		input.Format = "native"
	case "plaintext":
		if err := p.consumeAssurance(ctx, workspace, actor, "export:"+vaultID, input.RequestDigest, assurance); err != nil {
			return exportHandle{}, "", err
		}
	default:
		return exportHandle{}, "", errors.New("export format must be native or plaintext")
	}
	items, err := p.exportItems(ctx, workspace, vaultID, input.ItemIDs, input.Format == "plaintext")
	if err != nil {
		return exportHandle{}, "", err
	}
	payload, err := json.Marshal(portableBundle{Version: 1, Format: input.Format, VaultID: vaultID, Items: items})
	if err != nil {
		return exportHandle{}, "", err
	}
	if len(payload) > maxPortablePayload {
		return exportHandle{}, "", errors.New("export exceeds the 8 MiB safety bound")
	}
	return p.issueExport(ctx, workspace, vaultID, input.Format, payload)
}

func (p *PasswordManager) exportItems(ctx context.Context, workspace, vaultID string, ids []string, plaintext bool) ([]portableItem, error) {
	if len(ids) > maxPortableItems {
		return nil, errors.New("export contains too many items")
	}
	selected := make(map[string]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}
	result := make([]portableItem, 0)
	add := func(record vaultRecord) error {
		if len(selected) > 0 && !selected[record.Meta.ID] {
			return nil
		}
		if len(result) >= maxPortableItems {
			return errors.New("invalid export: select at most 1000 items")
		}
		item := portableItem{Metadata: record.Meta}
		if plaintext {
			fields, err := p.decrypt(vaultID, record.Meta.ID, record.Ciphertext)
			if err != nil {
				return err
			}
			item.Fields = fields
		} else {
			item.Ciphertext = record.Ciphertext
		}
		result = append(result, item)
		return nil
	}
	if err := p.visitActiveRecords(ctx, workspace, vaultID, add); err != nil {
		return nil, err
	}
	return result, nil
}

func (p *PasswordManager) redeemExport(ctx context.Context, workspace, handleID, token string) (portableBundle, error) {
	digest := sha256.Sum256([]byte(token))
	digestText := base64.RawURLEncoding.EncodeToString(digest[:])
	var vaultID, encrypted string
	if p.memory {
		return p.redeemMemoryExport(workspace, handleID, digestText)
	}
	var expires string
	if err := p.db.QueryRowContext(ctx, `SELECT vault_id,encrypted_payload,expires_at FROM pm_export_handles WHERE id=$1 AND workspace_id=$2 AND capability_digest=$3 AND used_at IS NULL`, handleID, workspace, digestText).Scan(&vaultID, &encrypted, &expires); err != nil {
		return portableBundle{}, errAccessDenied
	}
	if time.Now().After(parseTime(expires)) {
		return portableBundle{}, errAccessDenied
	}
	if err := p.checkVaultRead(ctx, workspace, vaultID); err != nil {
		return portableBundle{}, err
	}
	fields, err := p.decrypt(vaultID, "export/"+handleID, encrypted)
	if err != nil {
		return portableBundle{}, errAccessDenied
	}
	result, err := p.db.ExecContext(ctx, `UPDATE pm_export_handles SET used_at=CURRENT_TIMESTAMP WHERE id=$1 AND workspace_id=$2 AND used_at IS NULL`, handleID, workspace)
	if err != nil {
		return portableBundle{}, err
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return portableBundle{}, errAccessDenied
	}
	var bundle portableBundle
	if err := json.Unmarshal([]byte(fields["payload"]), &bundle); err != nil {
		return portableBundle{}, errAccessDenied
	}
	return bundle, nil
}

func (p *PasswordManager) importedFields(vaultID string, item portableItem) (map[string]string, bool) {
	fields, err := p.decrypt(vaultID, item.Metadata.ID, item.Ciphertext)
	if err != nil || fields["username"] != item.Metadata.Username || fields["uri"] != item.Metadata.URI {
		return nil, false
	}
	return fields, validateItemInput(item.Metadata.Type, item.Metadata.Name, fields) == nil
}

func (p *PasswordManager) previewImport(ctx context.Context, workspace, vaultID string, bundle portableBundle) (map[string]any, error) {
	if bundle.Version != 1 || bundle.Format != "native" || len(bundle.Items) > maxPortableItems {
		return nil, errors.New("unsupported or oversized native import")
	}
	index, err := p.importIndex(ctx, workspace, vaultID)
	if err != nil {
		return nil, err
	}
	duplicates := make([]string, 0)
	unsupported := make([]string, 0)
	for _, item := range bundle.Items {
		if _, valid := p.importedFields(bundle.VaultID, item); !valid {
			unsupported = append(unsupported, item.Metadata.ID)
			continue
		}
		key := identityFor(item.Metadata)
		items := index[key]
		if len(items) > 0 {
			duplicates = append(duplicates, item.Metadata.Name)
		}
		index[key] = append(items, item.Metadata)
	}
	return map[string]any{"version": bundle.Version, "format": bundle.Format, "item_count": len(bundle.Items), "duplicate_candidates": duplicates, "unsupported_items": unsupported, "requires_duplicate_policy": len(duplicates) > 0}, nil
}

func (p *PasswordManager) importNative(ctx context.Context, workspace, vaultID, actor string, bundle portableBundle, policy string) (map[string]any, error) {
	if policy != "skip" && policy != "rename" && policy != "replace" {
		return nil, errors.New("duplicate_policy must be skip, rename, or replace")
	}
	if bundle.Version != 1 || bundle.Format != "native" || len(bundle.Items) > maxPortableItems {
		return nil, errors.New("unsupported or oversized native import")
	}
	index, err := p.importIndex(ctx, workspace, vaultID)
	if err != nil {
		return nil, err
	}
	if policy == "replace" {
		if err := bundle.validateReplacement(index); err != nil {
			return nil, err
		}
	}
	return p.applyImport(ctx, workspace, vaultID, actor, bundle, policy, index)
}

func (p *PasswordManager) issueExport(ctx context.Context, workspace, vaultID, format string, payload []byte) (exportHandle, string, error) {
	token, digest, err := randomCapability()
	if err != nil {
		return exportHandle{}, "", err
	}
	handle := exportHandle{ID: uuid.NewString(), Workspace: workspace, VaultID: vaultID, Format: format, CapabilityDigest: digest, Expires: time.Now().UTC().Add(5 * time.Minute)}
	if p.memory {
		handle.EncryptedPayload = base64.RawStdEncoding.EncodeToString(payload)
		p.mu.Lock()
		p.exports[handle.ID] = handle
		p.mu.Unlock()
		return handle, token, nil
	}
	sealed, err := p.encrypt(vaultID, "export/"+handle.ID, map[string]string{"payload": string(payload)})
	if err != nil {
		return exportHandle{}, "", err
	}
	_, err = p.db.ExecContext(ctx, `INSERT INTO pm_export_handles(id,workspace_id,vault_id,format,capability_digest,encrypted_payload,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, handle.ID, workspace, vaultID, format, digest, sealed, handle.Expires)
	if err != nil {
		return exportHandle{}, "", err
	}
	return handle, token, nil
}

func (p *PasswordManager) redeemMemoryExport(workspace, handleID, digestText string) (portableBundle, error) {
	p.mu.Lock()
	handle, ok := p.exports[handleID]
	if !ok || handle.Workspace != workspace || handle.Used || time.Now().After(handle.Expires) || handle.CapabilityDigest != digestText {
		p.mu.Unlock()
		return portableBundle{}, errAccessDenied
	}
	if p.vaults[handle.VaultID].Status != "unlocked" {
		p.mu.Unlock()
		return portableBundle{}, errVaultLocked
	}
	handle.Used = true
	p.exports[handleID] = handle
	p.mu.Unlock()
	payload, err := base64.RawStdEncoding.DecodeString(handle.EncryptedPayload)
	if err != nil {
		return portableBundle{}, errAccessDenied
	}
	var bundle portableBundle
	if err := json.Unmarshal(payload, &bundle); err != nil {
		return portableBundle{}, errAccessDenied
	}
	return bundle, nil
}

func (bundle portableBundle) validateReplacement(index map[itemIdentity][]VaultItem) error {
	seen := map[itemIdentity]bool{}
	for _, item := range bundle.Items {
		key := identityFor(item.Metadata)
		if len(index[key]) > 1 || seen[key] {
			return errors.New("invalid replacement: multiple items match this account")
		}
		seen[key] = true
	}
	return nil
}

func (p *PasswordManager) applyImport(ctx context.Context, workspace, vaultID, actor string, bundle portableBundle, policy string, index map[itemIdentity][]VaultItem) (map[string]any, error) {
	created, skipped, renamed := 0, 0, 0
	for _, imported := range bundle.Items {
		fields, valid := p.importedFields(bundle.VaultID, imported)
		if !valid {
			skipped++
			continue
		}
		input := createItemInput{Type: imported.Metadata.Type, Name: imported.Metadata.Name, Username: imported.Metadata.Username, URI: imported.Metadata.URI, Folder: imported.Metadata.Folder, Tags: imported.Metadata.Tags, Favorite: imported.Metadata.Favorite, Fields: fields, ActsForYou: imported.Metadata.ActsForYou}
		key := identityFor(imported.Metadata)
		items := index[key]
		if len(items) > 0 && policy == "skip" {
			skipped++
			continue
		}
		if len(items) > 0 && policy == "replace" {
			updated, err := p.updateItem(ctx, workspace, vaultID, actor, items[0].ID, items[0].Revision, input)
			if err != nil {
				return nil, err
			}
			index[key] = []VaultItem{updated}
			created++
			continue
		}
		if len(items) > 0 {
			input.Name += " (imported)"
			renamed++
		}
		added, err := p.createItem(ctx, workspace, vaultID, actor, uuid.NewString(), input)
		if err != nil {
			return nil, err
		}
		index[identityFor(added)] = append(index[identityFor(added)], added)
		created++
	}
	return map[string]any{"created": created, "skipped": skipped, "renamed": renamed, "source_vault_id": bundle.VaultID}, nil
}
