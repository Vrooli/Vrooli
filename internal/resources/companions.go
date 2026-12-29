package resources

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	resourceenv "github.com/vrooli/vrooli/internal/resources/env"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"

	platform "github.com/vrooli/platform-go"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/process"
	activitynetwork "github.com/vrooli/vrooli/internal/resources/activitynetwork"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	valuehelpers "github.com/vrooli/vrooli/internal/values"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

// startCompanions launches every declared host-side companion (idempotent,
// best-effort). A companion that fails to start is a logged warning, never fatal:
// the container is already up and the resource's health check surfaces a dead
// companion (e.g. whisper's edge owns the canonical port, so a down edge fails
// the health probe). When no companions are declared this is a no-op, keeping the
// driver byte-identical for every non-adopting managed-service resource.
func startCompanions(resourceName string, companions []ResourceCompanion, recoveryAttempts int, stderr io.Writer, parentPIDs ...int) {
	startCompanionsWithNetwork(resourceName, companions, recoveryAttempts, stderr, nil, false, parentPIDs...)
}

type activityEdgeNamespace struct {
	// A resource CLI can replace its request boundary on an already running
	// worker. Only a controller that will publish placement may advertise it.
	ownerReconciles bool
	ChildPID        int
	EdgePort        int
	UpstreamPort    int
	SocketPath      string
}

func startCompanionsWithNetwork(resourceName string, companions []ResourceCompanion, recoveryAttempts int, stderr io.Writer, network *activityEdgeNamespace, replaceStaleEdge bool, parentPIDs ...int) {
	parentPID := 0
	if len(parentPIDs) > 0 {
		parentPID = parentPIDs[0]
	}
	for _, c := range companions {
		if err := startCompanionWithNetwork(resourceName, c, recoveryAttempts, parentPID, network, replaceStaleEdge); err != nil {
			fmt.Fprintf(stderr, "warning: companion %q for %s did not start: %v\n", c.Name, resourceName, err)
		}
	}
}

// Only launch waits for the namespace and prepares its socket directory.
// An observer must neither create a missing directory nor change permissions.
func activityEdgeNamespaceForManifest(manifest ResourceManifest) (*activityEdgeNamespace, error) {
	network, err := resolveActivityEdgeNamespace(manifest, true)
	if err != nil || network == nil {
		return network, err
	}
	socketDir := filepath.Dir(network.SocketPath)
	if err := os.MkdirAll(socketDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(socketDir, 0o700); err != nil {
		return nil, err
	}
	return network, nil
}

func readActivityEdgeNamespace(manifest ResourceManifest) (*activityEdgeNamespace, error) {
	return resolveActivityEdgeNamespace(manifest, false)
}

func resolveActivityEdgeNamespace(manifest ResourceManifest, launching bool) (*activityEdgeNamespace, error) {
	if manifest.ActivityNetwork == nil {
		return nil, nil
	}
	stateDir := filepath.Join(os.TempDir(), "vra-"+manifest.Name)
	var childPID int
	var err error
	if launching {
		childPID, err = activitynetwork.WaitForChildPID(stateDir, 30*time.Second, 100*time.Millisecond)
	} else {
		childPID, err = activitynetwork.ReadChildPID(stateDir)
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s has no verified private network, leaving its reservation unchanged", manifest.Name)
		}
	}
	if err != nil {
		return nil, err
	}
	if !process.IsPIDRunning(childPID) {
		return nil, fmt.Errorf("RootlessKit network child %d is not running", childPID)
	}
	manifest = resourceenv.WithRunningPorts("", manifest)
	var upstreamPort int
	for _, port := range manifest.Ports {
		if port.Name == manifest.ActivityNetwork.UpstreamPortName {
			upstreamPort = manifestpkg.RuntimePortValue(manifest, port)
			break
		}
	}
	var edgePort int
	for _, port := range manifest.Ports {
		if port.Name == manifest.ActivityNetwork.EdgePortName {
			edgePort = port.Host
			break
		}
	}
	if upstreamPort < 1 || edgePort < 1 {
		return nil, fmt.Errorf("%s activity edge private ports are incomplete", manifest.Name)
	}
	socketDir := filepath.Join(os.TempDir(), "vru-"+manifest.Name)
	return &activityEdgeNamespace{ChildPID: childPID, EdgePort: edgePort, UpstreamPort: upstreamPort, SocketPath: filepath.Join(socketDir, "upstream.sock")}, nil
}

