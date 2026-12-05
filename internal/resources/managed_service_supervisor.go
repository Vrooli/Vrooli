package resources

import (
	"context"
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/binaryfetch"

	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/process"
	runtimestorage "github.com/vrooli/vrooli/internal/resources/runtime/storage"
	"github.com/vrooli/vrooli/internal/values"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// managedServiceRunAsArgs keeps loader variables intact across runuser. Linux
// deliberately strips variables such as LD_PRELOAD before starting the target;
// resource artifacts need those variables to load libraries shipped beside the
// executable. Passing only loader configuration through env avoids putting the
// complete (and potentially secret-bearing) service environment in argv.
func managedServiceRunAsArgs(wrapper, userName, executable string, args []string, environment []string) []string {
	values := managedServiceEnvValues(environment)
	result := []string{"--preserve-environment", "--user", userName, "--", "/usr/bin/env"}
	for _, key := range []string{"LD_PRELOAD", "LD_LIBRARY_PATH"} {
		if value := strings.TrimSpace(values[key]); value != "" {
			result = append(result, key+"="+value)
		}
	}
	result = append(result, executable)
	result = append(result, args...)
	return result
}

func managedServiceRunAsCommand(wrapper, userName, executable string, args []string, environment []string) *exec.Cmd {
	return shell.NewCommand(wrapper, managedServiceRunAsArgs(wrapper, userName, executable, args, environment)...)
}

const managedServiceStateFile = "managed-service.json"

const managedServiceOwnershipTokenEnv = "VROOLI_MANAGED_SERVICE_INSTANCE_TOKEN"

// ManagedServiceState is the durable, credential-free identity record for a
// locally supervised service. Combined with OwnershipToken verification, it
// identifies the process Vrooli started; it is never inferred from a port,
// process name, or an arbitrary external endpoint.
type ManagedServiceState struct {
	SelectedData            *ManagedLaunchData           `json:"selected_data,omitempty"`
	InitialLaunch           *ManagedInitialServingLaunch `json:"initial_launch,omitempty"`
	UpdateLaunch            *ManagedUpdateServingLaunch  `json:"update_launch,omitempty"`
	InstanceID              string                       `json:"instance_id"`
	OwnershipTokenHash      string                       `json:"ownership_token_hash"`
	PID                     int                          `json:"pid"`
	Incarnation             string                       `json:"incarnation,omitempty"`
	ArtifactPath            string                       `json:"artifact_path"`
	ArtifactSHA256          string                       `json:"artifact_sha256"`
	EntryExecutableSHA256   string                       `json:"entry_executable_sha256,omitempty"`
	ArtifactVersion         string                       `json:"artifact_version"`
	PreviousArtifactSHA256  string                       `json:"previous_artifact_sha256,omitempty"`
	PreviousArtifactVersion string                       `json:"previous_artifact_version,omitempty"`
	StartedAt               time.Time                    `json:"started_at"`
	StoppedAt               *time.Time                   `json:"stopped_at,omitempty"`
}

// ManagedServiceRecord associates a durable state record with the resource
// directory that owns it.
type ManagedServiceRecord struct {
	Resource string
	State    ManagedServiceState
}

// ReadManagedServiceRecords enumerates the same state authority used by the
// supervisor. A malformed ownership record fails the read closed: callers must
// not infer that a process is unowned merely because its owner record could not
// be decoded.
func ReadManagedServiceRecords() ([]ManagedServiceRecord, error) {
	resolver, err := resourceStorageResolver()
	if err != nil {
		return nil, err
	}
	root, err := resolver.ResourcesRoot(runtimestorage.ClassState, "")
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return []ManagedServiceRecord{}, nil
		}
		return nil, fmt.Errorf("read managed-service state root: %w", err)
	}
	records := make([]ManagedServiceRecord, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(root, entry.Name(), managedServiceStateFile)
		data, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("read managed-service state for %s: %w", entry.Name(), err)
		}
		var state ManagedServiceState
		if err := json.Unmarshal(data, &state); err != nil {
			return nil, fmt.Errorf("parse managed-service state for %s: %w", entry.Name(), err)
		}
		records = append(records, ManagedServiceRecord{Resource: entry.Name(), State: state})
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Resource < records[j].Resource })
	return records, nil
}

