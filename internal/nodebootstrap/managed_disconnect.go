package nodebootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/storage"
	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	nodejoin "github.com/vrooli/vrooli/packages/node-join"
)

// DisconnectPlan covers just the installed connection's scheduled task.
// It cannot revoke a controller grant or delete the account's pairing.
type DisconnectPlan struct {
	SchemaVersion int    `json:"schema_version"`
	Task          string `json:"task"`
	Account       string `json:"account,omitempty"`
	NodeID        string `json:"node_id,omitempty"`
	Controller    string `json:"controller,omitempty"`
	Manifest      string `json:"manifest_sha256"`
	Agent         string `json:"agent_sha256"`
	Definition    string `json:"definition_sha256,omitempty"`
	Recorded      bool   `json:"recorded"`
	Registered    bool   `json:"registered"`
	Enabled       bool   `json:"enabled"`
	Running       bool   `json:"running"`
	LocalFile     bool   `json:"local_definition"`
	Effect        string `json:"effect"`
	Review        string `json:"review_sha256,omitempty"`
}

type DisconnectResult struct {
	Plan         DisconnectPlan `json:"plan"`
	Applied      bool           `json:"applied"`
	Disconnected bool           `json:"task_absent"`
}

// DisconnectManaged previews unless an exact review digest was provided by
// a local person. Activation, enrollment and confirmed disconnect all use the
// same per-account runtime lock. No network or controller command is needed.
func DisconnectManaged(ctx context.Context, rt Runtime, approval string) (DisconnectResult, error) {
	rt = rt.withDefaults()
	identity, selected, err := releaseinstall.VerifiedRuntime(ctx, rt.Home)
	if err != nil || !selected || identity.Runtime == nil || !strings.EqualFold(rt.ExePath, identity.BinaryPath) {
		return DisconnectResult{}, errors.Join(errors.New("use the installed Windows connection to review its task"), err)
	}
	if approval != "" {
		unlock, err := releaseinstall.HoldRuntime(ctx, rt.Home, identity.Runtime.ManifestSHA256)
		if err != nil {
			return DisconnectResult{}, err
		}
		defer unlock()
	}
	task, plan, err := loadManagedRegistration(ctx, rt, identity)
	if err != nil {
		return DisconnectResult{}, err
	}
	if !plan.Recorded {
		live, err := platform.ObserveWindowsTask(task.entry.ServiceName, "")
		if err != nil {
			return DisconnectResult{}, fmt.Errorf("Windows could not inspect the scheduled task: %w", err)
		}
		_, statErr := os.Lstat(task.entry.Path)
		if live.Registered || !os.IsNotExist(statErr) {
			return DisconnectResult{}, errors.New("this account has no matching registration for the existing Bridge task or definition")
		}
		plan.Effect = "There is no installed Bridge task for this connection."
		return DisconnectResult{Plan: plan, Disconnected: true}, nil
	}
	return task.disconnect(ctx, rt.Home, identity.Runtime.Binding, plan, approval)
}

// Health, enrollment and task removal must identify the same account,
// signed binary and exact command. An agent name or path alone is not proof.
func loadManagedRegistration(ctx context.Context, rt Runtime, identity releaseinstall.RuntimeIdentity) (managedTask, DisconnectPlan, error) {
	if identity.Runtime == nil || identity.AgentSHA256 == "" {
		return managedTask{}, DisconnectPlan{}, errors.New("the installed Windows connection has not been verified")
	}
	dir := nodestate.DefaultStateDir(rt.GOOS, rt.Home, rt.getenv)
	e := New(Options{StateDir: dir, Limit: nodestate.LevelLook}, rt)
	entry, err := e.managedServiceEntry()
	if err != nil {
		return managedTask{}, DisconnectPlan{}, err
	}
	record, err := cliinstall.LoadInstallRecord(rt.Home)
	if err != nil {
		return managedTask{}, DisconnectPlan{}, err
	}
	recorded, err := record.AgentServiceRecorded(entry)
	if err != nil {
		return managedTask{}, DisconnectPlan{}, err
	}
	plan := DisconnectPlan{SchemaVersion: 1, Task: entry.ServiceName, Manifest: identity.Runtime.ManifestSHA256, Agent: identity.AgentSHA256, Recorded: recorded}
	if !recorded {
		return managedTask{entry: entry}, plan, nil
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return managedTask{}, DisconnectPlan{}, err
	}
	if err := storage.VerifyPrivateDirectory(dir, info); err != nil {
		return managedTask{}, DisconnectPlan{}, err
	}
	join, id, err := managedTaskOwner(dir)
	if err != nil {
		return managedTask{}, DisconnectPlan{}, err
	}
	e.nodeID = id
	e.opts.ControlPlaneURL, e.opts.ServiceUser = join.ControlPlaneURL, join.ServiceUser
	if err := e.selectRuntime(identity); err != nil {
		return managedTask{}, DisconnectPlan{}, err
	}
	plan.NodeID, plan.Controller, plan.Account = e.nodeID, join.ControlPlaneURL, join.ServiceUser
	task, err := e.describeManagedTask(ctx, entry)
	if err != nil {
		return managedTask{}, DisconnectPlan{}, err
	}
	return task, plan, nil
}

