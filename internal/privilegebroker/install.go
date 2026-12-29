package privilegebroker

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	platformgo "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/vrooli/internal/config"
)

const (
	DefaultSocketPath = "/run/vrooli/privilege-broker.sock"
	defaultAuditPath  = "/var/log/vrooli/privilege-broker.jsonl"
	serviceName       = "vrooli-privilege-broker.service"
	servicePath       = "/etc/systemd/system/" + serviceName
	installedBinary   = "/usr/local/lib/vrooli/vrooli-privilege-broker"
	// SetupRecoveryCommand is the supported in-flow privilege recovery command.
	SetupRecoveryCommand = "vrooli setup --sudo-mode=ask"
	// SetupBrokerRecoveryCommand is the focused broker install/upgrade command.
	SetupBrokerRecoveryCommand = "vrooli setup broker --sudo-mode=ask"
)

// SocketPath resolves the broker endpoint from the platform runtime directory.
// User-session platforms must not put a privileged control socket in a
// repository or home directory; Linux keeps /run as the system fallback.
func SocketPath() string {
	return platformgo.PrivilegeBrokerSocketPath()
}

type SetupStatus struct {
	Available           bool     `json:"available"`
	Supported           bool     `json:"supported"`
	SocketPath          string   `json:"socket_path"`
	Reason              string   `json:"reason,omitempty"`
	Recovery            string   `json:"recovery,omitempty"`
	Capabilities        []string `json:"capabilities,omitempty"`
	UpgradeRequired     bool     `json:"upgrade_required,omitempty"`
	MissingCapabilities []string `json:"missing_capabilities,omitempty"`
}

// SetupPrivilegeSession is the main setup flow's persistent authorization
// boundary. It is intentionally narrower than the broker's general API.
type SetupPrivilegeSession interface {
	InstallPrivilegeBroker(context.Context, string) (SetupStatus, error)
}

type Installer struct {
	Executable   string
	RepoRoot     string
	Run          func(context.Context, string, ...string) ([]byte, error)
	Copy         func(string, string) error
	SetupSession SetupPrivilegeSession
	effectiveUID func() int
}

// InstallForSetup honors the project setup consent boundary. The parent stays
// in the owner's session; only the typed setup worker elevates.
func (i Installer) InstallForSetup(ctx context.Context, mode string, _, _ io.Writer) (SetupStatus, error) {
	identity := i.effectiveUID
	if identity == nil {
		identity = os.Geteuid
	}
	if runtime.GOOS != "linux" || identity() == 0 {
		return i.Install(ctx)
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" || mode == "skip" {
		return Inspect(), nil
	}
	if mode != "ask" {
		_, _, err := hostreqkit.WithSudo(mode, i.Executable, nil)
		if err == nil {
			return SetupStatus{}, fmt.Errorf("broker installation requires setup elevation consent")
		}
		return SetupStatus{}, err
	}
	if i.SetupSession == nil {
		return SetupStatus{}, fmt.Errorf("broker installation requires a setup privilege session")
	}
	return i.SetupSession.InstallPrivilegeBroker(ctx, i.RepoRoot)
}

func DefaultInstaller(executable string) Installer {
	return Installer{Executable: executable, Run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return shell.NewCommandContext(ctx, name, args...).CombinedOutput()
	}, Copy: copyRootOwned}
}

func DefaultInstallerForRepo(executable, repoRoot string) Installer {
	installer := DefaultInstaller(executable)
	installer.RepoRoot = repoRoot
	return installer
}

