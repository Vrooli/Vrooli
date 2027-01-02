package resources

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"
	valuehelpers "github.com/vrooli/vrooli/internal/values"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

func atomicWriteManagedServiceConfig(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".managed-service-config-*.tmp")
	if err != nil {
		return fmt.Errorf("create managed-service config temporary file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set managed-service config permissions: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write managed-service config: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync managed-service config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close managed-service config: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("atomically install managed-service config: %w", err)
	}
	return nil
}

func managedServiceConfigContent(resourceRoot string, config *resourcedeployment.ServiceConfig) (string, error) {
	if config == nil {
		return "", nil
	}
	content := config.Content
	if config.ContentFile != "" {
		if resourceRoot == "" {
			return "", fmt.Errorf("managed-service config content_file requires a resource root")
		}
		base, err := filepath.EvalSymlinks(resourceRoot)
		if err != nil {
			return "", fmt.Errorf("resolve managed-service config asset root: %w", err)
		}
		asset := filepath.Join(base, filepath.FromSlash(config.ContentFile))
		resolved, err := filepath.EvalSymlinks(asset)
		if err != nil {
			return "", fmt.Errorf("resolve managed-service config asset: %w", err)
		}
		rel, err := filepath.Rel(base, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("managed-service config asset escapes resource root")
		}
		data, err := os.ReadFile(resolved)
		if err != nil {
			return "", fmt.Errorf("read managed-service config asset: %w", err)
		}
		content = string(data)
	}
	if strings.TrimSpace(content) == "" || strings.ContainsRune(content, '\x00') {
		return "", fmt.Errorf("managed-service config source is empty or contains NUL")
	}
	return content, nil
}

