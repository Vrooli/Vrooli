package channel

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/platform-go/desktopowner"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	desktopconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop/desktopv1connect"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	presencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence"
	presenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence/presence_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
	bridgeexec "vrooli-bridge/agent/internal/exec"
	"vrooli-bridge/agent/internal/maclogin"
	"vrooli-bridge/agent/internal/nodecred"
)

const maxCompanionVersionBytes = 256

type CompanionLifecycleAdapter interface {
	HandleCompanionCommand(context.Context, *companionv1.CompanionCommand) (*companionv1.CompanionResponse, error)
}

type CompanionLifecycleReporter interface {
	ReportCompanionResponse(context.Context, *companionv1.CompanionResponse) error
}

type presenceCompanionReporter struct {
	rpc    presenceconnect.PresenceServiceClient
	cred   *nodecred.Credential
	nodeID string
	now    func() time.Time
}

func (r presenceCompanionReporter) ReportCompanionResponse(ctx context.Context, response *companionv1.CompanionResponse) error {
	req := connect.NewRequest(&presencev1.ReportCompanionResponseRequest{Response: response})
	if r.cred != nil {
		now := time.Now
		if r.now != nil {
			now = r.now
		}
		for k, v := range r.cred.Headers(r.nodeID, now().UTC()) {
			req.Header().Set(k, v)
		}
	}
	_, err := r.rpc.ReportCompanionResponse(ctx, req)
	return err
}

const (
	companionLabel       = "com.vrooli.device-control.desktop"
	companionArtifactRel = ".vrooli/bin/device-control-companion"
	companionConfigRel   = "Library/Application Support/Vrooli/desktop.json"
)

// localCompanionLifecycleAdapter owns the user-scoped lifecycle after a
// signed artifact placement. It never downloads bytes, accepts shell text, or
// installs a root daemon; Bridge's ArtifactDelivery frame must place the
// executable first.
type localCompanionLifecycleAdapter struct {
	homeDir string
	runner  bridgeexec.CommandRunner
	desktop localDeviceControlInteractiveAdapter
	window  *companionWindow
}

func (a localCompanionLifecycleAdapter) HandleCompanionCommand(ctx context.Context, command *companionv1.CompanionCommand) (*companionv1.CompanionResponse, error) {
	if !validCompanionCommand(command) {
		return nil, errors.New("invalid companion command")
	}
	response := &companionv1.CompanionResponse{OperationId: command.GetOperationId(), NodeId: command.GetNodeId(), Version: command.GetVersion(), ObservedAt: timestamppb.Now()}
	if runtime.GOOS == "linux" {
		return a.handleLinuxCompanion(ctx, command, response), nil
	}
	if runtime.GOOS != "darwin" && a.window == nil {
		response.State = companionv1.CompanionState_COMPANION_STATE_FAILED
		response.ReasonCode = "unsupported_platform"
		response.Recovery = "select_a_supported_desktop_session"
		return response, nil
	}
	home, err := a.resolveHome()
	if err != nil {
		response.State, response.ReasonCode, response.Recovery = companionv1.CompanionState_COMPANION_STATE_FAILED, "user_home_unavailable", "repair_user_session"
		return response, nil
	}
	paths := newCompanionPaths(home)
	if a.window != nil {
		return a.handleCompanionWindow(ctx, command, response, paths.artifact), nil
	}
	switch command.GetKind() {
	case companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT:
		return a.inspect(ctx, response, paths), nil
	case companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSTALL,
		companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_UPGRADE:
		return a.install(ctx, response, paths, command.GetDisplayId()), nil
	case companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REVOKE:
		return a.revoke(ctx, response, paths, false), nil
	case companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REMOVE:
		return a.revoke(ctx, response, paths, true), nil
	}
	return response, nil
}

type companionPathSet struct {
	home, artifact, config, plist string
}

func newCompanionPaths(home string) companionPathSet {
	artifact := filepath.Join(home, companionArtifactRel)
	if runtime.GOOS == "windows" {
		artifact += ".exe"
	}
	return companionPathSet{
		home: home, artifact: artifact,
		config: filepath.Join(home, companionConfigRel),
		plist:  filepath.Join(home, "Library", "LaunchAgents", companionLabel+".plist"),
	}
}