func (i Installer) Install(ctx context.Context) (SetupStatus, error) {
	if runtime.GOOS != string(hostreqspec.PlatformLinux) {
		return SetupStatus{Supported: false, SocketPath: SocketPath(), Reason: "privilege broker is currently supported only on Linux with systemd", Recovery: fmt.Sprintf("Use a supported Linux host, then re-run `%s`.", SetupRecoveryCommand)}, nil
	}
	if os.Geteuid() != 0 {
		return SetupStatus{Supported: true, SocketPath: SocketPath(), Reason: "setup was not elevated", Recovery: fmt.Sprintf("Re-run `%s` to install the privilege broker.", SetupRecoveryCommand)}, nil
	}
	uid, gid, err := invokingIdentity()
	if err != nil {
		return SetupStatus{Supported: true, SocketPath: SocketPath(), Reason: err.Error(), Recovery: fmt.Sprintf("Re-run `%s` from the owner account that will run Vrooli.", SetupRecoveryCommand)}, nil
	}
	runtimeRoot, err := installedRuntimeHomeRoot(i.RepoRoot, uint32(uid))
	if err != nil {
		return SetupStatus{}, fmt.Errorf("resolve broker runtime-home root: %w", err)
	}
	if err := installLocalAdmissionPolicy(ctx, i.RepoRoot, uint32(uid)); err != nil {
		return SetupStatus{}, fmt.Errorf("install local-service admission policy: %w", err)
	}
	if strings.TrimSpace(i.Executable) == "" {
		return SetupStatus{}, fmt.Errorf("resolve broker executable: empty path")
	}
	if i.Copy == nil {
		i.Copy = copyRootOwned
	}
	if err := i.Copy(i.Executable, installedBinary); err != nil {
		return SetupStatus{}, fmt.Errorf("install broker executable: %w", err)
	}
	if err := os.WriteFile(servicePath, []byte(systemdUnitWithRuntimeHome(installedBinary, uid, gid, runtimeRoot)), tuning.PermFile); err != nil {
		return SetupStatus{}, fmt.Errorf("write broker systemd unit: %w", err)
	}
	if err := os.Chown(servicePath, 0, 0); err != nil {
		return SetupStatus{}, fmt.Errorf("own broker unit: %w", err)
	}
	if i.Run == nil {
		i.Run = DefaultInstaller(i.Executable).Run
	}
	for _, args := range brokerServiceCommands() {
		if out, err := i.Run(ctx, "systemctl", args...); err != nil {
			return SetupStatus{}, fmt.Errorf("systemctl %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
		}
	}
	return SetupStatus{Available: true, Supported: true, SocketPath: SocketPath(), Capabilities: capabilities()}, nil
}

// brokerServiceCommands deliberately restarts the broker after an install or
// upgrade. `systemctl enable --now` only starts an inactive service; it leaves
// an already-running process on its old binary and old unit sandbox settings.
func brokerServiceCommands() [][]string {
	return [][]string{{"daemon-reload"}, {"enable", serviceName}, {"restart", serviceName}, {"is-active", "--quiet", serviceName}}
}

func Inspect() SetupStatus {
	if runtime.GOOS != string(hostreqspec.PlatformLinux) {
		return SetupStatus{Supported: false, SocketPath: SocketPath(), Reason: "privilege broker is currently supported only on Linux with systemd"}
	}
	socket := SocketPath()
	client := NewClient()
	client.Timeout = tuning.PrivilegeBrokerUnlockTimeout()
	result, err := client.Do(context.Background(), Request{Version: ProtocolVersion, RequestID: "setup-inspect", Action: ActionCapabilitiesInspect})
	if err != nil {
		return SetupStatus{Supported: true, SocketPath: socket, Reason: "broker socket is unavailable", Recovery: fmt.Sprintf("Re-run `%s` to install or repair the privilege broker.", SetupRecoveryCommand)}
	}
	if result.Status != "completed" || len(result.Capabilities) == 0 {
		return SetupStatus{Supported: true, SocketPath: socket, Reason: "broker capability registry is unavailable or outdated", Recovery: fmt.Sprintf("Re-run `%s` to upgrade the privilege broker.", SetupRecoveryCommand)}
	}
	return answered(result, socket)
}

// answered is what a helper that answers is good for.
func answered(result Result, socket string) SetupStatus {
	status := SetupStatus{Available: true, Supported: true, SocketPath: socket, Capabilities: result.Capabilities}
	status.MissingCapabilities = missingCapabilities(result.Capabilities)
	status.UpgradeRequired = len(status.MissingCapabilities) > 0
	if status.UpgradeRequired {
		status.Reason = "installed broker is missing current control-plane capabilities: " + strings.Join(status.MissingCapabilities, ", ")
	}
	if result.AppRecord != scenarioruntime.SchemaVersion {
		status.UpgradeRequired = true
		status.Reason = "Vrooli's administrator helper is from another version, so it can't see which apps run"
	}
	if status.UpgradeRequired {
		status.Recovery = fmt.Sprintf("Run `%s` to upgrade the setup-managed broker.", SetupBrokerRecoveryCommand)
	}
	return status
}

func missingCapabilities(actual []string) []string {
	available := make(map[string]bool, len(actual))
	for _, action := range actual {
		available[action] = true
	}
	var missing []string
	for _, action := range capabilities() {
		if !available[action] {
			missing = append(missing, action)
		}
	}
	return missing
}

func systemdUnit(executable string, uid, gid int) string {
	return systemdUnitWithRuntimeHome(executable, uid, gid, "")
}

func systemdUnitWithRuntimeHome(executable string, uid, gid int, runtimeRoot string) string {
	runtimeArg := ""
	if strings.TrimSpace(runtimeRoot) != "" {
		runtimeArg = " --runtime-home-root " + strconv.Quote(filepath.Clean(runtimeRoot))
	}
	return fmt.Sprintf(`[Unit]
Description=Vrooli setup-managed privilege broker
After=network.target user@%d.service

[Service]
Type=simple
User=root
Environment=LC_ALL=C TMPDIR=/run/vrooli
# Provision UFW's one writable lock in the host namespace before mounting the
# broker sandbox. /run is fresh after reboot, so this belongs to unit startup.
ExecStartPre=+/usr/bin/touch -- /run/ufw.lock
ExecStart=%s __privilege-broker serve --socket %s --allowed-uid %d --socket-gid %d --audit-path %s%s
Restart=on-failure
RestartSec=2s
RuntimeDirectory=vrooli
RuntimeDirectoryMode=755
LogsDirectory=vrooli
LogsDirectoryMode=750
StateDirectory=vrooli/host-reboot
StateDirectoryMode=700
NoNewPrivileges=true
# Temporary activity must be observed against the host namespace. Give it
# read-only visibility rather than a private, empty temporary filesystem.
# UFW persists rules through Python temporary files. TMPDIR points to the
# existing managed writable runtime directory; host temporary roots stay read-only.
PrivateTmp=false
ReadOnlyPaths=/tmp /var/tmp
ProtectHome=false
ProtectSystem=strict
# UFW opens the precreated lock for write even during a read-only status
# request. Keep the exception scoped to the file and managed rule storage.
# Both are optional: a server may have no UFW, and where it was never used the
# lock doesn't exist yet when systemd prepares ExecStartPre.
ReadWritePaths=/run/vrooli -/run/ufw.lock -/etc/ufw /var/log/vrooli /var/lib/vrooli/local-service-admission

[Install]
WantedBy=multi-user.target
`, uid, strconv.Quote(executable), SocketPath(), uid, gid, defaultAuditPath, runtimeArg)
}

func invokingIdentity() (int, int, error) {
	uidText := strings.TrimSpace(os.Getenv("SUDO_UID"))
	if uidText == "" {
		if os.Geteuid() == 0 {
			return 0, 0, nil
		}
		return 0, 0, fmt.Errorf("elevated setup needs SUDO_UID to identify the authorized broker caller")
	}
	uid, err := strconv.Atoi(uidText)
	if err != nil || uid < 1 {
		return 0, 0, fmt.Errorf("invalid SUDO_UID")
	}
	u, err := user.LookupId(uidText)
	if err != nil {
		return 0, 0, fmt.Errorf("lookup invoking user: %w", err)
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return 0, 0, fmt.Errorf("parse invoking user gid: %w", err)
	}
	return uid, gid, nil
}

func copyRootOwned(source, destination string) error {
	return copyAtomically(source, destination, os.Chown)
}

// copyAtomically replaces destination with a fully-written sibling inode. A
// running systemd service may still execute the old inode, while future starts
// resolve destination to the new binary; opening destination with O_TRUNC would
// instead fail with ETXTBSY and leave setup unable to repair the broker.
func copyAtomically(source, destination string, chown func(string, int, int) error) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	if err := config.WriteOwnedFileAtomic(destination, data, tuning.PermDir); err != nil {
		return err
	}
	return chown(destination, 0, 0)
}
