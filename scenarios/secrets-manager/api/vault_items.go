package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

func validateItemInput(itemType, name string, fields map[string]string) error {
	if !supportedVaultItemTypes[itemType] {
		return fmt.Errorf("unsupported item type %q", itemType)
	}
	if strings.TrimSpace(name) == "" || len([]rune(name)) > 200 {
		return errors.New("item name is required and must be at most 200 characters")
	}
	if err := validateFieldBounds(fields); err != nil {
		return err
	}
	if uri := fields["uri"]; uri != "" {
		if _, err := credentialTarget(uri); err != nil || strings.HasPrefix(strings.ToLower(uri), "ssh://") != (itemType == "ssh") {
			return errors.New("invalid credential address for this type")
		}
	}
	return validateSpecialFields(itemType, fields)
}

// Personal financial, primary email and device credential records stay owner-only.
func applyItemTypeRules(itemType, who string, actsForYou bool) (string, bool, error) {
	switch itemType {
	case "card", "bank", "main_email", "passkey":
		if who != itemWhoOnlyMe {
			return "", false, errors.New("invalid sharing: this item is owner-only")
		}
		return itemWhoOnlyMe, true, nil
	}
	if who == itemWhoEveryAgent && actsForYou {
		return "", false, errors.New("invalid who: a login that can act for you can never be given to every agent")
	}
	return who, actsForYou, nil
}

func (p *PasswordManager) cipher() (cipher.AEAD, error) {
	if len(p.key) != 32 {
		return nil, errVaultKeyMissing
	}
	block, err := aes.NewCipher(p.key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (p *PasswordManager) encrypt(vaultID, itemID string, fields map[string]string) (string, error) {
	box, err := p.cipher()
	if err != nil {
		return "", err
	}
	plain, err := json.Marshal(fields)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, box.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	aad := []byte("vrooli/password-manager/v1/" + vaultID + "/" + itemID)
	sealed := box.Seal(nil, nonce, plain, aad)
	return base64.RawStdEncoding.EncodeToString(append(nonce, sealed...)), nil
}

func (p *PasswordManager) decrypt(vaultID, itemID, encoded string) (map[string]string, error) {
	box, err := p.cipher()
	if err != nil {
		return nil, err
	}
	raw, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil || len(raw) < box.NonceSize() {
		return nil, errors.New("encrypted item envelope is invalid")
	}
	aad := []byte("vrooli/password-manager/v1/" + vaultID + "/" + itemID)
	plain, err := box.Open(nil, raw[:box.NonceSize()], raw[box.NonceSize():], aad)
	if err != nil {
		return nil, errors.New("encrypted item envelope failed authentication")
	}
	var fields map[string]string
	if err := json.Unmarshal(plain, &fields); err != nil {
		return nil, errors.New("encrypted item payload is invalid")
	}
	return fields, nil
}

func (p *PasswordManager) ensureVault(ctx context.Context, workspace, vaultID string) (vaultRecord, error) {
	workspace = strings.TrimSpace(workspace)
	vaultID = strings.TrimSpace(vaultID)
	if workspace == "" || vaultID == "" {
		return vaultRecord{}, errors.New("workspace and vault are required")
	}
	if p.memory {
		return p.ensureMemoryVault(workspace, vaultID)
	}
	var v vaultRecord
	var created, updated string
	err := p.db.QueryRowContext(ctx, `SELECT id, workspace_id, name, status, created_at, updated_at FROM pm_vaults WHERE id = $1 AND workspace_id = $2`, vaultID, workspace).Scan(&v.Meta.VaultID, &v.Workspace, &v.Meta.Name, &v.Status, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		// Vault IDs are globally unique. A request for an existing vault in a
		// different workspace must fail closed instead of attempting an insert
		// that would leak a uniqueness error or create a cross-tenant alias.
		var existingWorkspace string
		if lookupErr := p.db.QueryRowContext(ctx, `SELECT workspace_id FROM pm_vaults WHERE id=$1`, vaultID).Scan(&existingWorkspace); lookupErr == nil && existingWorkspace != workspace {
			return vaultRecord{}, errAccessDenied
		}
		_, err = p.db.ExecContext(ctx, `INSERT INTO pm_vaults(id, workspace_id, name, status) VALUES($1,$2,$3,'locked')`, vaultID, workspace, vaultID)
		if err != nil {
			return vaultRecord{}, err
		}
		v = vaultRecord{Meta: VaultItem{VaultID: vaultID, Name: vaultID}, Workspace: workspace, Status: "locked"}
		return v, nil
	}
	if err != nil {
		return vaultRecord{}, err
	}
	v.Meta.CreatedAt = parseTime(created)
	v.Meta.UpdatedAt = parseTime(updated)
	return v, nil
}

func parseTime(value string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC()
		}
	}
	return time.Time{}
}

