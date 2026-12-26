package main

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

func accountOperation(operation string) bool {
	switch operation {
	case "rotate_password", "enable_totp", "close_account":
		return true
	}
	return false
}

// An account session pins the item revision and configured forms for one chore.
// Each form rechecks live access, including a separate verification sign-in.
type accountSession struct {
	manager          *PasswordManager
	record           vaultRecord
	adapter          accountAdapter
	actor, operation string
	grant            *grantRecord
	executor         trustedBrowserExecutor
}

func (p *PasswordManager) accountSession(ctx context.Context, workspace, vault, id, actor, operation string, grant *grantRecord) (accountSession, error) {
	if err := p.checkVaultRead(ctx, workspace, vault); err != nil {
		return accountSession{}, err
	}
	record, err := p.loadItemRecord(ctx, workspace, vault, id)
	if err != nil {
		return accountSession{}, err
	}
	return accountSession{manager: p, record: record, actor: actor, operation: operation, grant: grant, adapter: adapterFor(workspace, record.Meta)}, nil
}

func (s *accountSession) credentials() (map[string]string, error) {
	item := s.record.Meta
	fields, err := s.manager.decrypt(item.VaultID, item.ID, s.record.Ciphertext)
	if err != nil || fields["password"] == "" {
		return nil, errAccessDenied
	}
	return fields, nil
}

func (s *accountSession) connect() error {
	s.manager.mu.RLock()
	defer s.manager.mu.RUnlock()
	s.executor = s.manager.browserExec
	if s.executor == nil {
		return errCredentialExecutorUnsupported
	}
	return nil
}

func (s *accountSession) submit(ctx context.Context, name, password, next, code string) bool {
	p, workspace, item := s.manager, s.record.Workspace, s.record.Meta
	if p.checkVaultRead(ctx, workspace, item.VaultID) != nil {
		return false
	}
	if s.grant != nil {
		current, err := p.getGrant(ctx, workspace, s.grant.ID)
		if err != nil || !p.grantAllows(ctx, current, s.actor, item.ID, s.operation, time.Now()) {
			return false
		}
	}
	meta, err := p.metadata(ctx, workspace, item.VaultID, item.ID)
	if err != nil || meta.Trashed || meta.Revision != item.Revision {
		return false
	}
	return runAccountForm(ctx, s.executor, s.adapter.Origin, s.adapter.Forms[name], item.Username, password, next, code)
}

func (s *accountSession) audit(ctx context.Context, action string, receipt rotationReceipt) {
	s.manager.recordAudit(ctx, auditEvent{WorkspaceID: s.record.Workspace, ActorID: s.actor, ItemID: s.record.Meta.ID, Action: action, CorrelationID: receipt.ID, Outcome: receipt.Status, Destination: s.adapter.Origin})
}

// The owner must already have saved the site's enrollment seed. Neither
// the seed nor credentials are accepted from or returned to the caller.
func (p *PasswordManager) runAccountChore(ctx context.Context, grant grantRecord, actor, operation string) (rotationReceipt, error) {
	p.rotationMu.Lock()
	defer p.rotationMu.Unlock()
	if p.memory || !grant.OneUse || !p.grantAllows(ctx, grant, actor, grant.ItemID, operation, time.Now()) {
		return rotationReceipt{}, errAccessDenied
	}
	session, err := p.accountSession(ctx, grant.WorkspaceID, grant.VaultID, grant.ItemID, actor, operation, &grant)
	if err != nil {
		return rotationReceipt{}, err
	}
	if err := session.checkChore(ctx); err != nil {
		return rotationReceipt{}, err
	}
	return session.performChore(ctx)
}

func (s *accountSession) checkChore(ctx context.Context) error {
	if s.operation != "close_account" && s.operation != "enable_totp" {
		return errAccessDenied
	}
	if !s.adapter.supports(s.operation) || s.adapter.Origin != s.grant.Target || s.record.Meta.Who == itemWhoOnlyMe {
		return errAccessDenied
	}
	var pending bool
	if err := s.manager.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pm_password_rotations WHERE item_id=$1)`, s.record.Meta.ID).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return errItemConflict
	}
	return nil
}

func (s *accountSession) performChore(ctx context.Context) (rotationReceipt, error) {
	var receipt rotationReceipt
	fields, err := s.credentials()
	if err != nil {
		return receipt, err
	}
	var code string
	if fields["totp"] != "" || s.operation == "enable_totp" {
		code, err = generateTOTPCode(fields["totp"], time.Now(), 30, 6, "SHA1")
		if err != nil {
			return receipt, errors.New("valid two-step setup key required")
		}
	}
	if err := s.connect(); err != nil {
		return receipt, err
	}
	if err := s.manager.consumeGrantUse(ctx, s.record.Workspace, s.grant.ID); err != nil {
		return receipt, errAccessDenied
	}
	receipt = rotationReceipt{Available: true, Revision: s.record.Meta.Revision, Status: "unconfirmed", ID: uuid.NewString()}
	if s.submit(ctx, s.operation, fields["password"], "", code) {
		s.confirmChore(ctx, fields["password"], code, &receipt)
	}
	s.audit(ctx, "account."+s.operation, receipt)
	return receipt, nil
}

func (s *accountSession) confirmChore(ctx context.Context, password, code string, receipt *rotationReceipt) {
	switch s.operation {
	case "enable_totp":
		if s.submit(ctx, "login", password, "", code) {
			receipt.Status = "verified"
		}
	case "close_account":
		// A site acknowledgment never authorizes permanent deletion.
		receipt.Status = "closed"
		p, workspace, item := s.manager, s.record.Workspace, s.record.Meta
		p.revokeAgentGrantsForItem(ctx, workspace, item.ID)
		result, err := p.db.ExecContext(ctx, `UPDATE pm_items SET trashed=TRUE,who='only_me',version=version+1,updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND workspace_id=$2 AND vault_id=$3 AND version=$4`, item.ID, workspace, item.VaultID, item.Revision)
		if err == nil {
			if n, _ := result.RowsAffected(); n == 1 {
				receipt.Status = "closed_and_archived"
				receipt.Revision++
			}
		}
	}
}
