package resources

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/cli-core/cliutil"
	resourceenv "github.com/vrooli/vrooli/internal/resources/env"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/credentialauthority"

	activitynetwork "github.com/vrooli/vrooli/internal/resources/activitynetwork"

	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/securestore"
	"github.com/vrooli/vrooli/internal/tuning"

	valuehelpers "github.com/vrooli/vrooli/internal/values"

	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// managedServiceActivityNetworkLaunch classifies a supervisor-verified live
// process against the manifest's current launcher contract. Supervisor.Status
// has already established the recorded incarnation and ownership token; this
// function adds exact executable/argv and RootlessKit-child proof.
func managedServiceActivityNetworkLaunch(ctx context.Context, controller *Controller, manifest ResourceManifest, state ManagedServiceState) (activityNetworkLaunchKind, error) {
	rootlesskit, err := exec.LookPath("rootlesskit")
	if err != nil {
		return activityNetworkLaunchUnknown, fmt.Errorf("resolve RootlessKit launcher: %w", err)
	}
	if !filepath.IsAbs(rootlesskit) {
		rootlesskit, err = filepath.Abs(rootlesskit)
		if err != nil {
			return activityNetworkLaunchUnknown, err
		}
	}
	executable, err := platform.ProcessExecutablePath(state.PID)
	if err != nil {
		return activityNetworkLaunchUnknown, fmt.Errorf("read managed-service launcher executable: %w", err)
	}
	commandLine, err := platform.ProcessCommandLine(state.PID)
	if err != nil {
		return activityNetworkLaunchUnknown, fmt.Errorf("read managed-service launcher argv: %w", err)
	}
	artifact, err := managedServiceArtifactForLaunch(ctx, controller, manifest, state.ArtifactPath)
	if err != nil {
		return activityNetworkLaunchUnknown, fmt.Errorf("resolve recorded service artifact launch path: %w", err)
	}
	servicePath, err := artifact.LaunchPath(state.ArtifactPath)
	if err != nil {
		return activityNetworkLaunchUnknown, err
	}
	env, err := managedServiceRuntimeEnvironment(ctx, controller, manifest, state.ArtifactPath, artifact)
	if err != nil {
		return activityNetworkLaunchUnknown, fmt.Errorf("resolve managed-service launch environment: %w", err)
	}
	serviceArgs, err := managedServiceLaunchArguments(ctx, manifest, env)
	if err != nil {
		return activityNetworkLaunchUnknown, err
	}
	for _, arg := range serviceArgs {
		if strings.Contains(arg, "${") {
			return activityNetworkLaunchUnknown, fmt.Errorf("activity-network launcher argv contains an environment template; exact owner classification is unavailable")
		}
	}
	stateDir := filepath.Join(os.TempDir(), "vra-"+manifest.Name)
	rootlessArgs, err := activitynetwork.RootlessKitArgs(activitynetwork.Config{
		StateDir: stateDir, ChildCommand: append([]string{servicePath}, serviceArgs...), UID: os.Getuid(), GID: os.Getgid(),
	})
	if err != nil {
		return activityNetworkLaunchUnknown, fmt.Errorf("resolve declared RootlessKit launch arguments: %w", err)
	}
	var childPID, childParentPID int
	var childExecutable, childCommandLine string
	if filepath.Clean(strings.TrimSuffix(executable, " (deleted)")) == filepath.Clean(rootlesskit) {
		childPID, err = activitynetwork.ResolveChildPID(stateDir, servicePath, 4)
		if err != nil {
			return activityNetworkLaunchUnknown, err
		}
		childParentPID = cliutil.ProcessParent(childPID)
		childExecutable, err = platform.ProcessExecutablePath(childPID)
		if err != nil {
			return activityNetworkLaunchUnknown, fmt.Errorf("read RootlessKit child executable: %w", err)
		}
		childCommandLine, err = platform.ProcessCommandLine(childPID)
		if err != nil {
			return activityNetworkLaunchUnknown, fmt.Errorf("read RootlessKit child argv: %w", err)
		}
	}
	return classifyActivityNetworkLaunch(activityNetworkLaunchFacts{
		PID: state.PID, Executable: executable, CommandLine: commandLine,
		RootlessKitPath: rootlesskit, RootlessKitArgs: rootlessArgs,
		ArtifactPath: servicePath, StateDir: stateDir,
		ChildPID: childPID, ChildParentPID: childParentPID, ChildAncestorPID: state.PID,
		ChildExecutable: childExecutable, ChildCommandLine: childCommandLine, ChildArgs: serviceArgs,
		LegacyServiceArg: serviceArgs,
	})
}