// startManagedServiceCompanions starts a managed service's companions.
// replaceStaleEdge is set only by restart: the stable activity edge is drained
// then, so a live edge whose executable predates the installed CLI is
// replaced and edge code changes take effect. Start keeps any live edge,
// because start is also how the edge's own wake path recovers the backend.
func startManagedServiceCompanions(manifest ResourceManifest, recoveryAttempts int, stderr io.Writer, parentPID int, replaceStaleEdge bool) {
	if manifest.ActivityNetwork == nil {
		startCompanionsWithNetwork(manifest.Name, manifest.Companions, recoveryAttempts, stderr, nil, replaceStaleEdge, parentPID)
		return
	}
	if runtime.GOOS != "linux" {
		// Non-Linux owners keep the managed backend on its normal host loopback
		// port; no RootlessKit namespace or Unix bridge is needed there.
		companions := make([]ResourceCompanion, 0, len(manifest.Companions))
		for _, companion := range manifest.Companions {
			if companion.Name != "upstream-bridge" {
				companions = append(companions, companion)
			}
		}
		startCompanionsWithNetwork(manifest.Name, companions, recoveryAttempts, stderr, nil, replaceStaleEdge, parentPID)
		return
	}
	network, err := activityEdgeNamespaceForManifest(manifest)
	if err != nil {
		fmt.Fprintf(stderr, "warning: private activity namespace for %s companions is unavailable: %v\n", manifest.Name, err)
		return
	}
	// The stable host edge must outlive an unloaded backend. Start it first,
	// then its namespace bridge; other companions remain in the host owner path.
	ordered := append([]ResourceCompanion(nil), manifest.Companions...)
	sort.SliceStable(ordered, func(i, j int) bool {
		rank := func(n string) int {
			switch n {
			case manifestpkg.ActivityEdgeCompanionName:
				return 0
			case manifestpkg.UpstreamBridgeCompanionName:
				return 1
			default:
				return 2
			}
		}
		return rank(ordered[i].Name) < rank(ordered[j].Name)
	})
	startCompanionsWithNetwork(manifest.Name, ordered, recoveryAttempts, stderr, network, replaceStaleEdge, parentPID)
}

func sameNetworkNamespace(firstPID, secondPID int) bool {
	if firstPID <= 1 || secondPID <= 1 {
		return false
	}
	first, firstErr := os.Readlink(fmt.Sprintf("/proc/%d/ns/net", firstPID))
	second, secondErr := os.Readlink(fmt.Sprintf("/proc/%d/ns/net", secondPID))
	return firstErr == nil && secondErr == nil && first == second
}

// stopCompanions signals every declared companion to exit (idempotent,
// best-effort). No-op when none are declared.
func stopCompanions(resourceName string, companions []ResourceCompanion, stderr io.Writer) {
	for _, c := range companions {
		if err := stopCompanion(resourceName, c); err != nil {
			fmt.Fprintf(stderr, "warning: companion %q for %s did not stop cleanly: %v\n", c.Name, resourceName, err)
		}
	}
}

// resolveCompanionDir is the dir resolver seam (tests point it at a temp dir so
// the supervisor never touches the real runtime home).
var resolveCompanionDir = companionDir

var (
	findExistingCompanion          = existingResourceCompanion
	activityEdgeControlSocketReady = activityedge.ControlSocketReady
)

var companionCrashWindow = tuning.CompanionCrashWindow()

// companionDir resolves <home>/.vrooli/processes/resources/<resource> (the
// runtime-home processes authority), creating it owned by the operator.
func companionDir(resourceName string) (string, error) {
	home, err := config.HomeDir()
	if err != nil {
		return "", err
	}
	root, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyProcesses)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "resources", resourceName)
	if _, err := config.EnsureOwnedDir(dir); err != nil {
		return "", err
	}
	return dir, nil
}

func startCompanion(resourceName string, c ResourceCompanion, recoveryAttempts int, parentPIDs ...int) error {
	parentPID := 0
	if len(parentPIDs) > 0 {
		parentPID = parentPIDs[0]
	}
	return startCompanionWithNetwork(resourceName, c, recoveryAttempts, parentPID, nil, false)
}

