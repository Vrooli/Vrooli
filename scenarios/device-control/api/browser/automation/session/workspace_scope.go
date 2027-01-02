package session

import (
	"context"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

// SetWorkspaceScope coordinates an agent turn in the private managed-target
// owner. It does not expose the underlying driver lease.
func (s *Session) SetWorkspaceScope(ctx context.Context, sequence uint64, scope *driver.WorkspaceScope) error {
	return s.client.SetWorkspaceScope(ctx, s.id, s.executionID, s.leaseID, sequence, scope)
}
