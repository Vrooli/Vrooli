package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/process"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

func (d managedServiceDriver) verifyArtifactAt(ctx context.Context, controller *Controller, manifest ResourceManifest, path string) error {
	artifact, err := managedServiceArtifactForLaunch(ctx, controller, manifest, path)
	if err != nil {
		return err
	}
	if strings.EqualFold(artifact.Verification, "host-tool") {
		choice, selected, err := controller.ManagedServiceSource(ctx, manifest.Name)
		if err != nil {
			return err
		}
		if !selected || choice.Mode != "host" || choice.Executable != path {
			return fmt.Errorf("resource %s adopted host executable identity is not selected", manifest.Name)
		}
		actual, err := managedFileSHA256(path)
		if err != nil {
			return err
		}
		if actual != choice.SHA256 {
			return fmt.Errorf("resource %s adopted executable changed after source selection", manifest.Name)
		}
		return nil
	}
	return verifyStagedServiceArtifact(ctx, manifest.Name, path, artifact)
}

// runDiscovered accepts only an explicit executable candidate, verifies it
// against the manifest digest and version, then launches it under Vrooli's
// supervisor with Vrooli-owned configuration and state. It never discovers or
// adopts a running endpoint.
func (d managedServiceDriver) runDiscovered(ctx context.Context, controller *Controller, item Resource, manifest ResourceManifest, action string, args []string) error {
	if manifest.Name == openRGBResourceName && (action == brokerTransportStart || action == brokerTransportRestart) {
		return ErrOpenRGBPreExecWitnessUnavailable
	}
	path, err := managedDiscoveredExecutable(args)
	if err != nil {
		return managedServiceDriverError(item.Name, action, "Provider", err)
	}
	supervisor, _, err := managedServiceSupervisorFor(manifest.Name)
	if err != nil {
		return err
	}
	running := false
	if action == "start" {
		_, running, err = supervisor.Status()
		if err != nil {
			return fmt.Errorf("reconcile managed-discovered ownership before start: %w", err)
		}
	}
	if action == brokerTransportRestart {
		stopCtx, cancel := managedServiceStopContext(ctx, manifest)
		err = stopManagedService(stopCtx, manifest, supervisor)
		cancel()
		if err != nil {
			return err
		}
		running = false
	}
	if !running {
		if err := d.verifyArtifactAt(ctx, controller, manifest, path); err != nil {
			return managedServiceDriverError(item.Name, action, "Provider", err)
		}
		if err := verifyManagedDiscoveredVersion(ctx, path, manifest.ManagedService.Artifact.Version); err != nil {
			return managedServiceDriverError(item.Name, action, "Provider", err)
		}
		if err := ensureManagedServicePortsAvailable(manifest); err != nil {
			return err
		}
		if err := d.startPrivateAt(ctx, controller, manifest, supervisor, path); err != nil {
			return err
		}
	}
	if err := d.bootstrapPrivate(ctx, manifest, supervisor); err != nil {
		return err
	}
	if err := waitForManagedServiceHealth(ctx, controller, manifest); err != nil {
		return err
	}
	return verifyManagedServiceRunning(supervisor)
}

func stopManagedService(ctx context.Context, manifest ResourceManifest, supervisor *ManagedServiceSupervisor) error {
	defer cleanupManagedServiceCredentialFiles(manifest)
	if manifest.ManagedService == nil || manifest.ManagedService.Shutdown == nil {
		return supervisor.Stop(ctx)
	}
	switch strings.ToLower(strings.TrimSpace(manifest.ManagedService.Shutdown.Signal)) {
	case resourcedeployment.ServiceShutdownTerminate:
		return supervisor.Stop(ctx)
	case resourcedeployment.ServiceShutdownInterrupt:
		return supervisor.StopWithSignal(ctx, os.Interrupt)
	default:
		return fmt.Errorf("managed-service %s has invalid shutdown signal %q", manifest.Name, manifest.ManagedService.Shutdown.Signal)
	}
}

func cleanupManagedServiceCredentialFiles(manifest ResourceManifest) {
	if manifest.ManagedService == nil || len(manifest.ManagedService.CredentialFiles) == 0 {
		return
	}
	paths, err := resourceStoragePaths(manifest.Name)
	if err != nil {
		return
	}
	for _, declaration := range manifest.ManagedService.CredentialFiles {
		relative := filepath.Clean(filepath.FromSlash(strings.TrimSpace(declaration.Path)))
		if relative == "." || relative == ".." || filepath.IsAbs(declaration.Path) || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			continue
		}
		_ = os.Remove(filepath.Join(paths.StateDir, relative))
	}
}