func migrateLegacyActivityNetworkOwner(ctx context.Context, controller *Controller, manifest ResourceManifest, supervisor *ManagedServiceSupervisor, state ManagedServiceState) error {
	return migrateLegacyActivityNetworkOwnerWith(
		func() error {
			current, running, err := supervisor.Status()
			if err != nil || !running || !sameManagedServiceOwner(state, current) {
				return fmt.Errorf("legacy managed-service owner changed before migration: running=%t err=%v", running, err)
			}
			kind, err := managedServiceActivityNetworkLaunch(ctx, controller, manifest, current)
			if err != nil || kind != activityNetworkLaunchLegacyDirect {
				return fmt.Errorf("legacy launch contract changed before migration: kind=%d err=%v", kind, err)
			}
			if err := drainActivityEdgeForRestart(ctx, manifest, state.PID); err != nil {
				return err
			}
			current, running, err = supervisor.Status()
			if err != nil || !running || !sameManagedServiceOwner(state, current) {
				return fmt.Errorf("legacy managed-service owner changed after edge drain: running=%t err=%v", running, err)
			}
			return nil
		},
		func() error {
			stopCtx, cancel := managedServiceStopContext(ctx, manifest)
			defer cancel()
			if err := stopManagedService(stopCtx, manifest, supervisor); err != nil {
				return err
			}
			current, running, err := supervisor.Status()
			if err != nil || running || current.InstanceID != state.InstanceID {
				return fmt.Errorf("verified legacy owner did not stop cleanly: running=%t instance=%q err=%v", running, current.InstanceID, err)
			}
			return nil
		},
	)
}

func sameManagedServiceOwner(expected, actual ManagedServiceState) bool {
	return expected.PID == actual.PID && expected.Incarnation == actual.Incarnation &&
		expected.InstanceID == actual.InstanceID && expected.OwnershipTokenHash == actual.OwnershipTokenHash
}

func migrateLegacyActivityNetworkOwnerWith(drainEdge, stopBackend func() error) error {
	if drainEdge == nil || stopBackend == nil {
		return fmt.Errorf("legacy activity-network migration requires edge drain and backend stop owners")
	}
	if err := drainEdge(); err != nil {
		return fmt.Errorf("drain activity edge before legacy launch migration: %w", err)
	}
	if err := stopBackend(); err != nil {
		return fmt.Errorf("stop verified legacy owner before RootlessKit migration: %w", err)
	}
	return nil
}

