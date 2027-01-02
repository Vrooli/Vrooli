package nodebootstrap

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/storage"
	nodestate "github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	projectsetup "github.com/vrooli/vrooli/internal/setup"
)

// A prebuilt developer tree and a managed connection have different
// authority. A managed selection cannot resolve a fallback checkout, mix
// generations or select a workload by an environment or saved override.
func (e *Engine) resolveInstallation(ctx context.Context) error {
	if e.goos == platformWindows {
		receipt, found, err := releaseinstall.VerifiedRuntime(ctx, e.home)
		if err != nil {
			return fmt.Errorf("verify installed connection: %w", err)
		}
		if found {
			return e.selectRuntime(receipt)
		}
	}
	e.prepare()
	return nil
}

func (e *Engine) selectRuntime(receipt releaseinstall.RuntimeIdentity) error {
	o := &e.opts
	if receipt.Runtime == nil || receipt.AgentSHA256 == "" || receipt.Runtime.OS != e.goos || receipt.Runtime.Arch != e.goarch ||
		!strings.EqualFold(e.rt.ExePath, receipt.BinaryPath) {
		return errors.New("enroll using the active managed command on this computer")
	}
	if o.SourceDir != "" || o.CheckoutExplicit || o.SourceDigest != "" || o.Revision != "" || o.GitBaseBranch != "" || o.RepoURL != "" && o.RepoURL != DefaultRepoURL {
		return errors.New("a managed connection cannot select a checkout or source revision")
	}
	if o.SetupProfile != "" && o.SetupProfile != projectsetup.ProfileMinimal ||
		o.SetupEnvironment != "" || o.SetupResources != "" || o.SetupScenarios != "" || o.IncludeOptional || o.ForceSetup || o.SkipSetup {
		return errors.New("this connection only supports the minimal profile without host tools or workloads")
	}
	if o.Limit != "" && o.Limit != nodestate.LevelLook || e.desktopEnabled() || o.DesktopLink || o.ProvisionServiceUser != "" || o.ProvisionSocket != "" || o.Capabilities != "" {
		return errors.New("this release enrolls a look-only connection without desktop control or a provisioning service")
	}
	if o.CredentialPassphraseStdin || e.rt.getenv("BRIDGE_PAIRING_CODE") != "" {
		return errors.New("the managed connection requires approval of the matching words. Do not provide an installation passphrase or a pairing code")
	}
	if !strings.EqualFold(o.ServiceUser, parseEnvFor(e.rt).UserName) || o.ServiceUser == "" {
		return errors.New("the managed service must use the account that installed the connection")
	}
	if !strings.EqualFold(e.stateDir, nodestate.DefaultStateDir(e.goos, e.home, e.rt.getenv)) || pathWithin(e.stateDir, receipt.InstallDir) || strings.EqualFold(e.stateDir, receipt.InstallDir) {
		return errors.New("the managed connection requires the current account's separate Bridge state directory")
	}
	if info, err := os.Lstat(e.stateDir); err == nil {
		if err := storage.VerifyPrivateDirectory(e.stateDir, info); err != nil {
			return fmt.Errorf("check existing connection permissions: %w", err)
		}
		if o.Limit == "" {
			current, err := nodestate.ReadAccessLimit(e.stateDir)
			if err != nil {
				return fmt.Errorf("verify the existing connection limit: %w", err)
			}
			if (current != nil && current.Level != nodestate.LevelLook) || (current == nil && readTrim(nodestate.NodeIDPath(e.stateDir)) != "") {
				return errors.New("this account already allows broader access. Review --limit look-only before changing that decision")
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	_, bridge, agent := e.bundlePaths()
	bridge = filepath.Join(receipt.InstallDir, bridge)
	agent = filepath.Join(receipt.InstallDir, agent)
	for _, choice := range [][2]string{
		{o.WorkDir, receipt.InstallDir},
		{o.VrooliBin, receipt.BinaryPath},
		{o.BridgeCLI, bridge},
		{o.AgentBin, agent},
	} {
		if choice[0] != "" && !strings.EqualFold(choice[0], choice[1]) {
			return errors.New("the CLI, agent and public contracts must come from the same installed release")
		}
	}
	o.SetupProfile = projectsetup.ProfileMinimal
	o.ProvisionHelper = provisionHelperOff
	o.Limit = nodestate.LevelLook
	o.CheckoutDir = ""
	o.WorkDir = receipt.InstallDir
	o.VrooliBin, o.BridgeCLI, o.AgentBin = receipt.BinaryPath, bridge, agent
	e.vrooliBin, e.bridgeCLI, e.agentBin = o.VrooliBin, o.BridgeCLI, o.AgentBin
	e.prebuilt = true
	e.managed = &receipt
	return nil
}

func (e *Engine) checkManagedConnection(ctx context.Context) (stepResult, error) {
	record, found, err := releaseinstall.VerifiedRuntime(ctx, e.home)
	if err != nil || !found || record.Runtime.ManifestSHA256 != e.managed.Runtime.ManifestSHA256 {
		return stepResult{}, errors.Join(errors.New("the installed runtime changed during enrollment"), err)
	}
	if err := storage.EnsurePrivateDirectory(e.stateDir); err != nil {
		return stepResult{}, fmt.Errorf("prepare private connection state: %w", err)
	}
	return ok("verified connection " + record.Version + " and private state for this account"), nil
}

func (e *Engine) matchManagedAgent(status NodeStatus, digest string, since int64) bool {
	return status.Fresh && status.UpdatedUnix >= since && digest != "" && status.AgentSHA256 == digest &&
		e.nodeID != "" && status.reportedNodeID == e.nodeID &&
		strings.TrimRight(status.ControlPlaneURL, "/") == strings.TrimRight(e.opts.ControlPlaneURL, "/")
}

// Keep managed mode through key creation, approval and every scheduled start.
func (e *Engine) agentArguments(args []string) []string {
	if e.managed == nil {
		return args
	}
	return append([]string{nodestate.ManagedConnectionPrefix + e.managed.AgentSHA256}, args...)
}

// Do this before probing a new endpoint or updating saved join intent.
// Disconnect must always be able to reconstruct the reserved definition.
func (e *Engine) checkManagedReservation() error {
	entry, err := e.managedServiceEntry()
	if err != nil {
		return err
	}
	record, err := cliinstall.LoadInstallRecord(e.home)
	if err != nil {
		return err
	}
	recorded, err := record.AgentServiceRecorded(entry)
	if err != nil {
		return err
	}
	if !recorded {
		if _, err := os.Lstat(entry.Path); !os.IsNotExist(err) {
			return errors.New("a Bridge task definition already exists outside this installation. Resolve its ownership before joining")
		}
		return nil
	}
	return e.checkManagedTaskOwner()
}

func (e *Engine) checkManagedTaskOwner() error {
	join, id, err := managedTaskOwner(e.stateDir)
	if err != nil {
		return err
	}
	if join.ServiceUser != e.opts.ServiceUser || join.ControlPlaneURL != e.opts.ControlPlaneURL ||
		(e.nodeID != "" && e.nodeID != id) {
		return errors.New("the saved Windows connection differs. Review node disconnect before changing its controller or account")
	}
	return nil
}

// Record the exact owned definition before registering it. If the process
// dies after registration, a release switch still sees the pending service.
// A retry can resume an incomplete registration, never replace a foreign task.
func (e *Engine) prepareManagedService(ctx context.Context, current agentServiceResult) error {
	entry, err := e.managedServiceEntry()
	if err != nil {
		return err
	}
	if current.Kind != entry.ServiceManager || current.UnitName != entry.ServiceName || current.UnitPath != entry.Path {
		return errors.New("unexpected service name, manager or account")
	}
	if current.Installed && !current.Configured {
		return errors.New("a different Windows task is already installed. Disconnect that task before joining")
	}
	if current.Running && (!current.Installed || !current.Enabled || !current.Configured) {
		return errors.New("unverified running Windows task")
	}
	if err := e.checkManagedTaskOwner(); err != nil {
		return err
	}
	task, err := e.describeManagedTask(ctx, entry)
	if err != nil {
		return err
	}
	return task.reserve(ctx, e.home, current)
}