func managedDiscoveredExecutable(args []string) (string, error) {
	for index, arg := range args {
		value := ""
		if arg == "--executable" && index+1 < len(args) {
			value = args[index+1]
		}
		if candidate, ok := strings.CutPrefix(arg, "--executable="); ok {
			value = candidate
		}
		if strings.TrimSpace(value) == "" {
			continue
		}
		if !filepath.IsAbs(value) {
			return "", fmt.Errorf("managed-discovered executable path must be absolute")
		}
		path, err := filepath.Abs(value)
		if err != nil {
			return "", err
		}
		info, err := os.Stat(path)
		if err != nil {
			return "", fmt.Errorf("read discovered executable: %w", err)
		}
		if info.IsDir() || info.Mode()&tuning.PermExecuteMask == 0 {
			return "", fmt.Errorf("discovered executable is not executable")
		}
		return path, nil
	}
	return "", fmt.Errorf("managed-discovered provider requires --executable <absolute-path>")
}

func verifyManagedDiscoveredVersion(ctx context.Context, path, version string) error {
	if strings.TrimSpace(version) == "" {
		return fmt.Errorf("manifest artifact version is required")
	}
	output, err := shell.NewCommandContext(ctx, path, "--version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("run discovered executable version check: %w", err)
	}
	if !strings.Contains(string(output), version) {
		return fmt.Errorf("discovered executable version does not match required %s", version)
	}
	return nil
}

// ensureManagedServicePortsAvailable reserves each declared loopback port long
// enough to prove it is not already owned. This prevents a failed child from
// being mistaken for healthy by a different process that happens to serve the
// manifest health endpoint. The child is still verified by its ownership token
// after health succeeds, so this preflight is never the sole identity proof.
func ensureManagedServicePortsAvailable(manifest ResourceManifest) error {
	return ensureManagedServicePortsAvailableWithEdgeOwner(manifest, stableActivityEdgeOwnsPort)
}

func ensureManagedServicePortsAvailableWithEdgeOwner(manifest ResourceManifest, edgeOwnsPort func(ResourceManifest) bool) error {
	for _, port := range manifest.Ports {
		if port.Host <= 0 {
			continue
		}
		if manifest.ActivityNetwork != nil && port.Name == manifest.ActivityNetwork.EdgePortName && edgeOwnsPort != nil && edgeOwnsPort(manifest) {
			continue
		}
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port.Host)))
		if err != nil {
			return fmt.Errorf("managed-service port %s (%d) is already unavailable: %w", port.Name, port.Host, err)
		}
		if err := listener.Close(); err != nil {
			return fmt.Errorf("release managed-service port %s: %w", port.Name, err)
		}
	}
	return nil
}

func stableActivityEdgeOwnsPort(manifest ResourceManifest) bool {
	if manifest.ActivityNetwork == nil || !hasStableActivityEdge(manifest.Name) {
		return false
	}
	var edge *ResourceCompanion
	for i := range manifest.Companions {
		if manifest.Companions[i].Name == manifestpkg.ActivityEdgeCompanionName && manifest.Companions[i].Required {
			edge = &manifest.Companions[i]
			break
		}
	}
	if edge == nil {
		return false
	}
	dir, err := resolveCompanionDir(manifest.Name)
	if err != nil {
		return false
	}
	pid, ok := readCompanionPID(filepath.Join(dir, "activity-edge.pid"))
	if !ok || !process.IsPIDRunning(pid) || !sameNetworkNamespace(pid, os.Getpid()) {
		return false
	}
	bin, err := exec.LookPath(edge.Command)
	if err != nil || !activityEdgeProcessOwned(pid, bin, filepath.Join(dir, "activity-edge.control.sock"), edge.Args) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return activityedge.ControlSocketReady(ctx, filepath.Join(dir, "activity-edge.control.sock")) == nil
}

func verifyManagedServiceRunning(supervisor *ManagedServiceSupervisor) error {
	_, running, err := supervisor.Status()
	if err != nil {
		return fmt.Errorf("verify managed-service ownership after health: %w", err)
	}
	if !running {
		return fmt.Errorf("managed-service exited before it could be verified healthy")
	}
	return nil
}

