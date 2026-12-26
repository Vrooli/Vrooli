package desktophelper

import (
	"context"
	"path/filepath"
	"runtime"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"
)

// AgentConfirmation is available only on a Studio-configured login. A Portal
// pin, a standalone package or an explicit owner cannot opt in by HTTP.
func AgentConfirmation(path string, owner OwnerBootstrap) func(context.Context, uuid.UUID) error {
	env := environment.OSReader{}
	dir := RuntimeOwnerDirectory(env)
	if runtime.GOOS != "linux" || dir == "" || environment.Value(env, "VROOLI_RUNTIME_INSTANCE_ID") == "" ||
		path != filepath.Join(dir, "owner.json") || owner.DeviceID != hostdesktop.ID || owner.ConfirmOnDesktop || owner.OperatorSubject != "" || owner.HelperConfigPath != filepath.Join(dir, "helper.json") {
		return nil
	}
	return func(ctx context.Context, run uuid.UUID) error {
		same := func() bool {
			if dir != RuntimeOwnerDirectory(env) || checkPrivateDirectory(dir) != nil {
				return false
			}
			current, err := LoadOwnerBootstrap(path)
			return err == nil && current == owner
		}
		if run == uuid.Nil || !same() {
			return ErrLoginChanged
		}
		cfg, err := currentLogin(ctx, env)
		if err != nil || owner != ownerConfig(dir, owner.Helper.Surface.Target.HostNodeID, cfg, OwnerBootstrap{DeviceID: hostdesktop.ID}) {
			return ErrLoginChanged
		}
		confirm, err := desktopQuestion(env, cfg, "Share for 60 seconds", "Let Web Console run "+run.String()+" see this entire display, click and use navigation keys for up to 60 seconds?\n\nOnly share if you recognize this run. Close private windows first. Never enter a password or approve an account change while sharing. Use Take control in Device Control to end access.")
		if err != nil {
			return err
		}
		if err := VerifyLogin(ctx, &cfg, OpenDesktopLogin, confirm); err != nil {
			return err
		}
		if !same() {
			return ErrLoginChanged
		}
		return nil
	}
}