// managedServiceRuntimeEnvironment is shared by service launch and import
// qualification. It resolves the declared closure without writing service
// configuration, credentials, bootstrap state or model data.
func managedServiceRuntimeEnvironment(ctx context.Context, controller *Controller, manifest ResourceManifest, path string, artifact resourcedeployment.ServiceArtifact) ([]string, error) {
	env := resourceEnvForResource(controller.Root, controller.Home, manifest.Name)
	// Managed services receive credentials only from Credential Authority.
	// Resolve them here, at the supervised-child boundary, so config rendering
	// and the child process use the same authoritative value.
	credentials, err := resourceenv.ResolveCredentialValues(manifest)
	if err != nil {
		return nil, fmt.Errorf("resolve managed-service credentials: %w", err)
	}
	resolved := managedServiceEnvValues(env)
	resourceenv.ApplyServicePassword(manifest, resolved["RESOURCE_DATA_DIR"], resolved["RESOURCE_CREDENTIAL_DIR"], &credentials)
	for key, value := range credentials.Values {
		env = valuehelpers.SetEnv(env, key, value)
	}
	if manifest.ManagedService != nil && strings.TrimSpace(manifest.ManagedService.RunAsUser) != "" {
		env = valuehelpers.SetEnv(env, "VROOLI_MANAGED_SERVICE_RUN_AS_USER", strings.TrimSpace(manifest.ManagedService.RunAsUser))
	}
	// Expose only the verified artifact directory to the supervised process.
	// Resources such as Ollama ship a native executable alongside runtime
	// libraries; the manifest may point the service at that sibling directory
	// without discovering arbitrary host binaries.
	env = valuehelpers.SetEnv(env, "VROOLI_MANAGED_SERVICE_ARTIFACT", path)
	artifactRoot := filepath.Dir(path)
	if strings.EqualFold(strings.TrimSpace(artifact.Layout), "dir") {
		artifactRoot = path
	}
	env = valuehelpers.SetEnv(env, "RESOURCE_ARTIFACT_DIR", artifactRoot)
	acquisitionEnv, err := acquisitionTargetRuntimeEnv(ctx, controller, manifest, artifactRoot)
	if err != nil {
		return nil, err
	}
	for key, value := range acquisitionEnv {
		env = valuehelpers.SetEnv(env, key, value)
	}
	for _, port := range manifest.Ports {
		portValue := manifestpkg.RuntimePortValue(manifest, port)
		if portValue > 0 {
			env = valuehelpers.SetEnv(env, resourcedeployment.ServicePortEnvironmentName(port.Name), fmt.Sprintf("%d", portValue))
		}
	}
	for key, value := range manifestpkg.ServiceEnvironment(manifest) {
		env = valuehelpers.SetEnv(env, key, value)
	}
	env = renderManagedServiceEnvironment(env, manifestpkg.ServiceEnvironment(manifest))
	if strings.TrimSpace(manifest.ManagedService.EnvironmentFile) != "" {
		fileEnv, err := readManagedServiceEnvironmentFile(manifest.ManagedService.EnvironmentFile, env)
		if err != nil {
			return nil, err
		}
		for key, value := range fileEnv {
			env = valuehelpers.SetEnv(env, key, value)
		}
	}
	env, err = managedServiceBackendEnvironment(ctx, manifest, env)
	if err != nil {
		return nil, err
	}
	return managedServiceTempEnvironment(manifest, env)
}

// Resolve cache-backed scratch space after the final backend has overridden
// artifact defaults. Kokoro serializes device-bound voice tensors in TMPDIR.
// A CPU worker must never load a preceding CUDA worker's temporary copy.
func managedServiceTempEnvironment(manifest ResourceManifest, env []string) ([]string, error) {
	template := managedServiceTempTemplate(manifest)
	if template == "" {
		return env, nil
	}
	values := managedServiceEnvValues(env)
	path := renderManagedServiceValue(template, values)
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.Contains(path, "${") ||
		filepath.Dir(path) != values["RESOURCE_CACHE_DIR"] {
		return nil, fmt.Errorf("invalid %s cache-backed TMPDIR %q", manifest.Name, path)
	}
	return valuehelpers.SetEnv(env, "TMPDIR", path), nil
}

func managedServiceTempTemplate(manifest ResourceManifest) string {
	if manifest.ManagedService != nil {
		if path := manifestpkg.ServiceEnvironment(manifest)["TMPDIR"]; strings.HasPrefix(path, "${RESOURCE_CACHE_DIR}/") {
			return path
		}
	}
	return ""
}

// Python silently falls back to the shared system temp directory when its
// configured location is absent or unwritable. Check it before draining the
// old worker and again at launch, never during status or environment reads.
func prepareManagedServiceTemp(manifest ResourceManifest, env []string) error {
	if managedServiceTempTemplate(manifest) == "" {
		return nil
	}
	dir := managedServiceEnvValues(env)["TMPDIR"]
	if err := config.EnsurePrivateDirectory(dir, config.PrivatePathPolicy{}); err != nil {
		return fmt.Errorf("prepare %s private TMPDIR: %w", manifest.Name, err)
	}
	probe, err := os.CreateTemp(dir, ".writable-*")
	if err != nil {
		return fmt.Errorf("check %s private TMPDIR: %w", manifest.Name, err)
	}
	if err := probe.Close(); err != nil {
		_ = os.Remove(probe.Name())
		return err
	}
	return os.Remove(probe.Name())
}

