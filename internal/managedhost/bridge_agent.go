package managedhost

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/platform-go/desktopowner"
	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	nodebundle "github.com/vrooli/vrooli/packages/node-bundle"
	nodejoin "github.com/vrooli/vrooli/packages/node-join"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

var (
	// ErrBridgeAgentManaged refuses desktop companion activation on the minimal
	// look-only managed connection.
	ErrBridgeAgentManaged = errors.New("the minimal look-only managed connection does not allow desktop companion activation")
	// ErrBridgeAgentMissing means no existing installed user-scoped Bridge agent
	// service can be reconciled. Activation never creates a new service.
	ErrBridgeAgentMissing = errors.New("no existing user-scoped Bridge agent service was found")
	// ErrBridgeAgentUnsupported means this host or account cannot reconcile the
	// existing Windows user-scoped service without widening access.
	ErrBridgeAgentUnsupported = errors.New("the Bridge agent service is supported only for the current account on Windows x64")
)

// BridgeAgentCommandResult is one argv-only agent command observation.
type BridgeAgentCommandResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// BridgeAgentRuntime carries the environment and test seam for the existing
// Windows user-scoped Bridge agent service. Run is fixed-argv only and never a
// shell or caller-supplied command surface.
type BridgeAgentRuntime struct {
	Home     string
	StateDir string
	GOOS     string
	GOARCH   string
	Run      func(context.Context, string, []string) (BridgeAgentCommandResult, error)
	User     func() string
	// VerifyRuntime and VerifyFullSetup are releaseinstall verification seams.
	// Production leaves them nil; tests inject signed-fixture facts.
	VerifyRuntime   func(context.Context, string) (releaseinstall.RuntimeIdentity, bool, error)
	VerifyFullSetup func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error)
}

// BridgeAgentObservation is the typed state of the existing user-scoped Bridge
// agent service and its desktop companion opt-in.
type BridgeAgentObservation struct {
	ServiceName string
	Installed   bool
	Configured  bool
	Enabled     bool
	Running     bool
	OptedIn     bool
	UserScoped  bool
	Detail      string
}

type agentServiceResult struct {
	Kind       string `json:"kind"`
	UnitName   string `json:"unit_name"`
	UnitPath   string `json:"unit_path"`
	Detail     string `json:"detail"`
	PID        int    `json:"pid"`
	Installed  bool   `json:"installed"`
	Configured bool   `json:"configured"`
	Enabled    bool   `json:"enabled"`
	Running    bool   `json:"running"`
	Removed    bool   `json:"removed"`
}

type bridgeJoinIntent struct {
	Version         int    `json:"version"`
	ControlPlaneURL string `json:"control_plane_url,omitempty"`
	WorkDir         string `json:"work_dir,omitempty"`
	ServiceUser     string `json:"service_user,omitempty"`
	Capabilities    string `json:"capabilities,omitempty"`
	SetupProfile    string `json:"setup_profile,omitempty"`
}

const joinIntentVersion = 1

func bridgeAgentResult(result BridgeAgentCommandResult) (agentServiceResult, bool) {
	raw := strings.TrimSpace(result.Stdout)
	if raw == "" {
		return agentServiceResult{}, false
	}
	var decoded agentServiceResult
	if json.Unmarshal([]byte(raw), &decoded) != nil {
		return agentServiceResult{}, false
	}
	return decoded, true
}

func defaultBridgeAgentRun(ctx context.Context, name string, args []string) (BridgeAgentCommandResult, error) {
	command := exec.CommandContext(ctx, name, args...) // #nosec G204 -- fixed argv assembled from the verified install and local join intent.
	command.Env = withoutDesktopOptIn(os.Environ())
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	result := BridgeAgentCommandResult{Stdout: stdout.String(), Stderr: stderr.String()}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
			return result, nil
		}
		return result, err
	}
	return result, nil
}

func withoutDesktopOptIn(environ []string) []string {
	prefix := strings.ToLower(desktopowner.OptInEnvironment + "=")
	clean := make([]string, 0, len(environ))
	for _, item := range environ {
		if !strings.HasPrefix(strings.ToLower(item), prefix) {
			clean = append(clean, item)
		}
	}
	return clean
}

func defaultBridgeAgentUser() string {
	if current, err := user.Current(); err == nil && strings.TrimSpace(current.Username) != "" {
		return current.Username
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		return filepath.Base(home)
	}
	return ""
}