func startCompanionWithNetwork(resourceName string, c ResourceCompanion, recoveryAttempts, parentPID int, network *activityEdgeNamespace, replaceStaleEdge bool) error {
	if strings.TrimSpace(c.Name) == "" || strings.TrimSpace(c.Command) == "" {
		return fmt.Errorf("companion declaration is missing name/command")
	}
	dir, err := resolveCompanionDir(resourceName)
	if err != nil {
		return err
	}
	pidPath := filepath.Join(dir, c.Name+".pid")
	statePath := filepath.Join(dir, c.Name+".state")
	stableControlEdge := hasStableActivityEdge(resourceName) && c.Name == "activity-edge"
	previousPID, previousOK := readCompanionPID(statePath)
	pidfilePID, pidfileOK := readCompanionPID(pidPath)
	// Idempotent: a live companion is left running so a restart does not gap the
	// data path (the reverse proxy is stateless and dials the recreated container).
	if pid, ok := pidfilePID, pidfileOK; ok {
		if process.IsPIDRunning(pid) {
			joinNetwork := network != nil && c.Name == manifestpkg.UpstreamBridgeCompanionName
			wrongNamespace := joinNetwork && !sameNetworkNamespace(pid, network.ChildPID)
			if network != nil && stableControlEdge && !sameNetworkNamespace(pid, os.Getpid()) {
				wrongNamespace = true
			}
			if joinNetwork && !wrongNamespace && !bridgeAuthorizesCurrentEdge(dir, pid) {
				// The bridge admits exactly one edge PID. After the edge was
				// replaced, a surviving bridge would refuse every request.
				wrongNamespace = true
			}
			if wrongNamespace {
				if stableControlEdge {
					bin, binErr := exec.LookPath(c.Command)
					if binErr != nil || !activityEdgeProcessOwned(pid, bin, filepath.Join(dir, "activity-edge.control.sock"), c.Args) {
						return fmt.Errorf("%s activity edge PID %d is outside the host network namespace and lacks exact ownership proof", resourceName, pid)
					}
				}
				if stopErr := stopCompanion(resourceName, c); stopErr != nil {
					return fmt.Errorf("move %s companion into its private network namespace: %w", resourceName, stopErr)
				}
				return startCompanionWithNetwork(resourceName, c, recoveryAttempts, parentPID, network, replaceStaleEdge)
			} else {
				if stableControlEdge {
					readyCtx, cancel := context.WithTimeout(context.Background(), time.Second)
					err := activityEdgeControlSocketReady(readyCtx, filepath.Join(dir, "activity-edge.control.sock"))
					cancel()
					if err != nil {
						bin, binErr := exec.LookPath(c.Command)
						if binErr != nil {
							return binErr
						}
						if !activityEdgeProcessOwned(pid, bin, filepath.Join(dir, "activity-edge.control.sock"), c.Args) {
							return fmt.Errorf("%s activity edge PID %d lacks exact executable and argv ownership proof", resourceName, pid)
						}
						if stopErr := stopCompanion(resourceName, c); stopErr != nil {
							return fmt.Errorf("retire %s activity edge without lifecycle control: %w", resourceName, stopErr)
						}
					} else if bin, binErr := exec.LookPath(c.Command); replaceStaleEdge && binErr == nil &&
						(companionExecutableReplaced(pid, bin) || (network != nil && needsResidentEdgeUpgrade(resourceName, dir, pid))) {
						if !activityEdgeProcessOwned(pid, bin, filepath.Join(dir, "activity-edge.control.sock"), c.Args) {
							return fmt.Errorf("%s activity edge PID %d needs an upgrade but lacks exact argv ownership proof", resourceName, pid)
						}
						if stopErr := stopCompanion(resourceName, c); stopErr != nil {
							return fmt.Errorf("replace outdated %s activity edge: %w", resourceName, stopErr)
						}
					} else {
						clearCompanionCrashState(dir, c.Name)
						return nil
					}
				} else {
					clearCompanionCrashState(dir, c.Name)
					return nil
				}
			}
		}
		// A dead pidfile is stale state, not evidence that the companion is
		// still owned. Reap it before attempting recovery.
		if stableControlEdge {
			if !previousOK || previousPID != pid {
				return fmt.Errorf("refuse to recover %s control socket without matching dead companion identity", resourceName)
			}
			if err := removeStaleActivityEdgeControlSocket(filepath.Join(dir, "activity-edge.control.sock"), pid); err != nil {
				return fmt.Errorf("recover stale %s activity-edge control socket: %w", resourceName, err)
			}
		}
		_ = os.Remove(pidPath)
		if !previousOK || previousPID != pid {
			if err := recordCompanionCrashAttempt(dir, c.Name, recoveryAttempts); err != nil {
				return err
			}
		}
	} else if previousOK && !process.IsPIDRunning(previousPID) {
		// Status intentionally reaps dead pidfiles. The state file preserves
		// the fact that the prior launch existed, so a later start still counts
		// the crash.
		if stableControlEdge {
			if err := removeStaleActivityEdgeControlSocket(filepath.Join(dir, "activity-edge.control.sock"), previousPID); err != nil {
				return fmt.Errorf("recover state-file-owned %s control socket: %w", resourceName, err)
			}
		}
		if err := recordCompanionCrashAttempt(dir, c.Name, recoveryAttempts); err != nil {
			return err
		}
	}
	bin, err := exec.LookPath(c.Command)
	if err != nil {
		return fmt.Errorf("resolve %q on PATH: %w", c.Command, err)
	}
	if pid, err := findExistingCompanion(resourceName, c, bin, parentPID); err != nil {
		return err
	} else if pid > 1 {
		if err := os.WriteFile(pidPath, []byte(strconv.Itoa(pid)), tuning.PermFile); err != nil {
			return err
		}
		if err := os.WriteFile(statePath, []byte(strconv.Itoa(pid)), tuning.PermFile); err != nil {
			return err
		}
		clearCompanionCrashState(dir, c.Name)
		return nil
	}
	logPath := filepath.Join(dir, c.Name+".log")
	boundCompanionLog(logPath, tuning.CompanionLogMaxBytes())
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, tuning.PermFile)
	if err != nil {
		return err
	}
	defer logf.Close()

	companionArgs := companionLaunchArgs(resourceName, c, dir, parentPID)
	companionBin := bin
	var cmd *exec.Cmd
	if network != nil && c.Name == manifestpkg.ActivityEdgeCompanionName {
		companionEnv := os.Environ()
		prefix := strings.ToUpper(strings.ReplaceAll(resourceName, "-", "_"))
		companionEnv = valuehelpers.SetEnv(companionEnv, prefix+"_ACTIVITY_EDGE_LISTEN", fmt.Sprintf("127.0.0.1:%d", network.EdgePort))
		privateEndpoint := "unix://" + network.SocketPath + "?host=" + url.QueryEscape(fmt.Sprintf("127.0.0.1:%d", network.UpstreamPort))
		companionEnv = valuehelpers.SetEnv(companionEnv, prefix+"_ACTIVITY_EDGE_UPSTREAM", privateEndpoint)
		if resourceName == "whisper" {
			companionEnv = valuehelpers.SetEnv(companionEnv, activityedge.WhisperInferenceOwnerEnv, filepath.Join(dir, activityedge.WhisperInferenceOwnerFile))
		}
		cmd = shell.NewCommand(companionBin, companionArgs...)
		cmd.Env = detachedResourceEnvironment(companionEnv)
		if activityedge.RequiresResidentAdmission(resourceName) && !network.ownerReconciles {
			cmd.Env = valuehelpers.SetEnv(cmd.Env, activityedge.ResidentAdmissionEnv, resourceName)
		}
	} else if network != nil && c.Name == manifestpkg.UpstreamBridgeCompanionName {
		companionEnv := os.Environ()
		edgePID, ok := readCompanionPID(filepath.Join(dir, "activity-edge.pid"))
		if !ok || edgePID <= 1 {
			return fmt.Errorf("%s activity edge PID is unavailable for private bridge authorization", resourceName)
		}
		companionArgs = append(companionArgs, "--socket", network.SocketPath, "--upstream", fmt.Sprintf("127.0.0.1:%d", network.UpstreamPort), "--peer-pid", strconv.Itoa(edgePID))
		ownerArgs, err := activitynetwork.OwnerNamespaceArgs(network.ChildPID, append([]string{bin}, companionArgs...))
		if err != nil {
			return err
		}
		companionBin = "nsenter"
		companionArgs = ownerArgs
		cmd = shell.NewCommand(companionBin, companionArgs...)
		cmd.Env = detachedResourceEnvironment(companionEnv)
	} else {
		cmd = shell.NewCommand(companionBin, companionArgs...)
		cmd.Env = detachedResourceEnvironment(os.Environ())
	}
	cmd.Stdout = logf
	cmd.Stderr = logf
	if err := platform.ConfigureCommand(cmd, platform.ProcessOptions{Detached: true}); err != nil {
		return err
	}
	// Place the companion while it is held before exec: nsenter and any
	// helper the companion starts are then born in its scope, never in the
	// caller's.
	held, err := platform.StartHeld(cmd, nil)
	if err != nil {
		return err
	}
	pid := cmd.Process.Pid
	if placeErr := placeResourceProcess(resourceName, "companion-"+c.Name, pid); placeErr != nil {
		fmt.Fprintf(logf, "warning: companion not placed in its own scope, staying in the caller's: %v\n", placeErr)
	}
	if err := held.Release(); err != nil {
		held.Abort()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return err
	}
	process.Collect(cmd)
	clearCompanionFailure(dir, c.Name)
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(pid)), tuning.PermFile); err != nil {
		return err
	}
	return os.WriteFile(statePath, []byte(strconv.Itoa(pid)), tuning.PermFile)
}