func (d managedServiceDriver) startPrivateAt(ctx context.Context, controller *Controller, manifest ResourceManifest, supervisor *ManagedServiceSupervisor, path string) error {
	return d.startPrivateAtWithConnectorLock(ctx, controller, manifest, supervisor, path, false)
}

func (d managedServiceDriver) startPrivateAtWithConnectorLock(ctx context.Context, controller *Controller, manifest ResourceManifest, supervisor *ManagedServiceSupervisor, path string, connectorLockHeld bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if manifest.Name == openRGBResourceName {
		return ErrOpenRGBPreExecWitnessUnavailable
	}
	if err := verifyManagedServiceDataGroupAvailability(ctx, manifest); err != nil {
		return err
	}
	if err := d.verifyArtifactAt(ctx, controller, manifest, path); err != nil {
		return err
	}
	artifact, err := managedServiceArtifactForLaunch(ctx, controller, manifest, path)
	if err != nil {
		return err
	}
	if err := ensureGeneratedBootstrapPassword(controller, manifest); err != nil {
		return err
	}
	env, err := managedServiceRuntimeEnvironment(ctx, controller, manifest, path, artifact)
	if err != nil {
		return err
	}
	if err := prepareManagedServiceTemp(manifest, env); err != nil {
		return err
	}
	if err := ensureManagedServiceRunAsUser(ctx, manifest, env, path); err != nil {
		return err
	}
	if err := writeManagedServiceConfig(controller, manifest, env); err != nil {
		return err
	}
	if !connectorLockHeld {
		releaseConnector, err := acquireCloudflareConnectorLaunchLock(ctx, manifest)
		if err != nil {
			return fmt.Errorf("acquire cloudflare connector launch lock: %w", err)
		}
		defer releaseConnector()
	}
	credentialFiles, err := materializeManagedServiceCredentialFiles(manifest, env)
	if err != nil {
		return err
	}
	cleanupCredentials := func() {
		for _, path := range credentialFiles {
			_ = os.Remove(path)
		}
	}
	if err := runManagedServiceBootstrap(ctx, controller, manifest, path, env); err != nil {
		cleanupCredentials()
		return err
	}
	arguments, err := managedServiceLaunchArguments(ctx, manifest, env)
	if err != nil {
		cleanupCredentials()
		return err
	}
	selectedData, releaseData, err := verifyWhisperLaunchData(ctx, controller, manifest, env, arguments)
	defer releaseData()
	if err != nil {
		cleanupCredentials()
		return err
	}
	launchPath, err := artifact.LaunchPath(path)
	if err != nil {
		cleanupCredentials()
		return err
	}
	if manifest.ManagedService.UpdatePolicy != nil && runtime.GOOS == "linux" {
		supervisor.verifyPlacement = func(pid int) error {
			scope, err := platform.ProcessScope(pid)
			if err != nil {
				return err
			}
			if filepath.Base(scope) != resourceServiceScopeName(manifest.Name, "service")+".scope" || filepath.Base(filepath.Dir(scope)) != platform.ServicesSlice {
				return fmt.Errorf("process is outside the enrolled resource service scope")
			}
			return nil
		}
	}
	supervisor.consoleInput = manifest.Name == pumpkinResourceName
	workingDir := filepath.Dir(path)
	if manifest.ManagedService.WorkingDirectory == "config" {
		workingDir = managedServiceEnvValues(env)["RESOURCE_CONFIG_DIR"]
	}
	if manifest.ActivityNetwork != nil && runtime.GOOS == "linux" {
		launcher, launcherArgs, wrappedEnv, launchErr := privateActivityNetworkLaunch(manifest, launchPath, arguments, env)
		if launchErr != nil {
			cleanupCredentials()
			return launchErr
		}
		_, err = supervisor.startContextWithLauncher(ctx, path, artifact, launcher, launcherArgs, wrappedEnv, workingDir, manifest.ManagedService.ProcessLimits, selectedData)
	} else {
		_, err = supervisor.startContextWithLauncher(ctx, path, artifact, launchPath, arguments, env, workingDir, manifest.ManagedService.ProcessLimits, selectedData)
	}
	if err != nil {
		cleanupCredentials()
	}
	return err
}