func (r BridgeAgentRuntime) normalized() BridgeAgentRuntime {
	if r.GOOS == "" {
		r.GOOS = runtime.GOOS
	}
	if r.GOARCH == "" {
		r.GOARCH = runtime.GOARCH
	}
	if r.Run == nil {
		r.Run = defaultBridgeAgentRun
	}
	if r.User == nil {
		r.User = defaultBridgeAgentUser
	}
	if r.VerifyRuntime == nil {
		r.VerifyRuntime = releaseinstall.VerifiedRuntime
	}
	if r.VerifyFullSetup == nil {
		r.VerifyFullSetup = releaseinstall.VerifiedFullSetupRuntime
	}
	return r
}

func executableFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode()&0o100 != 0
}

func connectionPathEqual(goos, a, b string) bool {
	ca, cb := filepath.Clean(strings.TrimSpace(a)), filepath.Clean(strings.TrimSpace(b))
	if strings.EqualFold(strings.TrimSpace(goos), "windows") {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func connectionPathWithin(goos, path, parent string) bool {
	cleanPath, cleanParent := filepath.Clean(path), filepath.Clean(parent)
	if strings.EqualFold(strings.TrimSpace(goos), "windows") {
		cleanPath, cleanParent = strings.ToLower(cleanPath), strings.ToLower(cleanParent)
	}
	rel, err := filepath.Rel(cleanParent, cleanPath)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func verifyFileDigest(path, want string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("the verified installation executable is unavailable")
	}
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open the verified installation executable: %w", err)
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return fmt.Errorf("verify the installed executable: %w", err)
	}
	if got := hex.EncodeToString(hasher.Sum(nil)); got != want {
		return errors.New("the installed executable differs from the signed release")
	}
	return nil
}

type verifiedBridgeInstallation struct {
	cli, bridge, agent              string
	workDir, profile, managedDigest string
	agentDigest, bridgeDigest       string
}

func (i verifiedBridgeInstallation) verify() error {
	for _, path := range []string{i.cli, i.bridge, i.agent} {
		if strings.TrimSpace(path) == "" || !executableFile(path) {
			return errors.New("the verified installation does not contain its executable CLI, Bridge and agent")
		}
	}
	if !isApprovedDigest(i.agentDigest) {
		return errors.New("the verified installation has no signed agent digest")
	}
	if err := verifyFileDigest(i.agent, i.agentDigest); err != nil {
		return err
	}
	if i.bridgeDigest != "" {
		if !isApprovedDigest(i.bridgeDigest) {
			return errors.New("the verified installation has no signed Bridge digest")
		}
		if err := verifyFileDigest(i.bridge, i.bridgeDigest); err != nil {
			return err
		}
	}
	return nil
}

type bridgeConnectionState struct {
	runtime        BridgeAgentRuntime
	home, stateDir string
	nodeID, user   string
}

func prepareBridgeConnectionState(runtime BridgeAgentRuntime) (bridgeConnectionState, error) {
	runtime = runtime.normalized()
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return bridgeConnectionState{}, fmt.Errorf("%w: platform %s/%s", ErrBridgeAgentUnsupported, runtime.GOOS, runtime.GOARCH)
	}
	home := filepath.Clean(strings.TrimSpace(runtime.Home))
	if !filepath.IsAbs(home) {
		return bridgeConnectionState{}, fmt.Errorf("%w: the current account home is not available for its Bridge agent service", ErrBridgeAgentUnsupported)
	}
	stateDir := nodestate.DefaultStateDir(runtime.GOOS, home, os.Getenv)
	if runtime.StateDir != "" {
		provided := filepath.Clean(strings.TrimSpace(runtime.StateDir))
		if !filepath.IsAbs(provided) || !connectionPathEqual(runtime.GOOS, provided, stateDir) {
			return bridgeConnectionState{}, fmt.Errorf("%w: the account state directory is not the current account's agent state", ErrBridgeAgentUnsupported)
		}
	}
	runtime.Home, runtime.StateDir = home, stateDir
	info, err := os.Lstat(stateDir)
	if errors.Is(err, os.ErrNotExist) {
		return bridgeConnectionState{}, fmt.Errorf("%w: the current account has no Bridge state folder", ErrBridgeAgentMissing)
	}
	if err != nil {
		return bridgeConnectionState{}, fmt.Errorf("open the current account's Bridge state folder: %w", err)
	}
	if err := storage.VerifyPrivateDirectory(stateDir, info); err != nil {
		return bridgeConnectionState{}, fmt.Errorf("check the current account's Bridge state folder: %w", err)
	}
	nodeID := readTrim(nodestate.NodeIDPath(stateDir))
	if nodeID == "" || readTrim(nodestate.ControlPlaneKeyPath(stateDir)) == "" {
		return bridgeConnectionState{}, fmt.Errorf("%w: the current account has an incomplete paired Bridge identity", ErrBridgeAgentMissing)
	}
	if level, levelErr := nodestate.AllowedLevel(stateDir); levelErr != nil || level != nodestate.LevelLook {
		return bridgeConnectionState{}, fmt.Errorf("%w: the approved connection requires its existing explicit look-only limit", ErrBridgeAgentUnsupported)
	}
	user := runtime.User()
	if strings.TrimSpace(user) == "" {
		return bridgeConnectionState{}, fmt.Errorf("%w: the current account is not available for its Bridge agent service", ErrBridgeAgentUnsupported)
	}
	return bridgeConnectionState{runtime: runtime, home: home, stateDir: stateDir, nodeID: nodeID, user: user}, nil
}

