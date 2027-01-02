package runtimesupervisorsafeguard

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	platformgo "github.com/vrooli/platform-go"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/tuning"
)

// On a Mac nobody is signed in to, only a system service runs. Putting the
// supervisor there takes administrator rights once, and setup is the moment that
// may ask for them. Without them it is a launch agent, and one sentence says
// what is missing. platform-go owns both places and the one copy that runs.

// macFn is this Mac and the person the supervisor runs for.
var macFn = func(home string, opts hostreqkit.EnsureOptions) (platformgo.MacServiceHost, platformgo.MacAccount, error) {
	account, err := platformgo.CurrentMacAccount(home)
	return platformgo.NewMacServiceHost(macAdmin(opts)), account, err
}

// macAdmin runs a command with administrator rights as setup was told to get
// them, or is nil.
func macAdmin(opts hostreqkit.EnsureOptions) func(context.Context, ...string) (string, error) {
	if !hostreqkit.AllowsElevation(opts.SudoMode) {
		return nil
	}
	return func(_ context.Context, argv ...string) (string, error) {
		name, args, err := hostreqkit.WithSudo(opts.SudoMode, argv[0], argv[1:])
		if err != nil {
			return "", err
		}
		out, err := commandOutputFn(name, args...)
		return string(out), err
	}
}

func inspectMac(status hostreqkit.ItemStatus, home string, rendered Rendered, verdict platformgo.Verdict) hostreqkit.ItemStatus {
	ctx := context.Background()
	mac, account, err := macFn(home, hostreqkit.EnsureOptions{})
	if err != nil {
		return hostreqkit.FailureStatus(status, err)
	}
	state, err := mac.Status(ctx, platformgo.MacService{Definition: rendered.Definition, Account: account})
	if err != nil {
		return hostreqkit.FailureStatus(status, err)
	}
	status.Evidence["mac_place"] = string(state.Place)
	if state.Missing != "" {
		status.Notes = append(status.Notes, state.Missing)
	}
	// An older system service that runs does its job. Only an administrator can
	// renew it, so it doesn't hold up a setup without one.
	if verdict.Rejected() || !state.Running || (!state.Current && state.Place != platformgo.MacPlaceSystem) {
		status.Notes = append(status.Notes, fmt.Sprintf("runtime supervisor pending: running=%t current=%t", state.Running, state.Current))
		return status
	}
	status.Applied = true
	status.ExecutionState = hostreqkit.ExecutionAlreadyPresent
	if state.Place == platformgo.MacPlaceSystem && mac.WaitsForDisk(ctx) {
		status.Notes = append(status.Notes, "FileVault is on: after this Mac was switched off, nothing runs before somebody has unlocked the disk.")
	}
	return status
}

// ReconcilePresent uses administrator rights, when setup has them now, for what
// an earlier setup had to leave out.
func (h handler) ReconcilePresent(host hostreqkit.Host, status hostreqkit.ItemStatus, opts hostreqkit.EnsureOptions) (hostreqkit.ItemStatus, error) {
	if !isMacOS(host.OS) {
		return status, nil
	}
	home, root, err := homeAndRoot()
	if err != nil {
		return hostreqkit.FailureStatus(status, err), nil
	}
	mac, account, err := macFn(home, opts)
	if err != nil {
		return hostreqkit.FailureStatus(status, err), nil
	}
	if mac.Admin == nil {
		return status, nil
	}
	rendered, err := Render(host.OS, home, root, "")
	if err != nil {
		return hostreqkit.FailureStatus(status, err), nil
	}
	state, err := mac.Status(context.Background(), platformgo.MacService{Definition: rendered.Definition, Account: account})
	if err != nil {
		return hostreqkit.FailureStatus(status, err), nil
	}
	if state.Missing == "" {
		return status, nil
	}
	status.Applied = false
	return h.Apply(host, status, opts)
}

func convergeMac(ctx context.Context, options ConvergeOptions, result ConvergeResult) (ConvergeResult, error) {
	if options.Ensure.DryRun {
		return result, nil
	}
	mac, account, err := macFn(options.Home, options.Ensure)
	if err != nil {
		return result, err
	}
	service := platformgo.MacService{Definition: result.Rendered.Definition, Account: account}
	if err := os.MkdirAll(filepath.Dir(result.Rendered.LogPath), tuning.PermDir); err != nil {
		return result, fmt.Errorf("create supervisor log directory: %w", err)
	}
	before, err := mac.Status(ctx, service)
	if err != nil {
		return result, err
	}
	state, err := mac.Install(ctx, service)
	if err != nil {
		return result, err
	}
	if options.Restart && state.PID == before.PID {
		if err := mac.Restart(ctx, service); err != nil {
			return result, fmt.Errorf("restart %s: %w", result.Rendered.UnitName, err)
		}
		if state, err = mac.Status(ctx, service); err != nil {
			return result, err
		}
	}
	result.Rendered.Path, result.Place, result.Missing = state.Path, state.Place, state.Missing
	result.Changed = before.Place != state.Place || !before.Current
	result.Restarted = before.Running && state.PID != before.PID
	if result.Active = state.Running; !result.Active {
		return result, fmt.Errorf("%s is not running. %s See %s", result.Rendered.UnitName, state.Missing, result.Rendered.LogPath)
	}
	return result, nil
}