// ManagedServiceSupervisor owns one private service process. It uses direct
// argv execution, not a shell, and keeps its control state separate from the
// resource's durable service data.
type ManagedServiceSupervisor struct {
	consoleInput bool
	statePath    string
	logPath      string
	now          func() time.Time
	start        func(*exec.Cmd) error
	isRunning    func(int) bool
	terminate    func(int) error
	forceStop    func(int) error
	signal       func(int, os.Signal) error
	// place adopts the started daemon into its own services-slice scope so
	// its lifetime is not tied to the caller's session. Nil skips placement.
	place func(pid int) error
	// Enrolled Linux update services require observed placement before their
	// ordinary recovery start can be acknowledged as detached from its caller.
	verifyPlacement func(pid int) error
}

func newManagedServiceSupervisor(statePath, logPath string) *ManagedServiceSupervisor {
	return &ManagedServiceSupervisor{
		statePath: statePath,
		logPath:   logPath,
		now:       time.Now,
		start:     func(cmd *exec.Cmd) error { return cmd.Start() },
		isRunning: process.IsPIDRunning,
		terminate: terminateCompanion,
		forceStop: func(pid int) error { return platform.KillProcess(pid, true) },
		signal:    platform.SignalPIDWithSignal,
	}
}

func managedServiceSupervisorFor(resource string) (*ManagedServiceSupervisor, runtimestorage.Paths, error) {
	if resource == openRGBResourceName && (runtime.GOOS == "darwin" || runtime.GOOS == "windows") {
		paths, err := resourceStoragePaths(resource)
		if err != nil {
			return nil, runtimestorage.Paths{}, err
		}
		// Status and missing-state observation are read-only. Explicit native setup
		// provisions the exact owner/service directories before dispatch.
		supervisor := newManagedServiceSupervisor(filepath.Join(paths.StateDir, managedServiceStateFile), filepath.Join(paths.LogsDir, "service.log"))
		return supervisor, paths, nil
	}
	resolver, err := resourceStorageResolver()
	if err != nil {
		return nil, runtimestorage.Paths{}, err
	}
	paths, err := runtimestorage.EnsureAllDirs(resolver, runtimestorage.Options{
		ResourceID:          resource,
		AllowRootManagement: os.Geteuid() == 0,
	}, tuning.PermPrivateDir)
	if err != nil {
		return nil, runtimestorage.Paths{}, err
	}
	supervisor := newManagedServiceSupervisor(filepath.Join(paths.StateDir, managedServiceStateFile), filepath.Join(paths.LogsDir, "service.log"))
	supervisor.place = func(pid int) error { return placeResourceProcess(resource, "service", pid) }
	return supervisor, paths, nil
}

func (s *ManagedServiceSupervisor) Status() (ManagedServiceState, bool, error) {
	state, err := s.readState()
	if err != nil {
		if os.IsNotExist(err) {
			return ManagedServiceState{}, false, nil
		}
		return ManagedServiceState{}, false, err
	}

	// A confirmed initial-native stop is final. A later process reusing the
	// numeric PID must not revive that publication or block a fresh enable.
	if state.InitialLaunch != nil && state.StoppedAt != nil {
		return state, false, nil
	}
	if state.PID <= 0 || !s.isRunning(state.PID) {
		return state, false, nil
	}
	if err := verifyManagedServiceOwnership(state); err != nil {
		return state, false, err
	}
	return state, true, nil
}

// Start verifies and starts an artifact only when no live process is already
// recorded. A stale record is atomically replaced; a live record never changes
// provider, version, or arguments behind the operator's back.
func (s *ManagedServiceSupervisor) Start(artifactPath string, artifact resourcedeployment.ServiceArtifact, args, env []string, workingDir string, limits *resourcedeployment.ProcessLimits) (ManagedServiceState, error) {
	return s.StartContext(context.Background(), artifactPath, artifact, args, env, workingDir, limits)
}

