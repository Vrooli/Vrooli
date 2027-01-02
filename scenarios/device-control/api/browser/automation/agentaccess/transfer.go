package agentaccess

import (
	"context"
	"errors"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

var ErrBrowserTransferBudgetExceeded = errors.New("browser transfer budget exhausted")

// DriverTransferBudget checks the owner's counter before each operation.
// The immutable session binding is supplied by the session, never the caller.
type DriverTransferBudget struct{ Client *driver.Client }

func (b DriverTransferBudget) AuthorizeBrowserBytes(ctx context.Context, req sessionpermission.ActionRequest, limit int64) error {
	if b.Client == nil || limit <= 0 {
		return errors.New("browser transfer accounting unavailable")
	}
	used, err := b.Client.TransferBytes(ctx, req.SessionID, req.OwnerID, req.LeaseID)
	if err != nil {
		return errors.New("browser transfer counter unavailable or incomplete")
	}
	if used >= limit {
		return ErrBrowserTransferBudgetExceeded
	}
	return nil
}