func fullSetupInstallation(ctx context.Context, runtime BridgeAgentRuntime, home string) (verifiedBridgeInstallation, error) {
	identity, verified, err := runtime.VerifyFullSetup(ctx, home)
	if err != nil {
		return verifiedBridgeInstallation{}, fmt.Errorf("the signed full local setup proof could not be verified: %w", err)
	}
	if !verified {
		return verifiedBridgeInstallation{}, errors.New("no verified signed full local installation was found")
	}
	if identity.Target.OS != "windows" || identity.Target.Arch != "amd64" ||
		!isApprovedDigest(identity.AgentSHA256) || !isApprovedDigest(identity.BridgeSHA256) {
		return verifiedBridgeInstallation{}, errors.New("the verified full setup does not provide a signed Windows x64 Bridge")
	}
	profile := identity.Profile
	if profile == "" || profile == setupcontract.ProfileMinimal {
		return verifiedBridgeInstallation{}, errors.New("the verified full setup has no supported full local profile")
	}
	installDir := filepath.Clean(strings.TrimSpace(identity.InstallDir))
	sourceRoot := filepath.Clean(strings.TrimSpace(identity.SourceRoot))
	cli, bridge, agent := filepath.Clean(identity.BinaryPath), filepath.Clean(identity.BridgePath), filepath.Clean(identity.AgentPath)
	cliName, bridgeName, agentName := nodebundle.Paths(nodebundle.Target{OS: "windows", Arch: "amd64"}, false)
	if !filepath.IsAbs(installDir) || !filepath.IsAbs(sourceRoot) ||
		!connectionPathEqual("windows", filepath.Dir(cli), installDir) ||
		!connectionPathEqual("windows", filepath.Dir(bridge), installDir) ||
		!connectionPathEqual("windows", filepath.Dir(agent), installDir) ||
		!connectionPathEqual("windows", filepath.Base(cli), cliName) ||
		!connectionPathEqual("windows", filepath.Base(bridge), bridgeName) ||
		!connectionPathEqual("windows", filepath.Base(agent), agentName) {
		return verifiedBridgeInstallation{}, errors.New("the verified full setup paths are not the signed current-account installation")
	}
	installation := verifiedBridgeInstallation{
		cli: cli, bridge: bridge, agent: agent, workDir: sourceRoot, profile: profile,
		agentDigest: identity.AgentSHA256, bridgeDigest: identity.BridgeSHA256,
	}
	if err := installation.verify(); err != nil {
		return verifiedBridgeInstallation{}, err
	}
	return installation, nil
}

func verifySavedBridgeController(stateDir, nodeID, controllerURL string) error {
	raw, err := os.ReadFile(filepath.Join(stateDir, nodestate.FileName)) // #nosec G304 -- this account's Bridge state folder.
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the saved Bridge node status: %w", err)
	}
	var status struct {
		NodeID          string `json:"node_id"`
		ControlPlaneURL string `json:"control_plane_url"`
	}
	if err := json.Unmarshal(raw, &status); err != nil {
		return errors.New("the saved Bridge node status is unreadable")
	}
	if status.NodeID != "" && status.NodeID != nodeID {
		return errors.New("the saved Bridge node identity differs from this paired account")
	}
	if strings.TrimSpace(status.ControlPlaneURL) != "" {
		saved, err := nodejoin.NormalizeControlPlaneURL(status.ControlPlaneURL)
		if err != nil || saved != controllerURL {
			return errors.New("the saved Bridge controller differs from the intended paired controller")
		}
	}
	return nil
}