func runManagedServiceBootstrap(ctx context.Context, controller *Controller, manifest ResourceManifest, artifactPath string, env []string) error {
	if manifest.ManagedService == nil || manifest.ManagedService.Bootstrap == nil {
		return nil
	}
	artifact, err := managedServiceArtifactForLaunch(ctx, controller, manifest, artifactPath)
	if err != nil {
		return err
	}
	bootstrap := manifest.ManagedService.Bootstrap
	if err := bootstrap.Validate(); err != nil {
		return err
	}
	// The staged tree differs per target, so the bootstrap tool and its
	// arguments are resolved from the manifest rather than branched on here.
	resolved := bootstrap.ForPlatform(runtime.GOOS, runtime.GOARCH)
	bootstrap = &resolved
	values := managedServiceEnvValues(env)
	dataRoot := strings.TrimSpace(values["RESOURCE_DATA_DIR"])
	if dataRoot == "" {
		return fmt.Errorf("managed-service bootstrap requires RESOURCE_DATA_DIR")
	}
	configRoot := strings.TrimSpace(values["RESOURCE_CONFIG_DIR"])
	artifactRoot := filepath.Dir(artifactPath)
	if strings.EqualFold(strings.TrimSpace(artifact.Layout), "dir") {
		artifactRoot = artifactPath
	}
	marker := filepath.Join(dataRoot, filepath.FromSlash(bootstrap.Marker))
	if _, err := os.Stat(marker); err == nil {
		if check := managedDataChecks[manifest.Name]; check != nil {
			return check(marker)
		}
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect managed-service bootstrap marker: %w", err)
	}
	// A bootstrap can be killed at any point: the start ran out of time, or this
	// program ended. It writes into a data root of its own, and only a finished
	// one is moved into place, so the marker never stands for half-made data.
	made := filepath.Dir(filepath.FromSlash(bootstrap.Marker))
	if made == "." {
		made = filepath.FromSlash(bootstrap.Marker)
	}
	staging := filepath.Join(dataRoot, ".unfinished-bootstrap")
	// The folder's name is the mark that its setup never finished: it is moved
	// aside and kept.
	aside := staging + "-" + time.Now().UTC().Format("20060102T150405.000000000")
	if err := os.Rename(staging, aside); err == nil {
		log.Printf("%s: an earlier first setup did not finish; what it wrote is kept in %s", manifest.Name, aside)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("move the unfinished managed-service bootstrap aside: %w", err)
	}
	if err := os.MkdirAll(staging, tuning.PermPrivateDir); err != nil {
		return fmt.Errorf("create managed-service bootstrap data root: %w", err)
	}
	if err := ensureManagedServiceRunAsUser(ctx, manifest, env, artifactPath); err != nil {
		return err
	}
	bootstrapEnv := valuehelpers.SetEnv(append([]string(nil), env...), "RESOURCE_DATA_DIR", staging)
	if strings.TrimSpace(bootstrap.PasswordEnv) != "" {
		password := values[strings.TrimSpace(bootstrap.PasswordEnv)]
		if password == "" {
			return fmt.Errorf("managed-service bootstrap requires %s", bootstrap.PasswordEnv)
		}
		if strings.TrimSpace(bootstrap.PasswordFile) == "" || configRoot == "" {
			return fmt.Errorf("managed-service bootstrap password_file and RESOURCE_CONFIG_DIR are required")
		}
		passwordPath := filepath.Join(configRoot, filepath.FromSlash(bootstrap.PasswordFile))
		if err := os.MkdirAll(filepath.Dir(passwordPath), tuning.PermPrivateDir); err != nil {
			return fmt.Errorf("create managed-service bootstrap secret directory: %w", err)
		}
		// Replace any path left by an interrupted run. Writing in place
		// would follow an old link or preserve overly broad permissions.
		if err := atomicWriteManagedServiceConfig(passwordPath, []byte(password+"\n"), tuning.PermSecret); err != nil {
			return fmt.Errorf("write managed-service bootstrap secret: %w", err)
		}
		defer os.Remove(passwordPath)
		if name := strings.TrimSpace(manifest.ManagedService.RunAsUser); name != "" && os.Geteuid() == 0 {
			account, lookupErr := user.Lookup(name)
			if lookupErr != nil {
				return fmt.Errorf("look up managed-service user %q: %w", name, lookupErr)
			}
			uid, uidErr := strconv.Atoi(account.Uid)
			gid, gidErr := strconv.Atoi(account.Gid)
			if uidErr != nil || gidErr != nil {
				return fmt.Errorf("parse managed-service user %q identity", name)
			}
			if err := os.Chown(passwordPath, uid, gid); err != nil {
				return fmt.Errorf("assign managed-service bootstrap secret to %s: %w", name, err)
			}
		}
	}
	executable := filepath.Join(artifactRoot, filepath.FromSlash(bootstrap.Executable))
	arguments := renderManagedServiceValues(bootstrap.Arguments, bootstrapEnv)
	command := shell.NewCommandContext(ctx, executable, arguments...)
	if userName := strings.TrimSpace(manifest.ManagedService.RunAsUser); userName != "" && os.Geteuid() == 0 {
		runAsArgs := managedServiceRunAsArgs("runuser", userName, executable, arguments, bootstrapEnv)
		command = shell.NewCommandContext(ctx, "runuser", runAsArgs...)
	}
	command.Dir = artifactRoot
	command.Env = bootstrapEnv
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("run managed-service bootstrap for %s: %w: %s", manifest.Name, err, strings.TrimSpace(string(output)))
	}
	stagedMarker := filepath.Join(staging, filepath.FromSlash(bootstrap.Marker))
	if _, err := os.Stat(stagedMarker); err != nil {
		return fmt.Errorf("managed-service bootstrap for %s completed without marker %s: %w", manifest.Name, bootstrap.Marker, err)
	}
	if check := managedDataChecks[manifest.Name]; check != nil {
		if err := check(stagedMarker); err != nil {
			return err
		}
	}
	markMadeBootstrapPassword(manifest, staging)
	final := filepath.Join(dataRoot, made)
	if err := os.MkdirAll(filepath.Dir(final), tuning.PermPrivateDir); err != nil {
		return fmt.Errorf("create managed-service data parent: %w", err)
	}
	// For a directory bootstrap we may replace an empty directory only.
	// os.Remove alone would also remove an unrelated regular file or link.
	if info, err := os.Lstat(final); err == nil && !info.IsDir() {
		return fmt.Errorf("managed-service %s: %s is not a directory, so nothing was changed", manifest.Name, final)
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("inspect managed-service data path: %w", err)
	}
	if err := os.Remove(final); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("managed-service %s: %s holds files but no %s, so nothing was changed; move it aside to set the service up: %w", manifest.Name, final, bootstrap.Marker, err)
	}
	if err := os.Rename(filepath.Join(staging, made), final); err != nil {
		return fmt.Errorf("move the finished managed-service bootstrap into place: %w", err)
	}
	if err := os.RemoveAll(staging); err != nil {
		return fmt.Errorf("remove the managed-service bootstrap data root: %w", err)
	}
	return ensureManagedServiceRunAsUser(ctx, manifest, env, artifactPath)
}

