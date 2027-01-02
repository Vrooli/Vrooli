package main

import "context"

func (p *PasswordManager) checkWorkspaceLock(ctx context.Context, workspace string) error {
	if p.memory {
		p.mu.RLock()
		defer p.mu.RUnlock()
		for _, vault := range p.vaults {
			if vault.Workspace == workspace && vault.Status != "unlocked" {
				return errVaultLocked
			}
		}
		return nil
	}
	var locked bool
	if err := p.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM pm_vaults WHERE workspace_id=$1 AND status <> 'unlocked')", workspace).Scan(&locked); err != nil {
		return err
	}
	if locked {
		return errVaultLocked
	}
	return nil
}
