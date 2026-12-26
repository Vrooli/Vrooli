package control

import (
	"context"
	"errors"
	"time"

	"github.com/vrooli/api-core/owneridentity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
)

// RunDesktopOwner is an optional API-lifetime task. It provisions the managed
// helper's public configuration and keeps grant status live. Every restart
// creates a new admission owner; old grants are deliberately not reconstructed.
// The public HTTP SessionService does not gain desktop authority by enabling it.
func (s *Service) RunDesktopOwner(ctx context.Context, bootstrapPath string, startup <-chan struct{}, report func(error)) error {
	run := func() error {
		config, err := desktophelper.LoadOwnerBootstrap(bootstrapPath)
		if err != nil {
			return err
		}
		owner, err := s.ProvisionDesktopAdmission(config.HelperConfigPath, config.DeviceID, config.Helper)
		if err != nil {
			return err
		}
		// Publish helper configuration before resume, but never accept local
		// IPC or mint a desktop grant while the replacement is fenced. Canceled
		// while still fenced is a clean shutdown, not a cleanup failure.
		select {
		case <-ctx.Done():
			return nil
		case <-startup:
		}
		owner.webSubject = config.OperatorSubject
		owner.confirmAgent = desktophelper.AgentConfirmation(bootstrapPath, config)
		if config.ConfirmOnDesktop {
			owner.pair = confirmDesktopOperator(bootstrapPath, config)
		}
		// A Studio-only setup has no Portal account. Refuse forwarded
		// credentials before consulting any identity service.
		if config.ConfirmOnDesktop || config.OperatorSubject != "" {
			owner.webIdentity = owneridentity.NewClient(owneridentity.Config{Resolver: desktopIdentityResolver{}})
		}
		listener, closeListener, err := desktophelper.ListenOwner(bootstrapPath)
		if err != nil {
			return err
		}
		defer closeListener()
		return owner.serveDesktopOwner(ctx, listener, config.Helper)
	}
	for ctx.Err() == nil {
		err := run()
		if ctx.Err() != nil {
			if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil
			}
			return err
		}
		if err != nil && report != nil {
			report(err)
		}
		timer := time.NewTimer(5 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
	return nil
}