func ensureManagedServiceRunAsUser(ctx context.Context, manifest ResourceManifest, env []string, artifactPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if manifest.ManagedService == nil || os.Geteuid() != 0 {
		return nil
	}
	name := strings.TrimSpace(manifest.ManagedService.RunAsUser)
	if name == "" {
		return nil
	}
	if _, err := user.Lookup(name); err != nil {
		if _, unknown := err.(user.UnknownUserError); !unknown {
			return fmt.Errorf("look up managed-service user %q: %w", name, err)
		}
		cmd := shell.NewCommandContext(ctx, "useradd", "--system", "--home-dir", "/nonexistent", "--shell", "/usr/sbin/nologin", name)
		if output, runErr := cmd.CombinedOutput(); runErr != nil {
			return fmt.Errorf("create managed-service user %q: %w: %s", name, runErr, strings.TrimSpace(string(output)))
		}
	}
	values := managedServiceEnvValues(env)
	for _, path := range []string{artifactPath, values["RESOURCE_DATA_DIR"], values["RESOURCE_CONFIG_DIR"], values["RESOURCE_STATE_DIR"], values["RESOURCE_LOG_DIR"]} {
		if strings.TrimSpace(path) == "" {
			continue
		}
		if err := ensureManagedServiceTraversal(path); err != nil {
			return fmt.Errorf("prepare managed-service path %s for %s: %w", path, name, err)
		}
		uid, gid, err := lookupUserIDs(name)
		if err != nil {
			return err
		}
		if _, err := os.Stat(path); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return fmt.Errorf("inspect managed-service path %s: %w", path, err)
		}
		if err := filepath.Walk(path, func(current string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			return os.Lchown(current, uid, gid)
		}); err != nil {
			return fmt.Errorf("assign managed-service path %s to %s: %w", path, name, err)
		}
	}
	return nil
}

// A root-run control plane commonly keeps its runtime home below /root, whose
// default 0700 mode prevents a declared non-root managed service from reaching
// its own artifact and state. Grant search-only access on the ancestor chain;
// the managed-service tree itself remains owned and permissioned separately.
func ensureManagedServiceTraversal(path string) error {
	current := filepath.Clean(path)
	for {
		info, err := os.Stat(current)
		if err != nil {
			if os.IsNotExist(err) {
				current = filepath.Dir(current)
				if current == filepath.Dir(current) {
					return nil
				}
				continue
			}
			return err
		}
		if info.IsDir() && info.Mode().Perm()&0o001 == 0 {
			if err := os.Chmod(current, info.Mode().Perm()|0o001); err != nil {
				return err
			}
		}
		parent := filepath.Dir(current)
		if parent == current {
			return nil
		}
		current = parent
	}
}

func lookupUserIDs(name string) (int, int, error) {
	entry, err := user.Lookup(name)
	if err != nil {
		return 0, 0, err
	}
	uid, err := strconv.Atoi(entry.Uid)
	if err != nil {
		return 0, 0, err
	}
	gid, err := strconv.Atoi(entry.Gid)
	if err != nil {
		return 0, 0, err
	}
	return uid, gid, nil
}

func renderManagedServiceValues(arguments, env []string) []string {
	values := managedServiceEnvValues(env)
	rendered := make([]string, len(arguments))
	for i, argument := range arguments {
		rendered[i] = renderManagedServiceValue(argument, values)
	}
	return rendered
}

func managedServiceEnvValues(env []string) map[string]string {
	values := map[string]string{}
	for _, entry := range env {
		if key, value, ok := strings.Cut(entry, "="); ok {
			values[key] = value
		}
	}
	return values
}