// StartContext preserves the supervisor ownership contract while honoring
// acquisition cancellation through final verification and immediately at spawn.
func (s *ManagedServiceSupervisor) StartContext(ctx context.Context, artifactPath string, artifact resourcedeployment.ServiceArtifact, args, env []string, workingDir string, limits *resourcedeployment.ProcessLimits) (ManagedServiceState, error) {
	launchPath, err := artifact.LaunchPath(artifactPath)
	if err != nil {
		return ManagedServiceState{}, err
	}
	return s.StartContextWithLauncher(ctx, artifactPath, artifact, launchPath, args, env, workingDir, limits)
}

// StartContextWithLauncher supervises a verified managed-service artifact
// through a resource-owner supplied launcher such as a private network
// namespace. The recorded artifact identity remains the service artifact;
// launcherPath is only the process boundary around that exact command.
func (s *ManagedServiceSupervisor) StartContextWithLauncher(ctx context.Context, artifactPath string, artifact resourcedeployment.ServiceArtifact, launcherPath string, launcherArgs, env []string, workingDir string, limits *resourcedeployment.ProcessLimits) (ManagedServiceState, error) {
	return s.startContextWithLauncher(ctx, artifactPath, artifact, launcherPath, launcherArgs, env, workingDir, limits, nil)
}

