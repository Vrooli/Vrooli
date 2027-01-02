package setup

import (
	"context"
	"fmt"
	"io"
)

// runSetupAccount verifies an account against a live source checkout without
// running host setup. It deliberately excludes filesystem preparation,
// privilege, services, credential, resource, CLI, marker, ownership, and
// onboarding work.
func (s *setupService) runSetupAccount(root, home string, opts Options, stdout io.Writer) error {
	ctx := opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.deps.currentHost().ValidateSetup(); err != nil {
		return err
	}
	if _, err := s.deps.loadProject(root); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if opts.profile == nil {
		return fmt.Errorf("setup account requires a profile")
	}
	checkTools := s.deps.checkAccountTools
	if checkTools == nil {
		return fmt.Errorf("setup account tools checker is not configured")
	}
	if err := checkTools(ctx, home, opts.profile.BootstrapTools, stdout); err != nil {
		return err
	}
	return ctx.Err()
}
