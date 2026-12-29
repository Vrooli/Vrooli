package wiring

import (
	"context"
	"errors"
	"runtime"

	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/managedhost"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/companionchoice"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/computers"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

type localCompanionRuntime struct{}

func (localCompanionRuntime) Inspect(ctx context.Context, home string) (companionchoice.RuntimeObservation, error) {
	var result companionchoice.RuntimeObservation
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return result, nil
	}
	identity, managed, err := releaseinstall.VerifiedRuntime(ctx, home)
	if err != nil {
		receipt, found, readErr := releaseinstall.ReadReceipt(home)
		if readErr != nil || !found || receipt.Runtime == nil {
			return result, nil
		}
		result.Managed = true
		result.Companion = companionchoice.Companion{
			BlockerCode: companionchoice.BlockerCompanionNotVerified,
			Detail:      "The selected managed release or its companion could not be verified: " + err.Error(),
			SetupPath:   "Review the same fixed release to repair the verified managed runtime, then review this choice again.",
		}
		return result, nil
	}
	if managed {
		result.Managed = true
		result.ReleaseVersion = identity.Version
		if identity.Companion != nil {
			result.Companion = companionchoice.Companion{
				Verified: true, Version: identity.Companion.Version,
				SHA256: identity.Companion.SHA256, ReleaseVersion: identity.Version,
			}
		} else {
			result.Companion = companionchoice.Companion{
				BlockerCode: companionchoice.BlockerCompanionNotAvailable,
				Detail:      "This verified minimal release is a legacy generation without the signed Desktop Companion.",
				SetupPath:   "Review and confirm a newer fixed signed release that includes the verified companion, then review this choice again.",
			}
		}
		return result, nil
	}
	companion, companionErr := releaseinstall.VerifiedFullSetupCompanion(ctx, home)
	if companionErr != nil {
		result.Companion = companionchoice.Companion{
			BlockerCode: companionchoice.BlockerCompanionNotVerified,
			Detail:      "The installed Desktop Companion or its signed freshness proof did not verify against the signed full setup release.",
			SetupPath:   "Review and confirm the same fixed signed full setup release to repair the verified companion, then review this choice again. Local file or sidecar substitution is not accepted.",
		}
		return result, nil
	}
	if companion == nil {
		full, err := releaseinstall.IdentifyFullSetupInstallation(ctx, home)
		if err != nil || !full.Verified {
			result.Companion = companionchoice.Companion{
				BlockerCode: companionchoice.BlockerCompanionNotVerified,
				Detail:      "No verified current-account Windows full setup was found for desktop availability.",
				SetupPath:   "Finish the supported full local Windows setup first, then review this choice again.",
			}
			return result, nil
		}
		result.ReleaseVersion = full.Version
		result.Companion = companionchoice.Companion{
			BlockerCode: companionchoice.BlockerCompanionNotAvailable,
			Detail:      "The verified full setup release's signed manifest does not publish the Desktop Companion.",
			SetupPath:   "Review and confirm a fixed signed full setup release that includes the signed Desktop Companion, then review this choice again.",
		}
		return result, nil
	}
	result.ReleaseVersion = companion.Version
	result.Companion = companionchoice.Companion{
		Verified: true, Version: companion.Version, SHA256: companion.SHA256, ReleaseVersion: companion.Version,
	}
	return result, nil
}

type localCompanionAgent struct{}

func companionBridgeAgentRuntime(home, stateDir string) managedhost.BridgeAgentRuntime {
	return managedhost.BridgeAgentRuntime{
		Home: home, StateDir: stateDir, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
	}
}

func (localCompanionAgent) Inspect(ctx context.Context, home, stateDir string) (companionchoice.AgentService, error) {
	observed, err := managedhost.InspectBridgeAgentCompanion(ctx, companionBridgeAgentRuntime(home, stateDir))
	if errors.Is(err, managedhost.ErrBridgeAgentMissing) || errors.Is(err, managedhost.ErrBridgeAgentManaged) {
		return companionchoice.AgentService{Name: nodestate.AgentServiceName}, nil
	}
	if err != nil {
		return companionchoice.AgentService{}, err
	}
	return companionAgent(observed), nil
}

func (localCompanionAgent) Reconcile(ctx context.Context, home, stateDir string, enabled bool) (companionchoice.AgentService, error) {
	observed, err := managedhost.ReconcileBridgeAgentCompanion(ctx, companionBridgeAgentRuntime(home, stateDir), enabled)
	if err != nil {
		return companionchoice.AgentService{}, err
	}
	return companionAgent(observed), nil
}

func companionAgent(observed managedhost.BridgeAgentObservation) companionchoice.AgentService {
	return companionchoice.AgentService{
		Name: observed.ServiceName, Installed: observed.Installed, Configured: observed.Configured,
		Running: observed.Running, OptedIn: observed.OptedIn, UserScoped: observed.UserScoped, Detail: observed.Detail,
	}
}

func reconnectApprovedJoin(ctx context.Context, invitation computers.JoinInvitation) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	home, err := config.HomeDir()
	if err != nil {
		return err
	}
	_, err = managedhost.ReconnectApprovedManagedAgent(ctx, companionBridgeAgentRuntime(home, ""), invitation.ControlPlaneURL)
	return err
}

// CompanionChoice builds the production current-account desktop availability owner.
func CompanionChoice() *companionchoice.Service {
	return companionchoice.New(companionchoice.Config{
		Platform:  companionchoice.Platform{OS: runtime.GOOS, Arch: runtime.GOARCH},
		Home:      config.HomeDir,
		StateDir:  func() (string, error) { return installation.AgentStateDir(), nil },
		Runtime:   localCompanionRuntime{},
		Agent:     localCompanionAgent{},
		Authorize: currentAccountAuthority,
	})
}