func readJoinIntent(stateDir string) (bridgeJoinIntent, bool, error) {
	path := filepath.Join(stateDir, "join-config.json")
	raw, err := os.ReadFile(path) // #nosec G304 -- this account's Bridge state folder.
	if errors.Is(err, os.ErrNotExist) {
		return bridgeJoinIntent{}, false, nil
	}
	if err != nil {
		return bridgeJoinIntent{}, false, err
	}
	var intent bridgeJoinIntent
	if err := json.Unmarshal(raw, &intent); err != nil {
		return bridgeJoinIntent{}, false, errors.New("the saved Bridge join intent is unreadable")
	}
	if intent.Version != joinIntentVersion {
		return bridgeJoinIntent{}, false, errors.New("the saved Bridge join intent has an unsupported version")
	}
	return intent, true, nil
}

func writeJoinIntent(stateDir, controlPlaneURL, serviceUser, workDir, profile string) error {
	existing, found, err := readJoinIntent(stateDir)
	if err != nil {
		return err
	}
	if found {
		if existing.ControlPlaneURL != controlPlaneURL || !strings.EqualFold(existing.ServiceUser, serviceUser) ||
			(existing.WorkDir != "" && !strings.EqualFold(filepath.Clean(existing.WorkDir), filepath.Clean(workDir))) ||
			(existing.SetupProfile != "" && existing.SetupProfile != profile) {
			return errors.New("the saved Bridge connection differs from this approved invitation")
		}
		return nil
	}
	record := bridgeJoinIntent{
		Version: joinIntentVersion, ControlPlaneURL: controlPlaneURL,
		ServiceUser: serviceUser, WorkDir: workDir, SetupProfile: profile,
	}
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	if err := config.WritePrivateFileDurable(filepath.Join(stateDir, "join-config.json"), append(raw, '\n'), 0o600, config.PrivatePathPolicy{}); err != nil {
		return fmt.Errorf("save the current account's Bridge join intent: %w", err)
	}
	return nil
}

func bridgeAgentArgs(runtime BridgeAgentRuntime, intent bridgeJoinIntent, nodeID, cli string, desktop bool) []string {
	args := []string{
		"--control-plane-url", strings.TrimSpace(intent.ControlPlaneURL),
		"--node-id", nodeID,
		"--state-dir", runtime.StateDir,
	}
	// The paired agent reads the approved controller key from its node state.
	if runtime.GOOS == "windows" && strings.TrimSpace(nodeID) != "" && nodejoin.PrivateLANTLSEndpoint(intent.ControlPlaneURL) {
		args = append(args, "--lan-tls")
	}
	if strings.TrimSpace(intent.WorkDir) != "" {
		args = append(args, "--work-dir", intent.WorkDir)
	}
	if strings.TrimSpace(intent.ServiceUser) != "" {
		args = append(args, "--service-user", intent.ServiceUser)
	}
	if cli != "" {
		args = append(args, "--vrooli-bin", cli)
	}
	if strings.TrimSpace(intent.Capabilities) != "" {
		args = append(args, "--capabilities", intent.Capabilities)
	}
	if desktop {
		args = append(args, "--desktop-companion")
	}
	return args
}

func runAgentService(ctx context.Context, runtime BridgeAgentRuntime, agent string, args []string) (agentServiceResult, error) {
	result, err := runtime.Run(ctx, agent, append(append([]string{"service"}, args...), "--json"))
	if err != nil {
		return agentServiceResult{}, fmt.Errorf("run the existing Bridge agent service: %w", err)
	}
	if parsed, ok := bridgeAgentResult(result); ok {
		return parsed, nil
	}
	if result.ExitCode == 0 {
		return agentServiceResult{}, errors.New("the existing Bridge agent service returned no usable status")
	}
	return agentServiceResult{}, fmt.Errorf("the existing Bridge agent service command failed (exit %d)", result.ExitCode)
}