func (a localCompanionLifecycleAdapter) resolveHome() (string, error) {
	if home := strings.TrimSpace(a.homeDir); home != "" {
		return companionHome(home)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return companionHome(home)
}

func companionHome(home string) (string, error) {
	if !filepath.IsAbs(home) || filepath.Clean(home) == string(os.PathSeparator) {
		return "", errors.New("desktop companion requires an absolute user home")
	}
	return filepath.Clean(home), nil
}

func (a localCompanionLifecycleAdapter) inspect(ctx context.Context, response *companionv1.CompanionResponse, paths companionPathSet) *companionv1.CompanionResponse {
	info, err := os.Lstat(paths.artifact)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&0o100 == 0 || info.Mode().Perm()&0022 != 0 {
		response.State, response.ReasonCode, response.Recovery = companionv1.CompanionState_COMPANION_STATE_ABSENT, "artifact_not_installed", "deliver_verified_companion_artifact"
		return response
	}
	if _, err := os.Stat(paths.plist); err != nil {
		response.State, response.ReasonCode, response.Recovery = companionv1.CompanionState_COMPANION_STATE_DEGRADED, "launch_agent_missing", "install_user_launch_agent"
		return response
	}
	if code, runErr := a.run(ctx, []string{"launchctl", "print", launchDomain() + "/" + companionLabel}); runErr != nil || code != 0 {
		if a.waitingForLogin(ctx, response) {
			return response
		}
		response.State, response.ReasonCode, response.Recovery = companionv1.CompanionState_COMPANION_STATE_DEGRADED, "launch_agent_not_running", "restart_user_launch_agent"
		return response
	}
	response.UserLaunchAgent = true
	return a.probe(ctx, response, "", "inspect_user_launch_agent", false)
}

func (a localCompanionLifecycleAdapter) install(ctx context.Context, response *companionv1.CompanionResponse, paths companionPathSet, displayID string) *companionv1.CompanionResponse {
	info, err := os.Lstat(paths.artifact)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&0o100 == 0 || info.Mode().Perm()&0022 != 0 {
		response.State, response.ReasonCode, response.Recovery = companionv1.CompanionState_COMPANION_STATE_FAILED, "artifact_not_installed", "deliver_verified_companion_artifact"
		return response
	}
	if err := os.MkdirAll(filepath.Dir(paths.config), 0o700); err != nil {
		return companionFailure(response, "config_directory_failed", "repair_user_session")
	}
	config, _ := json.Marshal(struct {
		DisplayID string `json:"display_id,omitempty"`
	}{DisplayID: strings.TrimSpace(displayID)})
	if err := atomicWrite(paths.config, config, 0o600); err != nil {
		return companionFailure(response, "config_write_failed", "repair_user_session")
	}
	if err := os.MkdirAll(filepath.Dir(paths.plist), 0o700); err != nil {
		return companionFailure(response, "launch_agent_directory_failed", "repair_user_session")
	}
	plist := renderLaunchAgent(paths.artifact, paths.config)
	if err := atomicWrite(paths.plist, []byte(plist), 0o600); err != nil {
		return companionFailure(response, "launch_agent_write_failed", "repair_user_session")
	}
	// launchd can accept bootout before it releases the service label.
	// Synchronize on removal so an upgrade only asks to bootstrap once.
	target := launchDomain() + "/" + companionLabel
	if code, err := a.run(ctx, []string{"launchctl", "bootout", target}); err == nil && code == 0 {
		if !a.waitForRemoval(ctx, target) {
			return companionFailure(response, "launch_agent_still_stopping", "retry_after_shutdown")
		}
	}
	if code, err := a.run(ctx, []string{"launchctl", "bootstrap", launchDomain(), paths.plist}); err != nil || code != 0 {
		if a.waitingForLogin(ctx, response) {
			return response
		}
		return companionFailure(response, "launch_agent_bootstrap_failed", "approve_user_session_permissions")
	}
	response.UserLaunchAgent = true
	return a.probe(ctx, response, displayID, "inspect_user_launch_agent", true)
}

func (a localCompanionLifecycleAdapter) waitForRemoval(ctx context.Context, target string) bool {
	wait, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	for {
		code, _ := a.run(wait, []string{"launchctl", "print", target})
		if code != 0 {
			return code > 0 && wait.Err() == nil
		}
		select {
		case <-wait.Done():
			return false
		case <-time.After(75 * time.Millisecond):
		}
	}
}

// An SSH-connected Mac can be paired without a graphical login. A stored
// user LaunchAgent then activates on login. Never start it as a daemon.
func (a localCompanionLifecycleAdapter) waitingForLogin(ctx context.Context, r *companionv1.CompanionResponse) bool {
	status, _ := a.run(ctx, []string{"launchctl", "print", launchDomain()})
	if status <= 0 || ctx.Err() != nil {
		return false
	}
	r.State = companionv1.CompanionState_COMPANION_STATE_DEGRADED
	r.ReasonCode, r.Recovery = "no_aqua_session", "sign_in_to_the_paired_mac_account"
	return true
}

func (a localCompanionLifecycleAdapter) revoke(ctx context.Context, response *companionv1.CompanionResponse, paths companionPathSet, remove bool) *companionv1.CompanionResponse {
	code, runErr := a.run(ctx, []string{"launchctl", "bootout", launchDomain() + "/" + companionLabel})
	if runErr != nil || code != 0 {
		// Stop must also cancel a pending LaunchAgent before the next login.
		// Removing the binary still requires positive evidence of a stop.
		if _, err := os.Lstat(paths.plist); remove && !errors.Is(err, os.ErrNotExist) {
			return companionFailure(response, "launch_agent_revoke_failed", "inspect_user_launch_agent")
		}
		// A missing service returns a positive launchctl exit status plus
		// *exec.ExitError. Failure to run launchctl itself returns -1.
		status, _ := a.run(ctx, []string{"launchctl", "print", launchDomain() + "/" + companionLabel})
		if status <= 0 || ctx.Err() != nil {
			return companionFailure(response, "launch_agent_revoke_failed", "inspect_user_launch_agent")
		}
	}
	// bootout alone would silently restore access on the next GUI login.
	if err := os.Remove(paths.plist); err != nil && !errors.Is(err, os.ErrNotExist) {
		return companionFailure(response, "launch_agent_revoke_failed", "inspect_user_launch_agent")
	}
	if remove {
		for _, path := range []string{paths.config, paths.artifact} {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return companionFailure(response, "companion_remove_failed", "remove_companion_artifact_manually")
			}
		}
		response.State = companionv1.CompanionState_COMPANION_STATE_REMOVED
	} else {
		response.State = companionv1.CompanionState_COMPANION_STATE_REVOKED
	}
	response.UserLaunchAgent = false
	return response
}