func normalizeTags(tags []string) []string {
	folded := make([]string, len(tags))
	for i, tag := range tags {
		folded[i] = strings.ToLower(tag)
	}
	return uniqueStrings(folded)
}

// Principal IDs and operation paths are case sensitive.
func uniqueStrings(tags []string) []string {
	seen := make(map[string]bool)
	result := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag != "" && !seen[tag] {
			seen[tag] = true
			result = append(result, tag)
		}
	}
	sort.Strings(result)
	return result
}

type createItemInput struct {
	rotationReceipt  string
	rotationRevision int
	Type             string            `json:"type"`
	Name             string            `json:"name"`
	Username         string            `json:"username"`
	URI              string            `json:"uri"`
	Folder           string            `json:"folder"`
	Tags             []string          `json:"tags"`
	Favorite         bool              `json:"favorite"`
	Fields           map[string]string `json:"fields"`
	// Who and ActsForYou carry the login's dial. An empty Who means "only_me",
	// the safe default for the creation path.
	Who        string `json:"who"`
	ActsForYou bool   `json:"acts_for_you"`
}

func (p *PasswordManager) prepareItem(workspace, vaultID string, input createItemInput) (vaultRecord, error) {
	if input.Fields == nil {
		input.Fields = map[string]string{}
	}
	input.Fields["username"] = input.Username
	input.Fields["uri"] = input.URI
	if err := validateItemInput(input.Type, input.Name, input.Fields); err != nil {
		return vaultRecord{}, err
	}
	who := strings.TrimSpace(input.Who)
	if who == "" {
		who = defaultItemWho(input.Type, input.ActsForYou)
	} else {
		normalized, err := normalizeItemWho(who)
		if err != nil {
			return vaultRecord{}, err
		}
		who = normalized
	}
	who, actsForYou, err := applyItemTypeRules(input.Type, who, input.ActsForYou)
	if err != nil {
		return vaultRecord{}, err
	}

	id := uuid.NewString()
	sealed, err := p.encrypt(vaultID, id, input.Fields)
	if err != nil {
		return vaultRecord{}, err
	}
	now := time.Now().UTC()
	item := VaultItem{ID: id, VaultID: vaultID, Type: input.Type, Name: input.Name, Username: input.Username, URI: input.URI, Folder: input.Folder, Tags: normalizeTags(input.Tags), Favorite: input.Favorite, Who: who, ActsForYou: actsForYou, Revision: 1, CreatedAt: now, UpdatedAt: now}
	record := vaultRecord{Meta: item, Workspace: workspace, Ciphertext: sealed, PasswordChangedAt: now}
	return record, nil
}

func insertItem(ctx context.Context, db sqlExecer, record vaultRecord) error {
	item := record.Meta
	tags, _ := json.Marshal(item.Tags)

	_, err := db.ExecContext(ctx, `INSERT INTO pm_items(id,vault_id,workspace_id,item_type,name,username,uri,folder,tags,favorite,trashed,who,acts_for_you,version,encrypted_payload,password_changed_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,FALSE,$11,$12,1,$13,CURRENT_TIMESTAMP)`, item.ID, item.VaultID, record.Workspace, item.Type, item.Name, item.Username, item.URI, item.Folder, string(tags), item.Favorite, item.Who, item.ActsForYou, record.Ciphertext)
	return err
}