type bridgeAgentConnection struct {
	runtime  BridgeAgentRuntime
	intent   bridgeJoinIntent
	nodeID   string
	stateDir string
	install  verifiedBridgeInstallation
}

func (c bridgeAgentConnection) serviceArgs(desktop bool) []string {
	return bridgeAgentArgs(c.runtime, c.intent, c.nodeID, c.install.cli, desktop)
}

func (c bridgeAgentConnection) run(ctx context.Context, verb string, desktop bool) (agentServiceResult, error) {
	if !strings.EqualFold(strings.TrimSpace(c.intent.ServiceUser), c.runtime.User()) {
		return agentServiceResult{}, fmt.Errorf("%w: the saved Bridge service belongs to another account", ErrBridgeAgentUnsupported)
	}
	if level, err := nodestate.AllowedLevel(c.stateDir); err != nil || level != nodestate.LevelLook {
		return agentServiceResult{}, fmt.Errorf("%w: the approved connection requires its existing explicit look-only limit", ErrBridgeAgentUnsupported)
	}
	if err := c.install.verify(); err != nil {
		return agentServiceResult{}, err
	}
	return runAgentService(ctx, c.runtime, c.install.agent, append([]string{verb}, c.serviceArgs(desktop)...))
}

func bridgeAgentEngine(ctx context.Context, runtime BridgeAgentRuntime) (bridgeAgentConnection, error) {
	runtime = runtime.normalized()
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return bridgeAgentConnection{}, fmt.Errorf("%w: platform %s/%s", ErrBridgeAgentUnsupported, runtime.GOOS, runtime.GOARCH)
	}
	home := filepath.Clean(strings.TrimSpace(runtime.Home))
	if !filepath.IsAbs(home) {
		return bridgeAgentConnection{}, fmt.Errorf("%w: the current account home is not available for its Bridge agent service", ErrBridgeAgentUnsupported)
	}
	receipt, found, err := releaseinstall.ReadReceipt(home)
	if err != nil {
		return bridgeAgentConnection{}, err
	}
	if found && receipt.Runtime != nil {
		return bridgeAgentConnection{}, ErrBridgeAgentManaged
	}
	state, err := prepareBridgeConnectionState(runtime)
	if err != nil {
		return bridgeAgentConnection{}, err
	}
	intent, found, err := readJoinIntent(state.stateDir)
	if err != nil {
		return bridgeAgentConnection{}, err
	}
	if !found || strings.TrimSpace(intent.ControlPlaneURL) == "" || strings.TrimSpace(intent.ServiceUser) == "" {
		return bridgeAgentConnection{}, fmt.Errorf("%w: no saved current-account join supports an existing Bridge agent service", ErrBridgeAgentMissing)
	}
	if !strings.EqualFold(strings.TrimSpace(intent.ServiceUser), state.user) {
		return bridgeAgentConnection{}, fmt.Errorf("%w: the saved service belongs to another account", ErrBridgeAgentUnsupported)
	}
	address, err := nodejoin.NormalizeControlPlaneURL(intent.ControlPlaneURL)
	if err != nil {
		return bridgeAgentConnection{}, errors.New("the saved Bridge controller address is not valid")
	}
	install, err := fullSetupInstallation(ctx, state.runtime, state.home)
	if err != nil {
		return bridgeAgentConnection{}, fmt.Errorf("the verified full setup proof is unavailable, so the Bridge agent service cannot be reconciled safely: %w", err)
	}
	if strings.TrimSpace(intent.WorkDir) == "" || !connectionPathEqual("windows", intent.WorkDir, install.workDir) {
		return bridgeAgentConnection{}, errors.New("the saved Bridge join work directory differs from the verified full setup")
	}
	if strings.TrimSpace(intent.SetupProfile) != install.profile {
		return bridgeAgentConnection{}, errors.New("the saved Bridge join profile differs from the verified full setup")
	}
	if strings.TrimSpace(intent.Capabilities) != "" {
		return bridgeAgentConnection{}, errors.New("the saved Bridge join requests capabilities outside this inventory-only connection")
	}
	if err := verifySavedBridgeController(state.stateDir, state.nodeID, address); err != nil {
		return bridgeAgentConnection{}, err
	}
	effective := bridgeJoinIntent{
		Version: joinIntentVersion, ControlPlaneURL: address, WorkDir: install.workDir,
		ServiceUser: state.user, SetupProfile: install.profile,
	}
	return bridgeAgentConnection{
		runtime: state.runtime, intent: effective, nodeID: state.nodeID,
		stateDir: state.stateDir, install: install,
	}, nil
}

