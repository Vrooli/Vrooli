package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"
)

func validateNativeHostInput(input nativeHostUnlockInput) error {
	if err := validateNativeHostIdentity(input.ExtensionID, input.Origin); err != nil {
		return err
	}
	if input.WorkspaceID == "" || input.GrantID == "" || input.ItemID == "" || input.TabID == "" || input.FrameID == "" || input.DocumentID == "" || input.Revision < 0 {
		return errors.New("native host scope is incomplete")
	}
	return validateNativeField(input.Field)
}

func validateNativeHostMetadataInput(input nativeHostMetadataInput) error {
	if err := validateNativeHostIdentity(input.ExtensionID, input.Origin); err != nil {
		return err
	}
	if input.WorkspaceID == "" || input.TabID == "" || input.FrameID == "" || input.DocumentID == "" {
		return errors.New("native host metadata scope is incomplete")
	}
	return nil
}

func validateNativeHostSaveInput(input nativeHostSaveInput, update bool) error {
	if err := validateNativeHostIdentity(input.ExtensionID, input.Origin); err != nil {
		return err
	}
	if !input.complete() {
		return errors.New("native host save fields are incomplete")
	}
	if update && (input.ItemID == "" || input.Revision < 1) {
		return errors.New("native host update requires item_id and item_revision")
	}
	if err := input.validateURI(); err != nil {
		return err
	}
	return input.validateLengths()
}

func (input nativeHostSaveInput) complete() bool {
	return input.WorkspaceID != "" && input.VaultID != "" && input.TabID != "" && input.FrameID != "" && input.DocumentID != "" && strings.TrimSpace(input.Name) != "" && strings.TrimSpace(input.URI) != "" && strings.TrimSpace(input.Password) != ""
}

func (input nativeHostSaveInput) validateURI() error {
	parsed, err := url.Parse(strings.TrimSpace(input.URI))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || !nativeOriginMatches(parsed.Scheme+"://"+parsed.Host, input.Origin) {
		return errors.New("uri must belong to the current origin")
	}
	return nil
}

func (input nativeHostSaveInput) validateLengths() error {
	if len(input.Name) > 512 || len(input.Username) > 1024 || len(input.URI) > 4096 || len(input.Password) > 32768 || len(input.TOTP) > 128 {
		return errors.New("native host save field exceeds its bound")
	}
	return nil
}

func (p *PasswordManager) enrollNativeHost(ctx context.Context, workspace, actor, extensionID, origin string) error {
	key := workspace + "\x00" + extensionID
	if p.memory {
		p.mu.Lock()
		defer p.mu.Unlock()
		if existing, ok := p.nativeHosts[key]; ok && existing.Status == "active" && existing.EnrolledBy != actor {
			return errAccessDenied
		}
		p.nativeHosts[key] = nativeHostEnrollment{WorkspaceID: workspace, ExtensionID: extensionID, Origin: origin, Status: "active", EnrolledBy: actor, EnrolledAt: time.Now().UTC()}
		return nil
	}
	result, err := p.db.ExecContext(ctx, `INSERT INTO pm_native_host_enrollments(workspace_id,extension_id,origin,enrolled_by,status,revoked_at) VALUES($1,$2,$3,$4,'active',NULL) ON CONFLICT (workspace_id,extension_id) DO UPDATE SET origin=EXCLUDED.origin,enrolled_by=EXCLUDED.enrolled_by,status='active',revoked_at=NULL WHERE pm_native_host_enrollments.status!='active' OR pm_native_host_enrollments.enrolled_by=EXCLUDED.enrolled_by`, workspace, extensionID, origin, actor)
	if err == nil {
		if count, _ := result.RowsAffected(); count != 1 {
			return errAccessDenied
		}
	}
	return err
}