func (a localCompanionLifecycleAdapter) run(ctx context.Context, argv []string) (int, error) {
	if a.runner != nil {
		return a.runner.Run(ctx, argv, "", nil)
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) // #nosec G204 -- argv is a closed, internally constructed launchctl vocabulary.
	err := cmd.Run()
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), err
	}
	return -1, err
}

func launchDomain() string {
	return "gui/" + strconv.Itoa(os.Getuid())
}

func companionFailure(response *companionv1.CompanionResponse, reason, recovery string) *companionv1.CompanionResponse {
	response.State, response.ReasonCode, response.Recovery = companionv1.CompanionState_COMPANION_STATE_FAILED, reason, recovery
	return response
}

func atomicWrite(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".vrooli-companion-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

func renderLaunchAgent(program, config string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>Label</key><string>%s</string><key>ProgramArguments</key><array><string>%s</string><string>--config</string><string>%s</string></array><key>EnvironmentVariables</key><dict>
<key>PATH</key><string>/usr/bin:/bin:/usr/sbin:/sbin:/opt/homebrew/bin:/usr/local/bin</string>
</dict>
<key>RunAtLoad</key><true/><key>KeepAlive</key><true/></dict></plist>
`, xmlEscape(companionLabel), xmlEscape(program), xmlEscape(config))
}

func xmlEscape(value string) string {
	var escaped strings.Builder
	_ = xml.EscapeText(&escaped, []byte(value))
	return escaped.String()
}

func (c *Client) handleCompanionCommand(command *companionv1.CompanionCommand) {
	if !validCompanionCommand(command) || command.GetNodeId() != c.cfg.NodeID {
		return
	}
	response := &companionv1.CompanionResponse{OperationId: command.GetOperationId(), NodeId: c.cfg.NodeID, Version: command.GetVersion(), State: companionv1.CompanionState_COMPANION_STATE_FAILED, ReasonCode: "companion_unavailable", Recovery: "inspect_companion_health", ObservedAt: timestamppb.Now()}
	if c.cfg.PresenceOnly && !c.desktopOwnerOptedIn() && (command.GetKind() == companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSTALL || command.GetKind() == companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_UPGRADE) {
		response.ReasonCode = "desktop_opt_in_required"
		response.Recovery = "enable_desktop_companion_on_the_approved_agent"
	} else if c.companionAdapter != nil {
		out, err := c.companionAdapter.HandleCompanionCommand(c.baseCtxOrBackground(), command)
		if err != nil {
			response.ReasonCode = boundedDesktopError(err)
		} else if out != nil {
			response = out
			response.OperationId = command.GetOperationId()
			response.NodeId = c.cfg.NodeID
		}
	}
	if c.companionReporter != nil {
		if err := c.companionReporter.ReportCompanionResponse(c.baseCtxOrBackground(), response); err != nil {
			c.logger.Printf("channel: companion response report failed: %v", err)
		}
	}
}

func validCompanionCommand(command *companionv1.CompanionCommand) bool {
	if command == nil || strings.TrimSpace(command.GetOperationId()) == "" || strings.TrimSpace(command.GetNodeId()) == "" || len(command.GetVersion()) > maxCompanionVersionBytes {
		return false
	}
	switch command.GetKind() {
	case companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSTALL,
		companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT,
		companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_UPGRADE,
		companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REVOKE,
		companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REMOVE:
		return true
	default:
		return false
	}
}

// Service registration is distinct from a usable GUI. Probe only readiness
// and report the version and permission outcome from the actual companion.
func (a localCompanionLifecycleAdapter) probe(ctx context.Context, response *companionv1.CompanionResponse, displayID, recovery string, starting bool) *companionv1.CompanionResponse {
	probe, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	response.State = companionv1.CompanionState_COMPANION_STATE_DEGRADED
	response.ReasonCode, response.Recovery = "companion_probe_failed", recovery
	base, transport, err := a.desktop.endpoint(probe)
	if err != nil {
		return response
	}
	client := desktopconnect.NewDesktopSessionServiceClient(transport, base)
	for {
		ready, err := client.GetReadiness(probe, connect.NewRequest(&desktopv1.GetReadinessRequest{Surface: &commonv1.SurfaceRef{}, DisplayId: displayID}))
		if err == nil {
			if runtime.GOOS == "darwin" {
				refineMacReadiness(ready.Msg, desktopowner.CheckMacConsole)
			}
			response.ReasonCode, response.Recovery = ready.Msg.GetReasonCode(), ready.Msg.GetRecovery()
			response.Version = ready.Msg.GetCompanionVersion()
			if runtime.GOOS == "darwin" && response.ReasonCode == string(desktopowner.MacConsoleInactive) {
				account := maclogin.Inspect(probe)
				response.Recovery = account.Recovery
				if account.Restriction != 0 {
					response.ReasonCode = "mac_" + account.Restriction.String()
				}
			}
			if ready.Msg.GetState() == desktopv1.ReadinessState_READINESS_STATE_READY {
				response.State = companionv1.CompanionState_COMPANION_STATE_READY
			}
			return response
		}
		if !starting || connect.CodeOf(err) != connect.CodeUnavailable {
			return response
		}
		select {
		case <-probe.Done():
			return response
		case <-time.After(150 * time.Millisecond):
		}
	}
}