func writeManagedServiceConfig(controller *Controller, manifest ResourceManifest, env []string) error {
	if manifest.ManagedService == nil || manifest.ManagedService.Config == nil {
		return nil
	}
	config := manifest.ManagedService.Config
	if err := config.Validate(); err != nil {
		return err
	}
	values := managedServiceEnvValues(env)
	// Keep CA references in the private config as environment references. The
	// supervised child receives the resolved value, while the config file must
	// never become a second persistent copy of a private key or API secret.
	for _, descriptor := range manifest.Credentials.Descriptors {
		if envName := strings.TrimSpace(descriptor.Env); envName != "" {
			delete(values, envName)
		}
	}
	root := values["RESOURCE_CONFIG_DIR"]
	if root == "" {
		return fmt.Errorf("managed-service config requires RESOURCE_CONFIG_DIR")
	}
	path := filepath.Join(root, filepath.FromSlash(config.Path))
	if rel, err := filepath.Rel(root, path); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("managed-service config path escapes resource config root")
	}
	if manifest.Name == "openrgb" {
		home := values["HOME"]
		if strings.TrimSpace(home) == "" {
			resolvedHome, homeErr := os.UserHomeDir()
			if homeErr != nil {
				return fmt.Errorf("resolve home directory for OpenRGB config isolation: %w", homeErr)
			}
			home = resolvedHome
		}
		if err := rejectOpenRGBAmbientConfigRoot(root, home); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), tuning.PermPrivateDir); err != nil {
		return err
	}
	if err := ensureManagedServiceConfigPath(root, path); err != nil {
		return err
	}
	resourceRoot := ""
	if controller != nil {
		resourceRoot = filepath.Join(controller.Root, "resources", manifest.Name)
	}
	content, err := managedServiceConfigContent(resourceRoot, config)
	if err != nil {
		return err
	}
	content = renderManagedServiceValue(content, values)
	if manifest.Name == "openrgb" {
		selected := []string(nil)
		if controller != nil {
			selected, _, err = controller.selectedOpenRGBDetectors(manifest)
			if err != nil {
				return fmt.Errorf("load machine-local OpenRGB detector selection: %w", err)
			}
		}
		content, err = mergeOpenRGBConfigWithSelection(path, content, selected)
		if err != nil {
			return err
		}
	}
	if manifest.Name == pumpkinResourceName {
		content, err = appendPumpkinPluginTrust(root, content)
		if err != nil {
			return fmt.Errorf("render Pumpkin plugin trust: %w", err)
		}
	}
	return atomicWriteManagedServiceConfig(path, []byte(content), tuning.PermSecret)
}

func ensureManagedServiceConfigPath(root, path string) error {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolve managed-service config root: %w", err)
	}
	pathAbs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve managed-service config path: %w", err)
	}
	if rel, err := filepath.Rel(rootAbs, pathAbs); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("managed-service config path escapes resource config root")
	}
	resolvedRoot, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return fmt.Errorf("resolve managed-service config root: %w", err)
	}
	resolvedParent, err := filepath.EvalSymlinks(filepath.Dir(pathAbs))
	if err != nil {
		return fmt.Errorf("resolve managed-service config directory: %w", err)
	}
	if rel, err := filepath.Rel(resolvedRoot, resolvedParent); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("managed-service config directory resolves outside resource config root")
	}
	if info, err := os.Lstat(pathAbs); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("managed-service config destination must be a regular file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect managed-service config destination: %w", err)
	}
	return nil
}

func rejectOpenRGBAmbientConfigRoot(root, home string) error {
	resourceRoot, err := resolvedPathWithExistingPrefix(root)
	if err != nil {
		return fmt.Errorf("resolve OpenRGB resource config root: %w", err)
	}
	ambientRoot, err := resolvedPathWithExistingPrefix(filepath.Join(home, ".config"))
	if err != nil {
		return fmt.Errorf("resolve default OpenRGB config root: %w", err)
	}
	if filepath.Clean(resourceRoot) == filepath.Clean(ambientRoot) {
		return fmt.Errorf("OpenRGB resource config root aliases the ambient ~/.config directory")
	}
	return nil
}

func resolvedPathWithExistingPrefix(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	missing := []string{}
	for candidate := filepath.Clean(abs); ; candidate = filepath.Dir(candidate) {
		resolved, err := filepath.EvalSymlinks(candidate)
		if err == nil {
			for i := len(missing) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, missing[i])
			}
			return filepath.Clean(resolved), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			return "", err
		}
		missing = append(missing, filepath.Base(candidate))
	}
}

func mergeOpenRGBConfigWithSelection(path, pinned string, selected []string) (string, error) {
	current, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read existing OpenRGB config: %w", err)
	}
	if len(current) > 8<<20 {
		return "", fmt.Errorf("existing OpenRGB config exceeds 8 MiB safety limit")
	}
	return mergeOpenRGBConfigContentWithSelection(current, pinned, selected)
}