func verifyManagedRegistration(ctx context.Context, rt Runtime, identity releaseinstall.RuntimeIdentity, status NodeStatus) error {
	task, plan, err := loadManagedRegistration(ctx, rt, identity)
	if err != nil {
		return err
	}
	if !plan.Recorded {
		return errors.New("no Bridge task is recorded for this installation")
	}
	if !strings.EqualFold(status.StateDir, nodestate.DefaultStateDir(rt.GOOS, rt.Home, rt.getenv)) ||
		status.reportedNodeID != plan.NodeID || strings.TrimRight(status.ControlPlaneURL, "/") != plan.Controller {
		return errors.New("the agent has not reported the node and controller recorded for this task")
	}
	return task.verifyRunning()
}

func (task managedTask) verifyRunning() error {
	live, _, err := task.inspect()
	if err != nil {
		return err
	}
	if !live.Registered || !live.Enabled || !live.Running {
		return errors.New("the verified Bridge task must be registered, enabled and running")
	}
	return nil
}

// Task registration and removal must agree about the saved connection. A
// retry must not replace this information while a task still depends on it.
func managedTaskOwner(dir string) (JoinConfig, string, error) {
	join, found, err := LoadJoinConfig(dir)
	if err != nil || !found || join.ServiceUser == "" {
		return JoinConfig{}, "", errors.Join(errors.New("a saved connection is required to identify the Bridge task"), err)
	}
	address, err := nodejoin.NormalizeControlPlaneURL(join.ControlPlaneURL)
	if err != nil || address != join.ControlPlaneURL {
		return JoinConfig{}, "", errors.New("the saved controller address cannot identify the Bridge task")
	}
	id := readTrim(nodestate.NodeIDPath(dir))
	if id == "" || len(id) > 256 || strings.HasPrefix(id, "-") || strings.ContainsAny(id, " \n\t\r") {
		return JoinConfig{}, "", errors.New("the saved computer ID cannot identify the Bridge task")
	}
	return join, id, nil
}

type managedTask struct {
	entry     cliinstall.InstallEntry
	xml       string
	observe   func(string, string) (platform.WindowsTaskObservation, error)
	uninstall func(context.Context) error
}

func (e *Engine) managedServiceEntry() (cliinstall.InstallEntry, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return cliinstall.InstallEntry{}, err
	}
	path := nodestate.WindowsTaskDefinitionPath(cfg, nodestate.AgentServiceName)
	if e.goos != platformWindows || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return cliinstall.InstallEntry{}, errors.New("expected a Windows service definition for this account")
	}
	return cliinstall.InstallEntry{
		Kind: cliinstall.EntryService, Scope: cliinstall.ScopeAgent,
		Path: path, Prefix: filepath.Dir(path), ServiceName: nodestate.AgentServiceName,
		ServiceManager: e.defaultServiceManager(),
	}, nil
}