func (p *PasswordManager) createItem(ctx context.Context, workspace, vaultID, actor, idem string, input createItemInput) (VaultItem, error) {
	record, err := p.prepareItem(workspace, vaultID, input)
	if err != nil {
		return VaultItem{}, err
	}
	v, err := p.ensureVault(ctx, workspace, vaultID)
	if err != nil {
		return VaultItem{}, err
	}
	if v.Status == "locked" {
		return VaultItem{}, errVaultLocked
	}
	known, err := p.existingItemID(ctx, workspace, idem)
	if err != nil {
		return VaultItem{}, err
	}
	if known != "" {
		return p.metadata(ctx, workspace, vaultID, known)
	}
	item := record.Meta
	id := item.ID
	if p.memory {
		p.mu.Lock()
		p.items[id] = record
		if idem != "" {
			p.idempotent[workspace+":"+idem] = id
		}
		p.mu.Unlock()
		p.recordAudit(ctx, auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "item.create", ItemID: id, Outcome: "success"})
		return item, nil
	}
	known, err = p.insertNewItem(ctx, record, idem)
	if err != nil {
		return VaultItem{}, err
	}
	if known != "" {
		return p.metadata(ctx, workspace, vaultID, known)
	}
	p.recordAudit(ctx, auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "item.create", ItemID: id, Outcome: "success"})
	return item, nil
}

func validateFieldBounds(fields map[string]string) error {
	if len(fields) > 64 {
		return errors.New("item has too many fields")
	}
	total := 0
	for key, value := range fields {
		if strings.TrimSpace(key) == "" || len([]rune(key)) > 100 {
			return errors.New("item field names must be non-empty and bounded")
		}
		total += len(value)
	}
	if total > 256*1024 {
		return errors.New("encrypted item payload exceeds 256 KiB")
	}
	return nil
}

func validateSpecialFields(itemType string, fields map[string]string) error {
	if itemType == "passkey" {
		if strings.TrimSpace(fields["credential_id"]) == "" || !strings.HasPrefix(fields["uri"], "https://") {
			return errors.New("an HTTPS address and credential_id are required for a passkey reference")
		}
		for key := range fields {
			switch key {
			case "username", "uri", "credential_id", "authenticator", "notes":
			default:
				return errors.New("unsupported passkey reference field")
			}
		}
	}
	if itemType == "card" {
		number := strings.TrimSpace(fields["number"])
		if number == "" {
			return errors.New("a card number is required")
		}
		if len([]rune(number)) > 40 {
			return errors.New("invalid card number length")
		}
	}
	return nil
}

func (p *PasswordManager) ensureMemoryVault(workspace, vaultID string) (vaultRecord, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	v, ok := p.vaults[vaultID]
	if !ok {
		v = vaultRecord{Meta: VaultItem{VaultID: vaultID}, Workspace: workspace, Status: "locked"}
		p.vaults[vaultID] = v
	}
	if v.Workspace != workspace {
		return vaultRecord{}, errAccessDenied
	}
	return v, nil
}

func (p *PasswordManager) existingItemID(ctx context.Context, workspace, idem string) (string, error) {
	if idem == "" {
		return "", nil
	}
	if len(idem) > 200 {
		return "", errors.New("Idempotency-Key must be at most 200 characters")
	}
	if p.memory {
		p.mu.RLock()
		defer p.mu.RUnlock()
		return p.idempotent[workspace+":"+idem], nil
	}
	var id string
	err := p.db.QueryRowContext(ctx, `SELECT item_id FROM pm_idempotency WHERE workspace_id=$1 AND idempotency_key=$2`, workspace, idem).Scan(&id)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return id, err
}

// Returns the original item ID if another save won the idempotency race.
func (p *PasswordManager) insertNewItem(ctx context.Context, record vaultRecord, idem string) (string, error) {
	if idem == "" {
		return "", insertItem(ctx, p.db, record)
	}
	workspace, id := record.Workspace, record.Meta.ID
	tx, txErr := p.db.BeginTx(ctx, nil)
	if txErr != nil {
		return "", txErr
	}
	defer func() { _ = tx.Rollback() }()
	if txErr = insertItem(ctx, tx, record); txErr != nil {
		return "", txErr
	}
	result, txErr := tx.ExecContext(ctx, `INSERT INTO pm_idempotency(workspace_id,idempotency_key,item_id) VALUES($1,$2,$3) ON CONFLICT (workspace_id,idempotency_key) DO NOTHING`, workspace, idem, id)
	if txErr != nil {
		return "", txErr
	}
	if count, _ := result.RowsAffected(); count == 0 {
		var knownID string
		if txErr = tx.QueryRowContext(ctx, `SELECT item_id FROM pm_idempotency WHERE workspace_id=$1 AND idempotency_key=$2`, workspace, idem).Scan(&knownID); txErr != nil {
			return "", txErr
		}
		_ = tx.Rollback()
		return knownID, nil
	}
	if txErr = tx.Commit(); txErr != nil {
		return "", txErr
	}
	return "", nil
}