func mergeOpenRGBConfigContent(current []byte, pinned string) (string, error) {
	return mergeOpenRGBConfigContentWithSelection(current, pinned, nil)
}

func mergeOpenRGBConfigContentWithSelection(current []byte, pinned string, selected []string) (string, error) {
	var pinnedRoot map[string]json.RawMessage
	if err := json.Unmarshal([]byte(pinned), &pinnedRoot); err != nil {
		return "", fmt.Errorf("decode pinned OpenRGB config: %w", err)
	}
	pinnedDetectors, ok := pinnedRoot["Detectors"]
	if !ok || len(pinnedDetectors) == 0 || string(pinnedDetectors) == "null" {
		return "", fmt.Errorf("pinned OpenRGB config has no detector policy")
	}
	var pinnedDetectorSettings map[string]json.RawMessage
	if err := json.Unmarshal(pinnedDetectors, &pinnedDetectorSettings); err != nil || pinnedDetectorSettings == nil {
		return "", fmt.Errorf("pinned OpenRGB config has invalid detector settings")
	}
	pinnedDetectorMap, ok := pinnedDetectorSettings["detectors"]
	if !ok || len(pinnedDetectorMap) == 0 || string(pinnedDetectorMap) == "null" {
		return "", fmt.Errorf("pinned OpenRGB config has no detector map")
	}
	var detectorPolicy map[string]bool
	if err := json.Unmarshal(pinnedDetectorMap, &detectorPolicy); err != nil || len(detectorPolicy) == 0 {
		return "", fmt.Errorf("pinned OpenRGB config has invalid detector map")
	}
	detectorPolicy = maps.Clone(detectorPolicy)
	for _, name := range selected {
		if _, exists := detectorPolicy[name]; !exists {
			return "", fmt.Errorf("selected OpenRGB detector %q is absent from the pinned catalog", name)
		}
		detectorPolicy[name] = true
	}
	selectedDetectorMap, err := json.Marshal(detectorPolicy)
	if err != nil {
		return "", fmt.Errorf("encode selected OpenRGB detector map: %w", err)
	}
	pinnedDetectorMap = selectedDetectorMap

	merged := make(map[string]json.RawMessage)
	if len(current) > 0 {
		if len(current) > 8<<20 {
			return "", fmt.Errorf("existing OpenRGB config exceeds 8 MiB safety limit")
		}
		if err := json.Unmarshal(current, &merged); err != nil || merged == nil {
			return "", fmt.Errorf("existing OpenRGB config is not a JSON object; refusing to replace it")
		}
	}
	detectorSettings := pinnedDetectorSettings
	if existing, ok := merged["Detectors"]; ok {
		detectorSettings = make(map[string]json.RawMessage)
		if err := json.Unmarshal(existing, &detectorSettings); err != nil || detectorSettings == nil {
			return "", fmt.Errorf("existing OpenRGB detector settings are not a JSON object; refusing to replace them")
		}
	}
	detectorSettings["detectors"] = pinnedDetectorMap
	mergedDetectors, err := json.Marshal(detectorSettings)
	if err != nil {
		return "", fmt.Errorf("encode merged OpenRGB detector settings: %w", err)
	}
	merged["Detectors"] = mergedDetectors
	for _, key := range []string{"QMKOpenRGBDevices", "QMKVialRGBDevices"} {
		settingsJSON, exists := merged[key]
		var settings map[string]json.RawMessage
		if exists {
			if err := json.Unmarshal(settingsJSON, &settings); err != nil || settings == nil {
				return "", fmt.Errorf("existing OpenRGB dynamic detector settings %q are not a JSON object; refusing to replace them", key)
			}
		} else {
			settings = make(map[string]json.RawMessage)
		}
		// OpenRGB 1.1 processes these manually configured dynamic HID
		// registrations outside Detectors.detectors. Preserve their tuning
		// settings, but prevent them from expanding the startup allowlist.
		settings["devices"] = json.RawMessage("[]")
		settingsJSON, err := json.Marshal(settings)
		if err != nil {
			return "", fmt.Errorf("encode OpenRGB dynamic detector settings %q: %w", key, err)
		}
		merged[key] = settingsJSON
	}
	if err := freezeOpenRGBLocalSettings(merged); err != nil {
		return "", err
	}
	data, err := marshalOpenRGBSettings(merged)
	if err != nil {
		return "", fmt.Errorf("encode merged OpenRGB config: %w", err)
	}
	return string(data) + "\n", nil
}