func managedServiceLaunchArguments(ctx context.Context, manifest ResourceManifest, env []string) ([]string, error) {
	backend, err := managedServiceBackendArguments(ctx, manifest)
	if err != nil {
		return nil, fmt.Errorf("resolve managed-service backend arguments: %w", err)
	}
	args := renderManagedServiceValues(manifest.ManagedService.ArgumentsFor(runtime.GOOS, runtime.GOARCH), env)
	return append(args, renderManagedServiceValues(backend, env)...), nil
}

func privateActivityNetworkLaunch(manifest ResourceManifest, servicePath string, serviceArgs, env []string) (string, []string, []string, error) {
	if manifest.ActivityNetwork == nil || manifest.ManagedService == nil || manifest.ManagedService.RunAsUser != "" {
		return "", nil, nil, fmt.Errorf("%s has no compatible private activity network launch contract", manifest.Name)
	}
	if _, err := exec.LookPath("slirp4netns"); err != nil {
		return "", nil, nil, fmt.Errorf("%s private activity network requires slirp4netns: %w", manifest.Name, err)
	}
	rootlesskit, err := exec.LookPath("rootlesskit")
	if err != nil {
		return "", nil, nil, fmt.Errorf("%s private activity network requires rootlesskit: %w", manifest.Name, err)
	}
	if !filepath.IsAbs(rootlesskit) {
		rootlesskit, err = filepath.Abs(rootlesskit)
		if err != nil {
			return "", nil, nil, err
		}
	}
	stateDir := filepath.Join(os.TempDir(), "vra-"+manifest.Name)
	if err := prepareActivityNetworkStateDir(stateDir); err != nil {
		return "", nil, nil, err
	}
	resourceStateDir := strings.TrimSpace(managedServiceEnvValues(env)["RESOURCE_STATE_DIR"])
	if !filepath.IsAbs(resourceStateDir) {
		return "", nil, nil, fmt.Errorf("%s activity network requires an absolute RESOURCE_STATE_DIR", manifest.Name)
	}
	helperDir := filepath.Join(resourceStateDir, "activity-network-helpers")
	uid, gid := os.Getuid(), os.Getgid()
	if err := activitynetwork.PrepareSingleIDMapHelpers(helperDir, uid, gid); err != nil {
		return "", nil, nil, err
	}
	child := append([]string{servicePath}, serviceArgs...)
	args, err := activitynetwork.RootlessKitArgs(activitynetwork.Config{
		StateDir: stateDir, PublishEdge: false,
		ChildCommand: child, UID: uid, GID: gid,
	})
	if err != nil {
		return "", nil, nil, err
	}
	basePath := strings.TrimSpace(managedServiceEnvValues(env)["PATH"])
	if basePath == "" {
		basePath = os.Getenv("PATH")
	}
	pathValue := helperDir + string(os.PathListSeparator) + basePath
	wrappedEnv := valuehelpers.SetEnv(env, "PATH", pathValue)
	return rootlesskit, args, wrappedEnv, nil
}

func prepareActivityNetworkStateDir(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return fmt.Errorf("activity network state directory must be an absolute clean path")
	}
	if err := os.MkdirAll(path, 0o700); err != nil {
		return fmt.Errorf("create private activity network state directory: %w", err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("activity network state path is not a private directory")
	}
	if err := os.Chmod(path, 0o700); err != nil {
		return err
	}
	return nil
}