func renderManagedServiceEnvironment(env []string, overrides map[string]string) []string {
	for pass := 0; pass < 3; pass++ {
		values := managedServiceEnvValues(env)
		changed := false
		for key, value := range overrides {
			rendered := renderManagedServiceValue(value, values)
			if values[key] != rendered {
				env = valuehelpers.SetEnv(env, key, rendered)
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	return env
}

func renderManagedServiceValue(value string, values map[string]string) string {
	return os.Expand(value, func(key string) string {
		if value, ok := values[key]; ok {
			return value
		}
		return "${" + key + "}"
	})
}

func managedServiceProvider(manifest ResourceManifest, args []string) (resourcedeployment.ProviderMode, error) {
	if manifest.ManagedService == nil {
		return "", fmt.Errorf("managed_service is required")
	}
	request := resourcedeployment.ProviderRequest{Target: resourcedeployment.ProviderTargetControlPlane, SharedConsented: slices.Contains(args, "--shared-consent")}
	for i, arg := range args {
		if arg == "--provider" {
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return "", fmt.Errorf("--provider requires a provider mode")
			}
			request.Mode = resourcedeployment.ProviderMode(args[i+1])
		}
		if value, ok := strings.CutPrefix(arg, "--provider="); ok {
			request.Mode = resourcedeployment.ProviderMode(value)
		}
	}
	return manifest.ManagedService.ProviderPolicy.ResolveProvider(request)
}

func waitForManagedServiceHealth(parent context.Context, controller *Controller, manifest ResourceManifest) error {
	if err := parent.Err(); err != nil {
		return fmt.Errorf("managed-service readiness interrupted: %w", err)
	}
	if len(manifest.HealthChecks) == 0 {
		return nil
	}
	seconds := managedServiceStartTimeoutSeconds(controller, manifest)
	if seconds <= 0 {
		seconds = 60
	}
	ctx, cancel := context.WithTimeout(parent, tuning.ManagedServiceConfiguredTimeout(time.Duration(seconds)*time.Second))
	defer cancel()
	for {
		health, probeErr := controller.runResourceHealthChecks(ctx, manifest)
		interrupted := func() error {
			diagnostic := health.Message
			if probeErr != nil {
				diagnostic = probeErr.Error()
			}
			return fmt.Errorf("managed-service readiness interrupted: %w (last health check: %s)", ctx.Err(), diagnostic)
		}
		if ctx.Err() != nil {
			return interrupted()
		}
		// Serving below the declared backend is a visible degraded state,
		// not a failed readiness probe. Otherwise an explicit CPU rung can
		// serve correctly while every normal start waits until its timeout.
		if probeErr == nil && (health.Healthy || (health.Serving && health.ModeDrift && health.LivenessFailed == "")) {
			return nil
		}
		select {
		case <-ctx.Done():
			return interrupted()
		case <-time.After(tuning.LifecyclePollInterval()):
		}
	}
}

// managedServiceStartTimeoutSeconds returns the authored lifecycle timeout,
// raised only when the manifest declares a driver-supported observed budget.
// The Qdrant collection directory is available before process start, so the
// managed-service driver can account for restore/readiness work without
// turning a fixed timeout into an unbounded wait. If the data root or its
// collection count cannot be read, the declared floor is retained.
func managedServiceStartTimeoutSeconds(controller *Controller, manifest ResourceManifest) int {
	seconds := manifest.Lifecycle.StartTimeoutSeconds
	budget := manifest.Orchestration.StartupBudget
	if controller == nil || budget == nil || budget.Kind != "qdrant_collection_count" {
		return seconds
	}
	env := resourceEnvForResource(controller.Root, controller.Home, manifest.Name)
	dataRoot := ""
	for _, entry := range env {
		key, value, ok := strings.Cut(entry, "=")
		if ok && key == "RESOURCE_DATA_DIR" {
			dataRoot = value
			break
		}
	}
	if strings.TrimSpace(dataRoot) == "" {
		return seconds
	}
	entries, err := os.ReadDir(filepath.Join(dataRoot, "collections"))
	if err != nil {
		return seconds
	}
	count := 0
	for _, entry := range entries {
		if entry.IsDir() {
			count++
		}
	}
	derived := budget.BaseSeconds + count*budget.PerUnitSeconds
	if budget.MaxSeconds > 0 && derived > budget.MaxSeconds {
		derived = budget.MaxSeconds
	}
	if derived > seconds {
		return derived
	}
	return seconds
}

func managedServiceDriverError(resource, operation, category string, err error) *Error {
	return &Error{Code: ErrorCodeCommandUnavailable, Resource: resource, Operation: operation, Category: category, Err: err}
}

// managedServiceUnverifiableImageMessage names the remedy when a running
// service's on-disk image no longer matches the digest recorded at launch,
// typically because its artifact path was replaced underneath it.
func managedServiceUnverifiableImageMessage(name, layout string) string {
	if strings.EqualFold(strings.TrimSpace(layout), "dir") {
		return fmt.Sprintf("running %s runtime tree differs from its launch fingerprint; verify a replacement with the resource owner before restarting", name)
	}
	return fmt.Sprintf("running %s image differs from its launch fingerprint; restart it with `vrooli resource restart %s`", name, name)
}