func (e *Engine) describeManagedTask(ctx context.Context, entry cliinstall.InstallEntry) (managedTask, error) {
	args := e.agentServiceArgs(ctx)
	// The managed digest must be the first configuration argument even
	// when the agent only renders its definition.
	rendered, err := e.runCapture(ctx, e.agentBin, append(args, "--print-service-unit"))
	if err != nil || rendered.ExitCode != 0 || strings.TrimSpace(rendered.Stdout) == "" {
		return managedTask{}, errors.Join(errors.New("the installed agent could not describe its Windows task"), err)
	}
	return managedTask{
		entry: entry, xml: strings.TrimSpace(rendered.Stdout), observe: platform.ObserveWindowsTask,
		uninstall: func(ctx context.Context) error {
			command := append([]string{"service", "uninstall"}, args...)
			result, err := e.runCapture(ctx, e.agentBin, append(command, "--json"))
			if err != nil || result.ExitCode != 0 {
				return errors.Join(errors.New("Windows did not confirm removal of the Bridge task. Check task permissions and review again"), err)
			}
			return nil
		},
	}, nil
}

// The retained file and the scheduler are separate witnesses. A file may
// remain after unregistering. A registration without its file is unverified.
func (task managedTask) inspect() (platform.WindowsTaskObservation, bool, error) {
	_, err := platform.MatchWindowsTaskDefinition(task.entry.Path, task.xml)
	if err != nil && !os.IsNotExist(err) {
		return platform.WindowsTaskObservation{}, false, errors.Join(errors.New("the saved task definition does not match this release"), err)
	}
	local := err == nil
	live, err := task.observe(task.entry.ServiceName, task.xml)
	if err != nil {
		return live, local, fmt.Errorf("Windows could not inspect the scheduled task: %w", err)
	}
	if live.Registered && (!live.DefinitionMatches || !local) {
		return live, local, errors.New("this installation could not verify the scheduled task and its account")
	}
	return live, local, nil
}

func (task managedTask) reserve(ctx context.Context, home string, current agentServiceResult) error {
	return cliinstall.ReserveAgentService(ctx, home, task.entry, func(recorded bool) error {
		live, local, err := task.inspect()
		if err != nil {
			return err
		}
		if (local || live.Registered) && !recorded {
			return errors.New("the existing Bridge task or its definition belongs to another installation")
		}
		if live.Registered && !live.Enabled {
			return errors.New("this task is disabled. Review node disconnect before joining again")
		}
		if local != current.Installed || live.Enabled != current.Enabled || live.Running != current.Running {
			return errors.New("the Bridge task changed during registration. Check its status and try again")
		}
		return nil
	})
}

func (task managedTask) review(plan DisconnectPlan, binding string) (DisconnectPlan, error) {
	live, local, err := task.inspect()
	if err != nil {
		return plan, err
	}
	plan.Registered, plan.Enabled, plan.Running = live.Registered, live.Enabled, live.Running
	plan.LocalFile = local
	plan.Definition = fmt.Sprintf("%x", sha256.Sum256([]byte(task.xml)))
	plan.Effect = "Stop and remove only the Bridge task and its local registration. Keep the installed programs, pairing and saved work. Revoke the computer separately on the controller."
	raw, err := json.Marshal([]any{"managed-task-removal-v1", binding, task.entry, plan})
	if err != nil {
		return plan, err
	}
	sum := sha256.Sum256(raw)
	plan.Review = hex.EncodeToString(sum[:])
	return plan, nil
}

func (task managedTask) disconnect(ctx context.Context, home, binding string, base DisconnectPlan, approval string) (DisconnectResult, error) {
	if !base.Recorded {
		return DisconnectResult{}, errors.New("this task has no ownership record")
	}
	plan, err := task.review(base, binding)
	if err != nil {
		return DisconnectResult{}, err
	}
	result := DisconnectResult{Plan: plan, Disconnected: !plan.Registered}
	if approval == "" {
		return result, nil
	}
	if approval != plan.Review {
		return result, errors.New("the connection or its task changed. Review the disconnect again")
	}
	err = cliinstall.RetireAgentService(ctx, home, task.entry, func() error {
		current, err := task.review(base, binding)
		if err != nil || current.Review != approval {
			return errors.Join(errors.New("the scheduled task changed before removal"), err)
		}
		if current.LocalFile {
			if err := task.uninstall(ctx); err != nil {
				return err
			}
		}
		live, local, err := task.inspect()
		if err != nil || live.Registered || local {
			return errors.Join(errors.New("removal is unconfirmed. Keep the current release and review again"), err)
		}
		return nil
	})
	if err == nil {
		result.Disconnected, result.Applied = true, true
	}
	return result, err
}