func terminateCompanion(pid int) error {
	return process.Stop(pid, false)
}

// companionStopTimeout bounds the wait for a signalled companion to exit. It
// exceeds an activity edge's own shutdown: up to 5 s for in-flight requests
// plus up to 5 s for its final model-usage flush.
const companionStopTimeout = 15 * time.Second

// Detached resources belong to their resource lifecycle, not to the agent that
// requested startup. Retaining that agent's credentials or run labels both
// leaks its authority and makes historical run drainage follow a live service.
//
// VROOLI_GPU is a one-shot startup selection, not a runtime fact. A companion
// started during a CPU start (or by an agent whose shell exported GPU=off) must
// not replay that override forever: a later lifecycle action it triggers (an
// upshift, a recovery restart) would silently keep the resource on the CPU even
// after the operator cleared the override.
func detachedResourceEnvironment(env []string) []string {
	out := make([]string, 0, len(env))
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if key == cliutil.EnvIdentityToken || key == activityedge.ResidentAdmissionEnv || key == "VROOLI_GPU" || key == "VROOLI_CAPACITY_DEGRADE" || key == "VROOLI_CAPACITY_UNLOAD" || key == "VROOLI_RUN_ID" || strings.HasSuffix(key, "AGENT_TAG") {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// bridgeAuthorizesCurrentEdge reports whether a live upstream bridge admits
// the activity edge recorded now. The bridge's --peer-pid is fixed at launch,
// so a replaced edge needs a new bridge. Unreadable evidence keeps the bridge.
func bridgeAuthorizesCurrentEdge(dir string, bridgePID int) bool {
	edgePID, ok := readCompanionPID(filepath.Join(dir, manifestpkg.ActivityEdgeCompanionName+".pid"))
	if !ok || edgePID <= 1 {
		return true
	}
	command, err := platform.ProcessCommandLine(bridgePID)
	if err != nil {
		return true
	}
	fields := strings.Fields(command)
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == "--peer-pid" {
			return fields[i+1] == strconv.Itoa(edgePID)
		}
	}
	return true
}

func activityBridgeMatches(pid, edgePID int, network *activityEdgeNamespace) bool {
	if edgePID <= 1 {
		return false
	}
	command, err := platform.ProcessCommandLine(pid)
	if err != nil {
		return false
	}
	return activityBridgeArgumentsMatch(strings.Fields(command), edgePID, network)
}

func activityBridgeArgumentsMatch(args []string, edgePID int, network *activityEdgeNamespace) bool {
	if len(args) < 2 || args[1] != "upstream-bridge" {
		return false
	}
	expected := map[string]string{
		"--socket":   network.SocketPath,
		"--upstream": fmt.Sprintf("127.0.0.1:%d", network.UpstreamPort),
		"--peer-pid": strconv.Itoa(edgePID),
	}
	for i := 2; i < len(args); i++ {
		if value, required := expected[args[i]]; required && i+1 < len(args) && args[i+1] == value {
			delete(expected, args[i])
			i++
		} else if args[i] == "--parent-pid" && i+1 < len(args) {
			i++
		} else {
			return false
		}
	}
	return len(expected) == 0
}