func (s *ManagedServiceSupervisor) startContextWithLauncher(ctx context.Context, artifactPath string, artifact resourcedeployment.ServiceArtifact, launcherPath string, launcherArgs, env []string, workingDir string, limits *resourcedeployment.ProcessLimits, selectedData *ManagedLaunchData) (ManagedServiceState, error) {
	if err := artifact.VerifyFileContext(ctx, artifactPath); err != nil {
		return ManagedServiceState{}, err
	}
	if !filepath.IsAbs(launcherPath) || strings.TrimSpace(launcherPath) == "" {
		return ManagedServiceState{}, errors.New("managed-service launcher must be an absolute executable path")
	}
	for _, arg := range launcherArgs {
		if strings.ContainsRune(arg, '\x00') {
			return ManagedServiceState{}, errors.New("managed-service launcher arguments contain a NUL byte")
		}
	}
	launchPath, err := artifact.LaunchPath(artifactPath)
	if err != nil {
		return ManagedServiceState{}, err
	}
	if strings.TrimSpace(managedServiceEnvValues(env)["VROOLI_MANAGED_SERVICE_RUN_AS_USER"]) != "" && launcherPath != launchPath {
		return ManagedServiceState{}, errors.New("managed-service launcher cannot wrap a run-as-user service")
	}
	existing, running, err := s.Status()
	if err != nil {
		return ManagedServiceState{}, fmt.Errorf("read managed-service state: %w", err)
	}
	if running {
		return existing, nil
	}
	var entryDigest string
	if runtime.GOOS == "linux" && strings.EqualFold(strings.TrimSpace(artifact.Layout), "dir") &&
		launcherPath == launchPath && strings.TrimSpace(managedServiceEnvValues(env)["VROOLI_MANAGED_SERVICE_RUN_AS_USER"]) == "" {
		// With a script entry, /proc/PID/exe refers to the interpreter rather
		// than the entry file. Only native ELF entries support this proof.
		if executable, elfErr := elf.Open(launchPath); elfErr == nil {
			_ = executable.Close()
			entryDigest, err = binaryfetch.FileDigestContext(ctx, launchPath)
			if err != nil {
				return ManagedServiceState{}, fmt.Errorf("fingerprint managed-service directory entry: %w", err)
			}
		}
	}
	if existing.InitialLaunch != nil {
		if err := s.stopManagedInitialServing(ctx, existing); err != nil {
			return ManagedServiceState{}, err
		}
	}
	if existing.UpdateLaunch != nil {
		// A dead root can leave a native unit or descendants behind. Retire the
		// exact recorded owner before replacing its canonical serving record.
		if err := s.stopManagedUpdateServing(ctx, existing); err != nil {
			return ManagedServiceState{}, fmt.Errorf("retire prior native managed-service owner before start: %w", err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(s.logPath), tuning.PermPrivateDir); err != nil {
		return ManagedServiceState{}, fmt.Errorf("create managed-service log directory: %w", err)
	}
	logFile, err := os.OpenFile(s.logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, tuning.PermSecret)
	if err != nil {
		return ManagedServiceState{}, fmt.Errorf("open managed-service log: %w", err)
	}
	defer logFile.Close()

	ownershipToken, err := newManagedServiceToken()
	if err != nil {
		return ManagedServiceState{}, err
	}
	cmd := shell.NewCommand(launcherPath, launcherArgs...)
	if userName := strings.TrimSpace(managedServiceEnvValues(env)["VROOLI_MANAGED_SERVICE_RUN_AS_USER"]); userName != "" && os.Geteuid() == 0 {
		cmd = managedServiceRunAsCommand("runuser", userName, launcherPath, launcherArgs, env)
	}
	cmd.Env = values.SetEnv(detachedResourceEnvironment(env), managedServiceOwnershipTokenEnv, ownershipToken)
	if strings.EqualFold(strings.TrimSpace(artifact.Layout), "dir") {
		cmd.Dir = artifactPath
	} else {
		cmd.Dir = workingDir
	}
	if s.consoleInput {
		console, err := prepareManagedConsole(filepath.Dir(s.statePath))
		if err != nil {
			return ManagedServiceState{}, err
		}
		defer console.Close()
		cmd.Stdin = console
	}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := platform.ConfigureCommand(cmd, platform.ProcessOptions{Detached: true}); err != nil {
		return ManagedServiceState{}, err
	}
	if err := ctx.Err(); err != nil {
		return ManagedServiceState{}, err
	}
	// The process is held before the artifact (or its launcher) executes, so
	// limits and scope placement cover everything it will ever fork. A
	// launcher such as rootlesskit re-executes itself at once; placing it
	// after it runs would leave that child in the caller's scope.
	held, err := platform.StartHeld(cmd, s.start)
	if err != nil {
		return ManagedServiceState{}, fmt.Errorf("start managed-service artifact: %w", err)
	}
	abandon := func() {
		held.Abort()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	incarnation, err := process.Incarnation(cmd.Process.Pid)
	if err != nil || incarnation == "" {
		// cmd still holds the native process handle; do not signal a bare PID
		// after a failed identity read or permit an unidentifiable launch.
		abandon()
		return ManagedServiceState{}, fmt.Errorf("identify managed-service launch incarnation: %w", err)
	}
	if err := applyManagedServiceProcessLimits(cmd.Process.Pid, limits); err != nil {
		abandon()
		return ManagedServiceState{}, fmt.Errorf("apply managed-service process limits: %w", err)
	}
	if s.place != nil {
		if err := s.place(cmd.Process.Pid); err != nil {
			if s.verifyPlacement != nil {
				abandon()
				return ManagedServiceState{}, fmt.Errorf("managed-service placement failed; refusing caller-bound recovery: %w", err)
			}
			fmt.Fprintf(logFile, "%s warning: service not placed in its own scope, staying in the caller's: %v\n", s.now().UTC().Format(time.RFC3339), err)
		}
	}
	if s.verifyPlacement != nil {
		if err := s.verifyPlacement(cmd.Process.Pid); err != nil {
			abandon()
			return ManagedServiceState{}, fmt.Errorf("managed-service dedicated scope is unverified; refusing caller-bound recovery: %w", err)
		}
	}
	if err := held.Release(); err != nil {
		abandon()
		return ManagedServiceState{}, fmt.Errorf("execute held managed-service artifact: %w", err)
	}
	if entryDigest != "" {
		if err := awaitManagedServiceDirectoryEntry(ctx, cmd.Process.Pid, incarnation, launchPath, entryDigest); err != nil {
			abandon()
			return ManagedServiceState{}, err
		}
		if err := artifact.VerifyFileContext(ctx, artifactPath); err != nil {
			abandon()
			return ManagedServiceState{}, fmt.Errorf("verify directory runtime after launch: %w", err)
		}
	}
	instanceID := existing.InstanceID
	if instanceID == "" {
		instanceID, err = newManagedServiceInstanceID()
		if err != nil {
			_ = s.terminate(cmd.Process.Pid)
			return ManagedServiceState{}, err
		}
	}
	artifactDigest := strings.ToLower(strings.TrimSpace(artifact.SHA256))
	if artifactDigest == "" {
		artifactDigest, err = binaryfetch.FileDigestContext(ctx, launchPath)
		if err != nil {
			_ = s.terminate(cmd.Process.Pid)
			return ManagedServiceState{}, fmt.Errorf("fingerprint managed-service artifact: %w", err)
		}
	}
	state := ManagedServiceState{
		SelectedData:            selectedData,
		InstanceID:              instanceID,
		OwnershipTokenHash:      managedServiceTokenHash(ownershipToken),
		PID:                     cmd.Process.Pid,
		Incarnation:             incarnation,
		ArtifactPath:            artifactPath,
		ArtifactSHA256:          artifactDigest,
		EntryExecutableSHA256:   entryDigest,
		ArtifactVersion:         artifact.Version,
		PreviousArtifactSHA256:  existing.ArtifactSHA256,
		PreviousArtifactVersion: existing.ArtifactVersion,
		StartedAt:               s.now().UTC(),
	}
	// The service intentionally outlives the short-lived control CLI.
	_ = cmd.Process.Release()
	if err := s.writeState(state); err != nil {
		_ = s.terminate(state.PID)
		return ManagedServiceState{}, fmt.Errorf("persist managed-service state: %w", err)
	}
	return state, nil
}

// Stop asks the process to exit with the historical graceful termination
// request and waits until the caller's deadline. If the process is still alive
// at that bounded deadline, it escalates to forceful termination and retains
// the state record unless the process is observed stopped.
func (s *ManagedServiceSupervisor) Stop(ctx context.Context) error {
	return s.stop(ctx, nil)
}

// StopWithSignal uses the manifest-selected first shutdown request. The
// supervisor owns escalation and durable state reconciliation; callers never
// need to decide whether a timeout means "stopped".
func (s *ManagedServiceSupervisor) StopWithSignal(ctx context.Context, signal os.Signal) error {
	return s.stop(ctx, signal)
}

func (s *ManagedServiceSupervisor) stop(ctx context.Context, signal os.Signal) error {
	stored, readErr := s.readState()
	if readErr == nil && stored.InitialLaunch != nil {
		return s.stopManagedInitialServing(ctx, stored)
	}
	if readErr == nil && stored.UpdateLaunch != nil {
		return s.stopManagedUpdateServing(ctx, stored)
	}
	state, running, err := s.Status()
	if err != nil {
		return fmt.Errorf("read managed-service state: %w", err)
	}
	if !running {
		return nil
	}
	if signal != nil {
		if err := s.signal(state.PID, signal); err != nil {
			return fmt.Errorf("stop managed-service process: %w", err)
		}
	} else if err := s.terminate(state.PID); err != nil {
		return fmt.Errorf("stop managed-service process: %w", err)
	}
	ticker := time.NewTicker(tuning.FastPersistenceRetryInterval())
	defer ticker.Stop()
	for s.isRunning(state.PID) {
		select {
		case <-ctx.Done():
			if !s.isRunning(state.PID) {
				break
			}
			if err := s.forceStop(state.PID); err != nil && s.isRunning(state.PID) {
				return fmt.Errorf("wait for managed-service shutdown: %w; forceful escalation failed: %v", ctx.Err(), err)
			}
			forceCtx, forceCancel := context.WithTimeout(context.Background(), tuning.ManagedServiceForceStopTimeout())
			forceErr := s.waitUntilStopped(forceCtx, state.PID)
			forceCancel()
			if forceErr != nil {
				return fmt.Errorf("wait for managed-service shutdown: %w; process remained alive after forceful escalation: %v", ctx.Err(), forceErr)
			}
			break
		case <-ticker.C:
		}
		if !s.isRunning(state.PID) {
			break
		}
	}
	now := s.now().UTC()
	state.PID = 0
	state.StoppedAt = &now
	if err := s.writeState(state); err != nil {
		return fmt.Errorf("persist stopped managed-service state: %w", err)
	}
	return nil
}

func (s *ManagedServiceSupervisor) waitUntilStopped(ctx context.Context, pid int) error {
	ticker := time.NewTicker(tuning.FastPersistenceRetryInterval())
	defer ticker.Stop()
	for s.isRunning(pid) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return nil
}

func (s *ManagedServiceSupervisor) Logs(out io.Writer) error {
	return s.LogsTail(out, 200)
}