func readTrim(path string) string {
	raw, err := os.ReadFile(path) // #nosec G304 -- the agent's own account state folder.
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// InspectBridgeAgentCompanion reads the existing user-scoped agent service
// without changing it. It never starts the companion, opens a prompt, or grants
// access. Every command runs only the verified signed agent with the saved
// approved connection invocation.
func InspectBridgeAgentCompanion(ctx context.Context, runtime BridgeAgentRuntime) (BridgeAgentObservation, error) {
	conn, err := bridgeAgentEngine(ctx, runtime)
	if err != nil {
		return BridgeAgentObservation{}, err
	}
	return inspectBridgeAgentConnection(ctx, conn)
}

func inspectBridgeAgentConnection(ctx context.Context, conn bridgeAgentConnection) (BridgeAgentObservation, error) {
	withResult, err := conn.run(ctx, "status", true)
	if err != nil {
		return BridgeAgentObservation{}, err
	}
	withoutResult, err := conn.run(ctx, "status", false)
	if err != nil {
		return BridgeAgentObservation{}, err
	}
	observation := BridgeAgentObservation{
		ServiceName: nodestate.AgentServiceName,
		Installed:   withResult.Installed || withoutResult.Installed,
		Configured:  withResult.Configured || withoutResult.Configured,
		Enabled:     withResult.Enabled || withoutResult.Enabled,
		Running:     withResult.Running || withoutResult.Running,
		OptedIn:     withResult.Configured,
		UserScoped:  strings.EqualFold(strings.TrimSpace(conn.intent.ServiceUser), conn.runtime.User()),
		Detail:      firstDetail(withResult.Detail, withoutResult.Detail),
	}
	if withoutResult.Configured {
		observation.OptedIn = false
	}
	return observation, nil
}

func firstDetail(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// ReconcileBridgeAgentCompanion updates only the existing user-scoped Bridge
// agent service through its own fixed service commands. It never elevates,
// creates a service, launches the companion, starts capture or grants access.
// A changed task is refused without removal, and a failed settings change
// restores the previous verified setting so the prior service is retained.
func ReconcileBridgeAgentCompanion(ctx context.Context, runtime BridgeAgentRuntime, enabled bool) (BridgeAgentObservation, error) {
	conn, err := bridgeAgentEngine(ctx, runtime)
	if err != nil {
		return BridgeAgentObservation{}, err
	}
	before, err := inspectBridgeAgentConnection(ctx, conn)
	if err != nil {
		return BridgeAgentObservation{}, err
	}
	if !before.Installed {
		return before, ErrBridgeAgentMissing
	}
	if !before.UserScoped {
		return before, fmt.Errorf("%w: the existing agent service is not bound to the current account", ErrBridgeAgentUnsupported)
	}
	if !before.Configured {
		return before, errors.New("the existing Bridge agent service differs from this saved approved connection; refusing to change or overwrite it")
	}
	if before.OptedIn == enabled && before.Configured && before.Running {
		return before, nil
	}
	if before.OptedIn == enabled && before.Configured {
		installed, err := conn.run(ctx, "install", enabled)
		if err != nil {
			return before, fmt.Errorf("start the existing user-scoped Bridge agent service: %w", err)
		}
		return confirmedCompanionObservation(installed, enabled)
	}
	previousDesktop := before.OptedIn
	if _, err := conn.run(ctx, "uninstall", previousDesktop); err != nil {
		return before, fmt.Errorf("remove the existing Bridge agent service before reconciling: %w", err)
	}
	installed, applyErr := conn.run(ctx, "install", enabled)
	if applyErr == nil && (!installed.Installed || !installed.Running || !installed.Configured) {
		applyErr = errors.New("the existing Bridge agent service did not report the reviewed desktop companion setting")
	}
	if applyErr != nil {
		restored, rollbackErr := conn.run(ctx, "install", previousDesktop)
		if rollbackErr == nil && (!restored.Installed || !restored.Running || !restored.Configured) {
			rollbackErr = errors.New("the previous Bridge agent service setting did not report configured running state")
		}
		if rollbackErr == nil {
			return before, fmt.Errorf("reconcile the existing user-scoped Bridge agent service failed; the previous setting was restored: %w", applyErr)
		}
		return before, errors.Join(
			fmt.Errorf("reconcile the existing user-scoped Bridge agent service: %w", applyErr),
			fmt.Errorf("could not restore the previous Bridge agent service setting: %w", rollbackErr),
		)
	}
	return confirmedCompanionObservation(installed, enabled)
}

func confirmedCompanionObservation(installed agentServiceResult, enabled bool) (BridgeAgentObservation, error) {
	after := BridgeAgentObservation{
		ServiceName: nodestate.AgentServiceName, Installed: installed.Installed, Configured: installed.Configured,
		Enabled: installed.Enabled, Running: installed.Running, OptedIn: enabled, UserScoped: true, Detail: installed.Detail,
	}
	if after.OptedIn != enabled || !after.Running || !after.Configured {
		return after, errors.New("the existing Bridge agent service did not confirm the reviewed desktop companion setting")
	}
	return after, nil
}

type approvedConnectionPlan struct {
	stateDir string
	address  string
	nodeID   string
	user     string
	intent   bridgeJoinIntent
	install  verifiedBridgeInstallation
}

// ReconnectApprovedManagedAgent activates the user-scoped Windows Bridge agent
// service for a verified signed managed or signed full local connection after
// an explicit invitation pairing request was approved. It never pairs, grants
// access, enables the desktop companion, elevates, overwrites a service that
// differs from the approved connection, or behaves as a command surface.
//
// handled is false only when no Windows service path applies (non-Windows).
// On Windows x64 a nil error means the exact user-scoped service was confirmed
// configured and running; every unsupported, missing, unverified or failed case
// returns a non-nil error so a caller never reports connected falsely.
func ReconnectApprovedManagedAgent(ctx context.Context, runtime BridgeAgentRuntime, controlPlaneURL string) (handled bool, err error) {
	runtime = runtime.normalized()
	if runtime.GOOS != "windows" {
		return false, nil
	}
	if runtime.GOARCH != "amd64" {
		return true, fmt.Errorf("%w: platform %s/%s", ErrBridgeAgentUnsupported, runtime.GOOS, runtime.GOARCH)
	}
	home := filepath.Clean(strings.TrimSpace(runtime.Home))
	if !filepath.IsAbs(home) {
		return true, errors.New("the current account home is not available for its Bridge agent service")
	}
	runtime.Home = home
	plan, err := buildApprovedConnectionPlan(ctx, runtime, controlPlaneURL)
	if err != nil {
		return true, err
	}
	return true, ensureApprovedBridgeService(ctx, runtime, plan)
}

func buildApprovedConnectionPlan(ctx context.Context, runtime BridgeAgentRuntime, controlPlaneURL string) (approvedConnectionPlan, error) {
	address, err := nodejoin.NormalizeControlPlaneURL(controlPlaneURL)
	if err != nil {
		return approvedConnectionPlan{}, errors.New("the approved Bridge controller address is not valid")
	}
	stateDir := nodestate.DefaultStateDir(runtime.GOOS, runtime.Home, os.Getenv)
	if runtime.StateDir != "" && !connectionPathEqual(runtime.GOOS, runtime.StateDir, stateDir) {
		return approvedConnectionPlan{}, fmt.Errorf("%w: the Bridge state directory is not the current account's agent state", ErrBridgeAgentUnsupported)
	}
	info, err := os.Lstat(stateDir)
	if err != nil {
		return approvedConnectionPlan{}, fmt.Errorf("open the current account's Bridge state folder: %w", err)
	}
	if err := storage.VerifyPrivateDirectory(stateDir, info); err != nil {
		return approvedConnectionPlan{}, fmt.Errorf("check the current account's Bridge state folder: %w", err)
	}
	nodeID := readTrim(nodestate.NodeIDPath(stateDir))
	if nodeID == "" || readTrim(nodestate.ControlPlaneKeyPath(stateDir)) == "" {
		return approvedConnectionPlan{}, errors.New("the approved Bridge identity is incomplete")
	}
	if level, levelErr := nodestate.AllowedLevel(stateDir); levelErr != nil || level != nodestate.LevelLook {
		return approvedConnectionPlan{}, errors.New("the approved connection requires its existing explicit look-only limit")
	}
	user := runtime.User()
	if user == "" {
		return approvedConnectionPlan{}, errors.New("the current account is not available for its Bridge agent service")
	}
	receipt, found, err := releaseinstall.ReadReceipt(runtime.Home)
	if err != nil {
		return approvedConnectionPlan{}, fmt.Errorf("read the installed Vrooli release: %w", err)
	}
	var install verifiedBridgeInstallation
	if found && receipt.Runtime != nil {
		identity, verified, verifyErr := runtime.VerifyRuntime(ctx, runtime.Home)
		if verifyErr != nil || !verified || identity.Runtime == nil || identity.Runtime.OS != "windows" ||
			identity.Runtime.Arch != "amd64" || !isApprovedDigest(identity.AgentSHA256) {
			return approvedConnectionPlan{}, errors.Join(errors.New("the installed signed managed release could not be verified for this connection"), verifyErr)
		}
		installDir := filepath.Clean(identity.InstallDir)
		if !filepath.IsAbs(installDir) {
			return approvedConnectionPlan{}, errors.New("the verified managed release has no current-account install directory")
		}
		cliName, bridgeName, agentName := nodebundle.Paths(nodebundle.Target{OS: "windows", Arch: "amd64"}, false)
		cli, bridge, agent := filepath.Join(installDir, cliName), filepath.Join(installDir, bridgeName), filepath.Join(installDir, agentName)
		if identity.BinaryPath != "" && !connectionPathEqual("windows", identity.BinaryPath, cli) {
			return approvedConnectionPlan{}, errors.New("the verified managed CLI is not from the installed release")
		}
		install = verifiedBridgeInstallation{
			cli: cli, bridge: bridge, agent: agent, workDir: installDir, profile: setupcontract.ProfileMinimal,
			managedDigest: identity.AgentSHA256, agentDigest: identity.AgentSHA256,
		}
	} else {
		install, err = fullSetupInstallation(ctx, runtime, runtime.Home)
		if err != nil {
			return approvedConnectionPlan{}, fmt.Errorf("the signed full local setup could not be verified for this connection: %w", err)
		}
	}
	if err := install.verify(); err != nil {
		return approvedConnectionPlan{}, err
	}
	if err := verifySavedBridgeController(stateDir, nodeID, address); err != nil {
		return approvedConnectionPlan{}, err
	}
	intent := bridgeJoinIntent{
		Version: joinIntentVersion, ControlPlaneURL: address, ServiceUser: user,
		WorkDir: install.workDir, SetupProfile: install.profile,
	}
	if err := writeJoinIntent(stateDir, address, user, install.workDir, install.profile); err != nil {
		return approvedConnectionPlan{}, err
	}
	return approvedConnectionPlan{
		stateDir: stateDir, address: address, nodeID: nodeID, user: user, intent: intent, install: install,
	}, nil
}

func ensureApprovedBridgeService(ctx context.Context, runtime BridgeAgentRuntime, plan approvedConnectionPlan) error {
	runtime.StateDir = plan.stateDir
	args := bridgeAgentArgs(runtime, plan.intent, plan.nodeID, plan.install.cli, false)
	if plan.install.managedDigest != "" {
		args = append([]string{nodestate.ManagedConnectionPrefix + plan.install.managedDigest}, args...)
	}
	if err := plan.install.verify(); err != nil {
		return err
	}
	status, err := runAgentService(ctx, runtime, plan.install.agent, append([]string{"status"}, args...))
	if err != nil {
		return err
	}
	if status.Installed && status.Configured && status.Running {
		recordApprovedService(runtime.Home, status)
		return nil
	}
	if status.Installed || status.Configured {
		return errors.New("the existing Bridge agent service differs from this approved connection; review node disconnect before changing it")
	}
	if err := plan.install.verify(); err != nil {
		return err
	}
	installed, err := runAgentService(ctx, runtime, plan.install.agent, append([]string{"install"}, args...))
	if err != nil {
		return err
	}
	if !installed.Installed || !installed.Configured || !installed.Running {
		return errors.New("the Bridge agent service did not start for this approved connection")
	}
	recordApprovedService(runtime.Home, installed)
	return nil
}

func recordApprovedService(home string, result agentServiceResult) {
	if path := strings.TrimSpace(result.UnitPath); filepath.IsAbs(path) {
		_ = cliinstall.RecordInstallEntries(home, cliinstall.InstallEntry{
			Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryService,
			Path: path, Prefix: filepath.Dir(path), ServiceName: result.UnitName, ServiceManager: result.Kind,
		})
	}
}

func isApprovedDigest(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