func (p *PasswordManager) nativeHostEnrolled(ctx context.Context, workspace, actor, extensionID, origin string) bool {
	key := workspace + "\x00" + extensionID
	if p.memory {
		p.mu.RLock()
		enrollment, ok := p.nativeHosts[key]
		p.mu.RUnlock()
		return ok && enrollment.Status == "active" && enrollment.Origin == origin && enrollment.EnrolledBy == actor
	}
	var status, storedOrigin string
	if err := p.db.QueryRowContext(ctx, `SELECT status,origin FROM pm_native_host_enrollments WHERE workspace_id=$1 AND extension_id=$2 AND enrolled_by=$3`, workspace, extensionID, actor).Scan(&status, &storedOrigin); err != nil {
		return false
	}
	return status == "active" && storedOrigin == origin
}

func (p *PasswordManager) revokeNativeHost(ctx context.Context, workspace, extensionID, origin string) error {
	key := workspace + "\x00" + extensionID
	if p.memory {
		p.mu.Lock()
		defer p.mu.Unlock()
		enrollment, ok := p.nativeHosts[key]
		if !ok || enrollment.Status != "active" || enrollment.Origin != origin {
			return errAccessDenied
		}
		enrollment.Status = "revoked"
		enrollment.RevokedAt = time.Now().UTC()
		p.nativeHosts[key] = enrollment
		return nil
	}
	result, err := p.db.ExecContext(ctx, `UPDATE pm_native_host_enrollments SET status='revoked',revoked_at=CURRENT_TIMESTAMP WHERE workspace_id=$1 AND extension_id=$2 AND origin=$3 AND status='active'`, workspace, extensionID, origin)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return errAccessDenied
	}
	return nil
}

func (p *PasswordManager) nativeVaultAvailable(ctx context.Context, workspace, vaultID string) error {
	vault, err := p.ensureVault(ctx, workspace, vaultID)
	if err != nil {
		return err
	}
	if vault.Status == "locked" {
		return errVaultLocked
	}
	return nil
}

func nativeItemOrigin(item VaultItem) string {
	origin, _ := browserTargetOrigin(item.URI)
	return origin
}

func nativeItemMatches(item VaultItem, origin string) bool {
	return !item.Trashed && nativeOriginMatches(nativeItemOrigin(item), origin)
}

// Read the revision and ciphertext together. An edit after metadata lookup must
// never release the replacement value to the earlier document.
func (p *PasswordManager) nativeFields(ctx context.Context, workspace, vaultID, itemID string, revision int) (map[string]string, error) {
	if p.brokerOnly(ctx, workspace, itemID) {
		return nil, errAccessDenied
	}
	if err := p.nativeVaultAvailable(ctx, workspace, vaultID); err != nil {
		return nil, err
	}
	var sealed string
	var version int
	if p.memory {
		p.mu.RLock()
		record := p.items[itemID]
		p.mu.RUnlock()
		if record.Workspace != workspace || record.Meta.VaultID != vaultID || record.Meta.Trashed {
			return nil, errAccessDenied
		}
		sealed, version = record.Ciphertext, record.Meta.Revision
	} else if err := p.db.QueryRowContext(ctx, `SELECT version,encrypted_payload FROM pm_items WHERE workspace_id=$1 AND vault_id=$2 AND id=$3 AND NOT trashed`, workspace, vaultID, itemID).Scan(&version, &sealed); err != nil {
		return nil, err
	}
	if version != revision {
		return nil, errItemConflict
	}
	return p.decrypt(vaultID, itemID, sealed)
}

func (p *PasswordManager) nativeCredential(ctx context.Context, workspace, vaultID, itemID string, revision int, field string) (string, error) {
	if err := validateNativeField(field); err != nil {
		return "", err
	}
	fields, err := p.nativeFields(ctx, workspace, vaultID, itemID, revision)
	if err != nil {
		return "", err
	}
	if field == "card" {
		if fields["number"] == "" {
			return "", errAccessDenied
		}
		card, err := json.Marshal(map[string]string{"number": fields["number"], "cardholder": fields["cardholder"], "expiry": fields["expiry"], "cvc": fields["cvc"]})
		return string(card), err
	}
	value := fields[field]
	if value == "" {
		return "", errors.New("requested fill field is empty")
	}
	if field == "totp" {
		return generateTOTPCode(value, time.Now().UTC(), 30, 6, "SHA1")
	}
	return value, nil
}