// materializeManagedServiceCredentialFiles is the only managed-service path
// that reads a credential value. It writes an authority field to a short-lived
// runtime file, never to env or argv, and replaces files atomically so a stale
// token cannot be observed halfway through a restart.
func materializeManagedServiceCredentialFiles(manifest ResourceManifest, env []string) ([]string, error) {
	if err := guardCloudflareConnectorRotation(manifest); err != nil {
		return nil, err
	}
	if manifest.ManagedService == nil || len(manifest.ManagedService.CredentialFiles) == 0 {
		return nil, nil
	}
	values := managedServiceEnvValues(env)
	root := strings.TrimSpace(values["RESOURCE_STATE_DIR"])
	if root == "" {
		return nil, fmt.Errorf("managed-service credential files require RESOURCE_STATE_DIR")
	}
	if err := os.MkdirAll(root, tuning.PermPrivateDir); err != nil {
		return nil, fmt.Errorf("create managed-service credential runtime directory: %w", err)
	}
	authority, err := credentialauthority.DefaultAuthority()
	if err != nil {
		return nil, fmt.Errorf("managed-service credential authority unavailable: %w", err)
	}
	paths := make([]string, 0, len(manifest.ManagedService.CredentialFiles))
	cleanup := func() {
		for _, path := range paths {
			_ = os.Remove(path)
		}
	}
	for _, declaration := range manifest.ManagedService.CredentialFiles {
		identity, err := credentialauthority.ParseIdentity(declaration.LogicalID)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("managed-service credential file identity: %w", err)
		}
		field := declaration.Field
		if strings.TrimSpace(field) == "" {
			field = managedUpdateCredentialDefaultField
		}
		value, err := authority.Resolve(identity, field)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("managed-service credential %s:%s unavailable: %w", declaration.LogicalID, field, err)
		}
		relative := filepath.Clean(filepath.FromSlash(strings.TrimSpace(declaration.Path)))
		if relative == "." || relative == ".." || filepath.IsAbs(declaration.Path) || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			cleanup()
			return nil, fmt.Errorf("managed-service credential file path must remain under RESOURCE_STATE_DIR")
		}
		destination := filepath.Join(root, relative)
		if err := os.MkdirAll(filepath.Dir(destination), tuning.PermPrivateDir); err != nil {
			cleanup()
			return nil, fmt.Errorf("create managed-service credential directory: %w", err)
		}
		if err := config.WriteOwnedFileAtomic(destination, []byte(value+"\n"), tuning.PermSecret); err != nil {
			cleanup()
			return nil, fmt.Errorf("install managed-service credential file: %w", err)
		}
		if err := securestore.RestrictCredentialFile(destination); err != nil {
			cleanup()
			return nil, fmt.Errorf("restrict managed-service credential file: %w", err)
		}
		paths = append(paths, destination)
	}
	return paths, nil
}

// readManagedServiceEnvironmentFile reads a resource-owned state file without
// invoking a shell. It is intentionally a small KEY=VALUE format: comments and
// blank lines are ignored, keys must be ordinary environment names, and the
// file is resolved beneath RESOURCE_DATA_DIR.
func readManagedServiceEnvironmentFile(relativePath string, env []string) (map[string]string, error) {
	clean := filepath.Clean(strings.TrimSpace(relativePath))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || filepath.IsAbs(relativePath) {
		return nil, fmt.Errorf("managed-service environment file must remain under RESOURCE_DATA_DIR")
	}
	values := managedServiceEnvValues(env)
	root := strings.TrimSpace(values["RESOURCE_DATA_DIR"])
	if root == "" {
		return nil, fmt.Errorf("managed-service environment file requires RESOURCE_DATA_DIR")
	}
	path := filepath.Join(root, clean)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		// The file is an optional resource-owned override. A fresh install may
		// legitimately have no override yet; the manifest environment remains
		// authoritative until an operator writes this file.
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read managed-service environment file: %w", err)
	}
	result := make(map[string]string)
	for lineNumber, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || !validManagedServiceEnvironmentKey(key) || strings.ContainsRune(value, '\x00') {
			return nil, fmt.Errorf("invalid managed-service environment file entry on line %d", lineNumber+1)
		}
		result[key] = value
	}
	return result, nil
}

func validManagedServiceEnvironmentKey(key string) bool {
	for index, r := range key {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9' && index > 0) || (r == '_' && index > 0) {
			continue
		}
		return false
	}
	return key != ""
}
