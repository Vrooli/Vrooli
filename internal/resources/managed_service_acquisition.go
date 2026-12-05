package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/accel"
	_ "github.com/vrooli/vrooli/internal/artifactcodecs" // register the caller-owned tar.zst archive decoder
	"github.com/vrooli/vrooli/internal/artifactlock"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/packages/capacity"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

const (
	managedServiceAcquisitionDir = "dir"
)

const (
	managedServiceAcquisitionFile = "file"
)

// managedServiceAcquisitionTarget resolves the same ordered, fact-predicated
// contract used by explain. There is no resource-specific source switch here:
// the manifest is the sole source of the selected target.
func (c *Controller) managedServiceAcquisitionTarget(ctx context.Context, manifest ResourceManifest) (binaryfetch.AcquisitionTarget, error) {
	target, _, err := c.managedServiceAcquisitionTargetWithFacts(ctx, manifest)
	return target, err
}

// managedServiceAcquisitionTargetWithFacts resolves the target and returns the
// facts it was resolved from. The facts travel with the target because both the
// install record and the drift message need them, and re-collecting would risk
// comparing a target against a different observation than the one that produced
// it.
func (c *Controller) managedServiceAcquisitionTargetWithFacts(ctx context.Context, manifest ResourceManifest) (binaryfetch.AcquisitionTarget, binaryfetch.Facts, error) {
	return managedServiceAcquisitionTargetWithFactSource(ctx, manifest, runtime.GOOS, runtime.GOARCH, func(ctx context.Context) (binaryfetch.Facts, error) {
		facts, err := c.collectManagedServiceAcquisitionFacts(ctx)
		if selection, ok := ctx.Value(managedServiceBackendKey{}).(managedServiceBackend); err == nil && ok && selection.resource == manifest.Name && selection.backend == accel.BackendCPU {
			facts[binaryfetch.FactOperatorAccelPreference] = operatorstate.AccelPreferenceForceCPU
		}
		return facts, err
	})
}

func managedServiceAcquisitionTargetWithFactSource(ctx context.Context, manifest ResourceManifest, hostOS, hostArch string, genericFacts func(context.Context) (binaryfetch.Facts, error)) (binaryfetch.AcquisitionTarget, binaryfetch.Facts, error) {
	if manifest.ManagedService == nil || manifest.ManagedService.Acquisition == nil {
		return binaryfetch.AcquisitionTarget{}, nil, nil
	}
	facts, err := managedServiceAcquisitionFactsWithSource(ctx, manifest, hostOS, hostArch, genericFacts)
	if err != nil {
		return binaryfetch.AcquisitionTarget{}, nil, fmt.Errorf("collect host facts for %s acquisition: %w", manifest.Name, err)
	}
	target, err := manifest.ManagedService.Acquisition.Resolve(facts)
	if err != nil {
		return target, facts, fmt.Errorf("resolve acquisition target for %s: %w", manifest.Name, err)
	}
	return target, facts, nil
}

// Target selection and post-acquisition sidecars share the same bounded fact
// owner. A best-effort provenance write must not reintroduce hardware probes.
func managedServiceAcquisitionFactsWithSource(ctx context.Context, manifest ResourceManifest, hostOS, hostArch string, genericFacts func(context.Context) (binaryfetch.Facts, error)) (binaryfetch.Facts, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if manifest.Name == openRGBResourceName && (hostOS == "darwin" || hostOS == "windows") {
		for _, target := range manifest.ManagedService.Acquisition.Targets {
			if !binaryfetch.UsesOnlyBuildTimeFacts(target) {
				return nil, fmt.Errorf("native OpenRGB acquisition requires static OS/architecture profiles")
			}
		}
		return binaryfetch.Facts{"os": hostOS, "arch": hostArch}, nil
	}
	return genericFacts(ctx)
}

func (c *Controller) collectManagedServiceAcquisitionFacts(ctx context.Context) (binaryfetch.Facts, error) {
	// Preserve Linux and other-resource accelerator/preference observations.
	snapshot, err := hostinventory.CollectGPUFacts(ctx)
	if err != nil {
		return nil, err
	}
	return c.AcquisitionFactsWithOperatorPreference(ctx, snapshot.AcceleratorFacts()), nil
}

// AcquisitionFactsWithOperatorPreference adds the effective control-plane
// preference to observed facts. Acquisition and its explanation share it.
func (c *Controller) AcquisitionFactsWithOperatorPreference(ctx context.Context, facts binaryfetch.Facts) binaryfetch.Facts {
	return withOperatorAccelPreference(facts, c.managedServiceAccelPreference(ctx))
}

func (c *Controller) managedServiceAccelPreference(ctx context.Context) string {
	switch gpuOverride() {
	case "off":
		return operatorstate.AccelPreferenceForceCPU
	case "on":
		return operatorstate.AccelPreferencePreferGPU
	}
	if state, err := c.operatorStateService().Effective(ctx); err == nil {
		return state.EffectiveAccelPreference()
	}
	return operatorstate.AccelPreferenceAuto
}

func withOperatorAccelPreference(facts binaryfetch.Facts, preference string) binaryfetch.Facts {
	result := make(binaryfetch.Facts, len(facts)+1)
	for name, value := range facts {
		result[name] = value
	}
	result[binaryfetch.FactOperatorAccelPreference] = preference
	return result
}

// ensureManagedServiceArtifact converges a declared managed service into the
// user-owned artifact store. Existing bytes are always verified under the
// shared artifact lock before a network operation is considered.
//
//nolint:gocyclo // acquisition preserves ordered archive, binary, and fallback artifact decisions.
func ensureManagedServiceArtifact(ctx context.Context, controller *Controller, manifest ResourceManifest) error {
	if manifest.ManagedService == nil {
		return fmt.Errorf("managed_service is required")
	}
	if manifest.ManagedService.Acquisition == nil {
		if err := verifyManagedServiceArtifact(ctx, controller, manifest); err != nil {
			return err
		}
		return ensureManagedServiceDataArtifacts(ctx, controller, manifest)
	}
	choice, selected, err := controller.ManagedServiceSource(ctx, manifest.Name)
	if err != nil {
		return err
	}
	if manifest.ManagedService.SourceSelectionRequired && !selected {
		return fmt.Errorf("resource %s requires an explicit source choice; run `vrooli resource source %s managed` or `vrooli resource source %s host`", manifest.Name, manifest.Name, manifest.Name)
	}
	if selected && choice.Mode == "host" {
		path, pathErr := managedServiceArtifactPath(controller, manifest)
		if pathErr != nil {
			return pathErr
		}
		info, statErr := os.Stat(path)
		if statErr != nil {
			return fmt.Errorf("adopted %s executable is unavailable: %w", manifest.Name, statErr)
		}
		if !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
			return fmt.Errorf("adopted %s executable is not a regular executable file", manifest.Name)
		}
		digest, digestErr := managedFileSHA256(path)
		if digestErr != nil {
			return digestErr
		}
		if digest != choice.SHA256 {
			return fmt.Errorf("adopted %s executable changed after compatibility preflight; reselect it with `vrooli resource source %s host`", manifest.Name, manifest.Name)
		}
		if manifest.Name == openRGBResourceName {
			if _, err := inspectOpenRGBAdoptedSource(ctx, path); err != nil {
				return err
			}
			return ensureManagedServiceDataArtifacts(ctx, controller, manifest)
		}

		cmd := exec.CommandContext(ctx, path, "--version")
		output, runErr := cmd.CombinedOutput()
		if runErr != nil {
			return fmt.Errorf("verify adopted %s version: %w: %s", manifest.Name, runErr, strings.TrimSpace(string(output)))
		}
		if !compatibleHostToolVersion(string(output), manifest.ManagedService.HostToolVersion) {
			return fmt.Errorf("adopted %s executable no longer reports compatible version %s", manifest.Name, manifest.ManagedService.HostToolVersion)
		}
		return ensureManagedServiceDataArtifacts(ctx, controller, manifest)
	}
	if selected && choice.Mode != "managed" {
		return fmt.Errorf("resource %s has unsupported source selection %q", manifest.Name, choice.Mode)
	}
	return ensureManagedServiceAcquiredArtifact(ctx, controller, manifest)
}

// Explicit staging bypasses the adopted-host branch entirely. A source change
// may invalidate completion, but cannot redirect downloads or evaluate a host
// executable under the managed acquisition lease.
func ensureManagedServiceArtifactForStaging(ctx context.Context, controller *Controller, manifest ResourceManifest) error {
	if err := controller.requireManagedArtifactSource(ctx, manifest); err != nil {
		return err
	}
	return ensureManagedServiceAcquiredArtifact(ctx, controller, manifest)
}

func ensureManagedServiceAcquiredArtifact(ctx context.Context, controller *Controller, manifest ResourceManifest) error {
	if manifest.Name == openRGBResourceName {
		if _, err := openRGBReleaseProfileForCurrentHost(); err != nil {
			return err
		}
	}
	release, err := artifactlock.AcquireContext(ctx, "resource:"+manifest.Name)
	if err != nil {
		return err
	}
	defer release()

	var path string
	if strings.EqualFold(manifest.ManagedService.Artifact.Verification, "host-tool") {
		path, err = managedServiceArtifactPath(controller, manifest)
	} else {
		path, err = managedServiceArtifactStorePath(controller, manifest)
	}
	if err != nil {
		return err
	}
	target, facts, err := controller.managedServiceAcquisitionTargetWithFacts(ctx, manifest)
	if err != nil {
		return err
	}
	if target.Unsupported != "" {
		return fmt.Errorf("resource %s is unsupported: %s", manifest.Name, target.Unsupported)
	}
	artifact, err := managedServiceArtifactForTarget(manifest, target)
	if err != nil {
		return err
	}
	if strings.TrimSpace(target.Executable) != "" {
		if strings.TrimSpace(target.Executable) == "" {
			return fmt.Errorf("resource %s host-tool acquisition did not resolve an executable", manifest.Name)
		}
		if filepath.Base(path) != filepath.Base(target.Executable) {
			return fmt.Errorf("resource %s host-tool executable %q does not match artifact %q", manifest.Name, target.Executable, manifest.ManagedService.Artifact.Path)
		}
		if _, err := verifyManagedServiceTargetArtifact(ctx, path, artifact, target); err != nil {
			return fmt.Errorf("verify adopted %s host tool: %w", manifest.Name, err)
		}
		return ensureManagedServiceDataArtifacts(ctx, controller, manifest)
	}
	pending := managedServiceArtifactPendingPath(path)
	if verified, err := verifyManagedServiceTargetArtifact(ctx, path, artifact, target); err == nil {
		_ = os.RemoveAll(pending) // a staged copy of the installed bytes is redundant
		_ = writeInstallFacts(path, manifest.Name, facts, target, artifact, verified, time.Now())
		return ensureManagedServiceDataArtifacts(ctx, controller, manifest)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// A running service executes, maps and lazily loads files from the path it
	// launched from, and its status re-verifies that path against the digest
	// witnessed at launch. Replacing it in place breaks both, so a replacement
	// for a running image is staged beside it and applied when the service is
	// next started (restart stops it, then start commits the staged bytes).
	running, err := managedServiceRunningFrom(manifest.Name, path)
	if err != nil {
		return err
	}
	if verified, err := verifyManagedServiceTargetArtifact(ctx, pending, artifact, target); err == nil {
		if verdict := verifyManagedServiceRuntimeClosure(manifest, artifact, pending); verdict.State == ClosureUnresolved {
			return &RuntimeClosureError{Resource: manifest.Name, Artifact: pending, Verdict: verdict}
		}
		if running {
			return ensureManagedServiceDataArtifacts(ctx, controller, manifest)
		}
		if err := resourcedeployment.ReplaceArtifact(pending, path); err != nil {
			return fmt.Errorf("apply staged %s artifact: %w", manifest.Name, err)
		}
		_ = writeInstallFacts(path, manifest.Name, facts, target, artifact, verified, time.Now())
		return ensureManagedServiceDataArtifacts(ctx, controller, manifest)
	}
	if err := verifyManagedServiceProvenance(ctx, manifest.ManagedService.Acquisition.Provenance); err != nil {
		return fmt.Errorf("verify %s acquisition provenance: %w", manifest.Name, err)
	}

	layout := strings.ToLower(strings.TrimSpace(target.Layout))
	if layout == "" {
		layout = strings.ToLower(strings.TrimSpace(artifact.Layout))
	}
	if layout == "" {
		layout = managedServiceAcquisitionFile
	}
	mode := target.Mode
	if mode == "" {
		mode = "755"
	}
	// The kind is resolved per target, so one resource can stage an OCI
	// filesystem tree on one platform and a published archive on another.
	targetKind := manifest.ManagedService.Acquisition.EffectiveKind(target)
	acquire := func(candidate string) error {
		switch {
		case targetKind == "oci-image" && layout == managedServiceAcquisitionDir:
			if err := os.MkdirAll(candidate, 0o755); err != nil {
				return err
			}
			if _, err := binaryfetch.FetchOCI(ctx, target, candidate, nil); err != nil {
				return fmt.Errorf("acquire %s OCI artifact: %w", manifest.Name, err)
			}
		case targetKind == "oci-image":
			if _, err := binaryfetch.FetchOCIFile(ctx, target, candidate, nil); err != nil {
				return fmt.Errorf("acquire %s OCI executable: %w", manifest.Name, err)
			}
		case targetKind == "composed":
			if err := composeManagedServiceArtifactWithCache(ctx, manifest.Name, target, filepath.Join(controller.Root, "resources", manifest.Name), candidate); err != nil {
				return fmt.Errorf("compose %s artifact: %w", manifest.Name, err)
			}
		default:
			spec := binaryfetch.Target{
				Name: filepath.Base(candidate), URL: target.URL, SHA256: target.SHA256,
				Archive: target.Archive, Layout: layout, BinPath: target.BinPath, Mode: mode,
				DownloadBytes: target.DownloadBytes, MaxExpandedBytes: target.MaxExpandedBytes, MaxEntries: target.MaxEntries,
			}
			auth, err := resolveAcquisitionAuthorization(ctx, manifest, target)
			if err != nil {
				return err
			}
			spec.Authorization = auth
			if size, bounded := managedServiceExactDownloadBytes(manifest, target); bounded {
				if err := binaryfetch.DownloadExact(ctx, spec, candidate, size); err != nil {
					return fmt.Errorf("acquire exact %s artifact: %w", manifest.Name, err)
				}
				permissions, err := strconv.ParseUint(mode, 8, 32)
				if err != nil {
					return err
				}
				return os.Chmod(candidate, os.FileMode(permissions))
			}
			if layout == managedServiceAcquisitionDir {
				if _, err := binaryfetch.FetchDir(ctx, spec, candidate, nil); err != nil {
					return fmt.Errorf("acquire %s artifact tree: %w", manifest.Name, err)
				}
			} else if _, err := binaryfetch.Fetch(ctx, spec, filepath.Dir(candidate), nil); err != nil {
				return fmt.Errorf("acquire %s artifact: %w", manifest.Name, err)
			}
		}
		return nil
	}
	var verified verifiedStageDigest
	validate := func(candidate string) error {
		var err error
		verified, err = verifyManagedServiceTargetArtifact(ctx, candidate, artifact, target)
		if err != nil {
			return fmt.Errorf("verify acquired %s artifact: %w", manifest.Name, err)
		}
		// The digest says these are the right bytes. The closure check says the
		// host can start them. An artifact that passes the first and fails the
		// second is worse than a missing one: it installs clean and then refuses
		// to run, with no signal until someone reads the service log.
		if verdict := verifyManagedServiceRuntimeClosure(manifest, artifact, candidate); verdict.State == ClosureUnresolved {
			return &RuntimeClosureError{Resource: manifest.Name, Artifact: path, Verdict: verdict}
		}
		return nil
	}
	destination := path
	if running {
		destination = pending
	}
	if err := acquireManagedServiceArtifact(destination, acquire, validate); err != nil {
		return err
	}
	if running {
		_, _ = fmt.Fprintf(os.Stderr, "resource %s is running from %s; its verified replacement is staged and applies at the next restart (vrooli resource restart %s)\n", manifest.Name, path, manifest.Name)
		return ensureManagedServiceDataArtifacts(ctx, controller, manifest)
	}
	_ = os.RemoveAll(pending) // superseded by the bytes just installed
	_ = writeInstallFacts(path, manifest.Name, facts, target, artifact, verified, time.Now())
	return ensureManagedServiceDataArtifacts(ctx, controller, manifest)
}

// managedServiceArtifactPendingPath is where a replacement for a running
// image waits. It is a sibling, so committing it is a same-filesystem rename.
func managedServiceArtifactPendingPath(path string) string {
	return path + ".pending"
}

// managedServiceRunningFrom reports whether the resource's supervised process
// is running from path. An unreadable supervisor state is an error: it cannot
// prove the path is free to replace.
func managedServiceRunningFrom(name, path string) (bool, error) {
	supervisor, _, err := managedServiceSupervisorFor(name)
	if err != nil {
		return false, err
	}
	state, running, err := supervisor.Status()
	if err != nil {
		return false, fmt.Errorf("read %s supervisor state before replacing its artifact: %w", name, err)
	}
	return running && filepath.Clean(state.ArtifactPath) == filepath.Clean(path), nil
}

// acquireManagedServiceArtifact acquires into a private staging location
// beside destination, validates it, and only then swaps it into place. The
// installed artifact stays available until the replacement is proven: a
// timeout, checksum failure or runtime-closure failure only discards the
// candidate.
func acquireManagedServiceArtifact(destination string, acquire func(string) error, validate func(string) error) error {
	parent := filepath.Dir(destination)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("create artifact parent: %w", err)
	}
	base := filepath.Base(destination)
	staging, err := os.MkdirTemp(parent, "."+base+".staging-")
	if err != nil {
		return fmt.Errorf("create staged artifact directory: %w", err)
	}
	defer os.RemoveAll(staging)
	candidate := filepath.Join(staging, base)
	if err := acquire(candidate); err != nil {
		return err
	}
	if err := validate(candidate); err != nil {
		return err
	}
	return resourcedeployment.ReplaceArtifact(candidate, destination)
}

// acquireManagedServiceDirectory is acquireManagedServiceArtifact for a tree
// whose acquirer expects an existing, empty directory.
func acquireManagedServiceDirectory(path string, acquire func(string) error, validate func(string) error) error {
	return acquireManagedServiceArtifact(path, func(candidate string) error {
		if err := os.MkdirAll(candidate, 0o755); err != nil {
			return err
		}
		return acquire(candidate)
	}, validate)
}

// managedComposeManifest is the provenance record written beside a composed
// managed-service artifact (.vrooli-compose-manifest.json).
type managedComposeManifest struct {
	SchemaVersion string                       `json:"schema_version"`
	Platform      string                       `json:"platform"`
	Steps         []managedComposeManifestStep `json:"steps"`
}

type managedComposeManifestStep struct {
	Role         string `json:"role"`
	Kind         string `json:"kind"`
	Dest         string `json:"dest"`
	SourceDigest string `json:"source_digest,omitempty"`
}

const managedComposeManifestSchemaVersion = "v1"

func writeManagedComposeManifest(ctx context.Context, target binaryfetch.AcquisitionTarget, root, platform, resourceRoot string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	records := make([]managedComposeManifestStep, 0, len(target.Compose))
	for _, step := range target.Compose {
		digest := step.SHA256
		if step.Kind == "local" {
			if !filepath.IsLocal(filepath.FromSlash(step.Dest)) {
				return fmt.Errorf("local compose destination must stay within staging root")
			}
			value, err := managedRegularFileSHA256(ctx, filepath.Join(root, filepath.FromSlash(step.Dest)))
			if err != nil {
				return fmt.Errorf("hash staged local compose input %q: %w", step.Dest, err)
			}
			digest = value
		}
		if step.Kind == "python-wheels" {
			value, err := binaryfetch.FileDigestContext(ctx, filepath.Join(resourceRoot, filepath.FromSlash(step.Lockfile)))
			if err != nil {
				return err
			}
			digest = value
		}
		records = append(records, managedComposeManifestStep{Role: step.Role, Kind: step.Kind, Dest: step.Dest, SourceDigest: digest})
	}
	data, err := json.MarshalIndent(managedComposeManifest{SchemaVersion: managedComposeManifestSchemaVersion, Platform: platform, Steps: records}, "", "  ")
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, ".vrooli-compose-manifest.json"), append(data, '\n'), tuning.PermFile)
}

func managedRegularFileSHA256(ctx context.Context, path string) (string, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !before.Mode().IsRegular() {
		return "", fmt.Errorf("digest input %q is not a regular file", path)
	}
	sum, err := binaryfetch.FileDigestContext(ctx, path)
	if err != nil {
		return "", err
	}
	after, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !after.Mode().IsRegular() || !os.SameFile(before, after) {
		return "", fmt.Errorf("digest input %q changed during hashing", path)
	}
	return sum, nil
}

// Host-tool/state fingerprints historically follow final regular symlinks.
func managedFileSHA256(path string) (string, error) {
	return binaryfetch.FileDigestContext(context.Background(), path)
}

// ensureManagedServiceDataArtifacts stages model and other non-executable
// inputs below RESOURCE_DATA_DIR. They use the same host-fact selection and
// digest verification as the launch artifact, but never become executable or
// part of the supervisor's launch path.
//
//nolint:gocyclo // managed-service data acquisition coordinates declaration, cache, fetch, and verification states.
func ensureManagedServiceDataArtifacts(ctx context.Context, controller *Controller, manifest ResourceManifest) error {
	return acquireManagedServiceDataArtifacts(ctx, controller, manifest, selectDataArtifacts(manifest, ""), 0)
}

// AcquireManagedServiceDataGroup acquires only a declared group. It cannot
// introduce arbitrary URLs, executable inputs, or a parallel download lock.
func (c *Controller) AcquireManagedServiceDataGroup(ctx context.Context, name, group string) (int, error) {
	if group == "" {
		return 0, fmt.Errorf("a declared data group is required")
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}

	manifest, err := c.ResourceManifest(name)
	if err != nil {
		return 0, err
	}
	selected := selectDataArtifacts(manifest, group)
	if len(selected) == 0 {
		return 0, fmt.Errorf("resource %s has no declared data group %q", name, group)
	}
	release, err := acquireManagedServiceLifecycleLock(ctx, manifest.Name)
	if err != nil {
		return 0, err
	}
	defer release()
	if err := acquireManagedServiceDataArtifacts(ctx, c, manifest, selected, time.Second); err != nil {
		return 0, err
	}
	return len(selected), nil
}

// ManagedDataGroupPreview describes the additional disk request for a declared group.
type ManagedDataGroupPreview struct {
	Resource  string                 `json:"resource"`
	Group     string                 `json:"group"`
	Status    string                 `json:"status"`
	Artifacts int                    `json:"artifacts"`
	Paths     []capacity.DiskJobPath `json:"paths"`
}

// PreviewManagedServiceDataGroup calculates the owner's fresh disk request
// without a network probe, installation or capacity reservation.
func (c *Controller) PreviewManagedServiceDataGroup(ctx context.Context, name, group string) (ManagedDataGroupPreview, error) {
	return c.previewManagedServiceDataGroup(ctx, name, group, managedDataFreshPreview, "fresh_data_preview")
}

// PreviewManagedServiceDataGroupReuse checks existing artifacts by digest and
// calculates the disk request for remaining data without changing local state.
func (c *Controller) PreviewManagedServiceDataGroupReuse(ctx context.Context, name, group string) (ManagedDataGroupPreview, error) {
	return c.previewManagedServiceDataGroup(ctx, name, group, managedDataReusePreview, "reuse_data_preview")
}

func (c *Controller) previewManagedServiceDataGroup(ctx context.Context, name, group string, mode managedDataPlanMode, status string) (ManagedDataGroupPreview, error) {
	var preview ManagedDataGroupPreview
	if strings.TrimSpace(group) == "" {
		return preview, fmt.Errorf("a declared data group is required")
	}
	manifest, err := c.ResourceManifest(name)
	if err != nil {
		return preview, err
	}
	selected := selectDataArtifacts(manifest, group)
	if len(selected) == 0 {
		return preview, fmt.Errorf("resource %s has no declared data group %q", name, group)
	}
	dataRoot := strings.TrimSpace(managedServiceEnvValues(resourceEnvForResource(c.Root, c.Home, name))["RESOURCE_DATA_DIR"])
	if dataRoot == "" {
		return preview, fmt.Errorf("managed-service data artifacts require RESOURCE_DATA_DIR")
	}
	snapshot, err := hostinventory.Collect(ctx)
	if err != nil {
		return preview, fmt.Errorf("collect host facts for %s data artifacts: %w", name, err)
	}
	facts := c.AcquisitionFactsWithOperatorPreference(ctx, snapshot.AcceleratorFacts())
	plans, err := planManagedDataArtifactsWithMode(ctx, c.Root, manifest, dataRoot, selected, facts, mode)
	if err != nil {
		return preview, err
	}
	paths, err := managedDataDiskPaths(plans)
	if err != nil {
		return preview, err
	}
	return ManagedDataGroupPreview{Resource: name, Group: group, Status: status, Artifacts: len(plans), Paths: paths}, nil
}

func verifyManagedServiceDataGroupAvailability(ctx context.Context, manifest ResourceManifest) error {
	return checkManagedServiceDataGroups(ctx, manifest, nil)
}

func verifyManagedRestartDataGroups(ctx context.Context, c *Controller, manifest ResourceManifest) error {
	if manifest.ManagedService == nil || manifest.ManagedService.MinimumDataGroups == 0 {
		return nil
	}
	snapshot, err := hostinventory.Collect(ctx)
	if err != nil {
		return err
	}
	facts := c.AcquisitionFactsWithOperatorPreference(ctx, snapshot.AcceleratorFacts())
	return checkManagedServiceDataGroups(ctx, manifest, func(path string, artifact resourcedeployment.ManagedServiceDataArtifact) error {
		if artifact.Acquisition == nil {
			return errors.New("missing data acquisition declaration")
		}
		target, err := artifact.Acquisition.Resolve(facts)
		if err != nil {
			return err
		}
		if target.Unsupported != "" || artifact.Acquisition.EffectiveKind(target) != "url" {
			return errors.New("unsupported data acquisition target")
		}
		return verifyManagedServiceDataArtifact(ctx, path, strings.ToLower(strings.TrimSpace(target.Layout)), target)
	})
}

func checkManagedServiceDataGroups(ctx context.Context, manifest ResourceManifest, verify func(string, resourcedeployment.ManagedServiceDataArtifact) error) error {
	if manifest.ManagedService == nil || manifest.ManagedService.MinimumDataGroups == 0 {
		return nil
	}
	release, err := artifactlock.AcquireContext(ctx, "resource-data:"+manifest.Name)
	if err != nil {
		return err
	}
	defer release()
	paths, err := resourceStoragePaths(manifest.Name)
	if err != nil {
		return err
	}
	groups := map[string]bool{}
	var verificationFailure error
	for _, artifact := range manifest.ManagedService.DataArtifacts {
		if artifact.Group == "" || artifact.AcquisitionMode != "on-demand" {
			continue
		}
		if _, seen := groups[artifact.Group]; !seen {
			groups[artifact.Group] = true
		}
		if !groups[artifact.Group] {
			continue
		}
		path := filepath.Join(paths.DataDir, filepath.FromSlash(artifact.Path))
		stat, err := os.Lstat(path)
		if err != nil || stat.Mode()&os.ModeSymlink != 0 || !(stat.IsDir() || stat.Mode().IsRegular()) || (artifact.SizeBytes > 0 && stat.Size() != artifact.SizeBytes) {
			groups[artifact.Group] = false
			continue
		}
		if verify != nil {
			err := validateManagedDataPath(paths.DataDir, path)
			if err == nil {
				err = verify(path, artifact)
			}
			if err != nil {
				groups[artifact.Group] = false
				if verificationFailure == nil {
					verificationFailure = fmt.Errorf("verify data group %q artifact %q: %w", artifact.Group, artifact.Name, err)
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	available := 0
	for _, complete := range groups {
		if complete {
			available++
		}
	}
	if available < manifest.ManagedService.MinimumDataGroups {
		return errors.Join(fmt.Errorf("resource %s requires %d acquired data group(s), found %d; use vrooli resource acquisition data %s --group GROUP before start", manifest.Name, manifest.ManagedService.MinimumDataGroups, available, manifest.Name), verificationFailure)
	}
	return nil
}

func selectDataArtifacts(manifest ResourceManifest, group string) []resourcedeployment.ManagedServiceDataArtifact {
	if manifest.ManagedService == nil {
		return nil
	}
	var selected []resourcedeployment.ManagedServiceDataArtifact
	for _, artifact := range manifest.ManagedService.DataArtifacts {
		if group != "" && artifact.Group == group || group == "" && artifact.AcquisitionMode != "on-demand" {
			selected = append(selected, artifact)
		}
	}
	return selected
}

func acquireManagedServiceDataArtifacts(ctx context.Context, controller *Controller, manifest ResourceManifest, declarations []resourcedeployment.ManagedServiceDataArtifact, lockWait time.Duration) error {
	if manifest.ManagedService == nil || len(declarations) == 0 {
		return nil
	}
	env := managedServiceEnvValues(resourceEnvForResource(controller.Root, controller.Home, manifest.Name))
	dataRoot := strings.TrimSpace(env["RESOURCE_DATA_DIR"])
	if dataRoot == "" {
		return fmt.Errorf("managed-service data artifacts require RESOURCE_DATA_DIR")
	}
	lockCtx := ctx
	cancelLock := func() {}
	if lockWait > 0 {
		lockCtx, cancelLock = context.WithTimeout(ctx, lockWait)
	}
	release, err := artifactlock.AcquireContext(lockCtx, "resource-data:"+manifest.Name)
	cancelLock()
	if err != nil {
		return fmt.Errorf("resource %s data is busy or acquisition was cancelled: %w", manifest.Name, err)
	}
	defer release()

	snapshot, err := hostinventory.Collect(ctx)
	if err != nil {
		return fmt.Errorf("collect host facts for %s data artifacts: %w", manifest.Name, err)
	}
	facts := controller.AcquisitionFactsWithOperatorPreference(ctx, snapshot.AcceleratorFacts())
	artifacts, err := planManagedDataArtifacts(ctx, controller.Root, manifest, dataRoot, declarations, facts)
	if err != nil {
		return err
	}
	if len(artifacts) != 0 {
		if err := controller.acquireAdmittedManagedData(ctx, manifest.Name, artifacts); err != nil {
			return err
		}
	}
	if err := noteModelCachesLocked(manifest, modelCacheEventInstalled, declarations); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "warning: model-cache usage not recorded; cleanup remains protected: %s\n", err)
	}
	return nil
}

type managedServiceDataTreeReceipt struct {
	SourceSHA256 string `json:"source_sha256"`
	TreeSHA256   string `json:"tree_sha256"`
}

// A URL archive's SHA authenticates the downloaded archive, not its extracted
// tree. For data trees, retain both identities so later acquisition requests
// can detect accidental post-extraction changes without redownloading the
// model. An explicit artifact_sha256 remains the stronger manifest-pinned tree
// identity; otherwise the tree identity is derived only after FetchDir has
// verified the source archive.
func verifyManagedServiceDataArtifact(ctx context.Context, path, layout string, target binaryfetch.AcquisitionTarget) error {
	if layout != managedServiceAcquisitionDir {
		digest := target.SHA256
		if target.ArtifactSHA256 != "" {
			digest = target.ArtifactSHA256
		}
		return binaryfetch.VerifyArtifactContext(ctx, path, layout, digest)
	}
	treePath, err := managedServiceDataArtifactTreePath(path, target.BinPath)
	if err != nil {
		return err
	}
	treeSHA256 := strings.TrimSpace(target.ArtifactSHA256)
	if treeSHA256 == "" {
		data, err := os.ReadFile(managedServiceDataTreeReceiptPath(path, target.SHA256))
		if err != nil {
			return err
		}
		var receipt managedServiceDataTreeReceipt
		if err := json.Unmarshal(data, &receipt); err != nil {
			return fmt.Errorf("decode extracted data tree checksum receipt: %w", err)
		}
		if !strings.EqualFold(receipt.SourceSHA256, target.SHA256) || receipt.TreeSHA256 == "" {
			return fmt.Errorf("extracted data tree checksum receipt does not match declared source")
		}
		treeSHA256 = receipt.TreeSHA256
	}
	return binaryfetch.VerifyArtifactContext(ctx, treePath, managedServiceAcquisitionDir, treeSHA256)
}

func acquiredDataTreeReceipt(ctx context.Context, stagedPath string, target binaryfetch.AcquisitionTarget) ([]byte, error) {
	treePath, err := managedServiceDataArtifactTreePath(stagedPath, target.BinPath)
	if err != nil {
		return nil, err
	}
	treeSHA256, err := binaryfetch.TreeDigestContext(ctx, treePath)
	if err != nil {
		return nil, err
	}
	if expected := strings.TrimSpace(target.ArtifactSHA256); expected != "" && !strings.EqualFold(treeSHA256, expected) {
		return nil, fmt.Errorf("extracted tree checksum mismatch: got %s, want %s", treeSHA256, expected)
	}
	receipt, err := json.Marshal(managedServiceDataTreeReceipt{SourceSHA256: target.SHA256, TreeSHA256: treeSHA256})
	if err != nil {
		return nil, err
	}
	return append(receipt, '\n'), nil
}

func managedServiceDataTreeReceiptPath(path, sourceSHA256 string) string {
	return path + "." + strings.ToLower(strings.TrimSpace(sourceSHA256)) + ".sha256"
}

// managedServiceDataArtifactTreePath scopes integrity to the archive's model
// subtree when its declared bin_path begins with a directory. Several model
// archives intentionally share a RESOURCE_DATA_DIR parent so they can be
// acquired independently without deleting one another.
func managedServiceDataArtifactTreePath(path, binPath string) (string, error) {
	cleanBinPath := filepath.Clean(filepath.FromSlash(strings.TrimSpace(binPath)))
	if cleanBinPath == "." || filepath.IsAbs(cleanBinPath) || cleanBinPath == ".." || strings.HasPrefix(cleanBinPath, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("data artifact bin_path must be a safe relative path")
	}
	first := strings.Split(cleanBinPath, string(filepath.Separator))[0]
	if filepath.Base(cleanBinPath) == first {
		return path, nil
	}
	child := filepath.Join(path, first)
	info, err := os.Lstat(child)
	if err != nil {
		return "", fmt.Errorf("data artifact subtree %q is unavailable: %w", first, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return path, nil
	}
	return child, nil
}

func installManagedServiceDataTree(destinationRoot, stageRoot, binPath string) error {
	cleanBinPath := filepath.Clean(filepath.FromSlash(strings.TrimSpace(binPath)))
	if cleanBinPath == "." || filepath.IsAbs(cleanBinPath) || cleanBinPath == ".." || strings.HasPrefix(cleanBinPath, ".."+string(filepath.Separator)) {
		return fmt.Errorf("data artifact bin_path must be a safe relative path")
	}
	first := strings.Split(cleanBinPath, string(filepath.Separator))[0]
	stagedChild := filepath.Join(stageRoot, first)
	info, err := os.Lstat(stagedChild)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		// Flat archives own the complete destination path.
		return replaceManagedServiceDataPath(stageRoot, destinationRoot)
	}
	if err := os.MkdirAll(destinationRoot, tuning.PermDir); err != nil {
		return err
	}
	return replaceManagedServiceDataPath(stagedChild, filepath.Join(destinationRoot, first))
}

func replaceManagedServiceDataPath(stagedPath, destinationPath string) error {
	if _, err := os.Lstat(destinationPath); err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		return os.Rename(stagedPath, destinationPath)
	}
	backup, err := os.MkdirTemp(filepath.Dir(destinationPath), ".data-artifact-backup-*")
	if err != nil {
		return err
	}
	if err := os.Remove(backup); err != nil {
		return err
	}
	if err := os.Rename(destinationPath, backup); err != nil {
		return err
	}
	if err := os.Rename(stagedPath, destinationPath); err != nil {
		if restoreErr := os.Rename(backup, destinationPath); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("%w: restore original data from %s: %w", errManagedDataCleanup, backup, restoreErr))
		}
		return err
	}
	if err := os.RemoveAll(backup); err != nil {
		return fmt.Errorf("%w at %s: %w", errManagedDataCleanup, backup, err)
	}
	return nil
}

func writeDataArtifactTreeReceipt(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".data-tree-checksum-*")
	if err != nil {
		return err
	}
	temporaryPath := file.Name()
	defer os.Remove(temporaryPath)
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Chmod(tuning.PermFile); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return config.CommitOwnedPathAtomic(temporaryPath, path)
}

func copyDataArtifact(ctx context.Context, sourcePath, destinationPath string, bytes int64) error {
	if err := os.MkdirAll(filepath.Dir(destinationPath), tuning.PermDir); err != nil {
		return err
	}
	input, err := os.Open(sourcePath)
	if err != nil {
		return err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != bytes {
		return errors.New("vendored data artifact size or file type changed")
	}
	temporary, err := os.CreateTemp(filepath.Dir(destinationPath), ".data-artifact-*")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if _, err := io.CopyN(temporary, &managedUpdateContextReader{ctx: ctx, reader: input}, bytes); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Chmod(tuning.PermFile); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	// Commit the streamed file directly: model weights can be many GiB, so
	// materializing another complete copy in memory can exhaust the host.
	return config.CommitOwnedPathAtomic(temporaryPath, destinationPath)
}

func writeDataArtifactChecksum(path, layout, checksum string) error {
	if strings.ToLower(strings.TrimSpace(layout)) != managedServiceAcquisitionFile || strings.TrimSpace(checksum) == "" {
		return nil
	}
	data := strings.TrimSpace(checksum) + "\n"
	receiptPath := path + ".sha256"
	if info, err := os.Lstat(receiptPath); err == nil && info.Mode().IsRegular() && info.Size() == int64(len(data)) {
		if existing, err := os.ReadFile(receiptPath); err == nil && string(existing) == data {
			return nil
		}
	}
	return writeDataArtifactTreeReceipt(receiptPath, []byte(data))
}

func managedServiceArtifactForTarget(manifest ResourceManifest, target binaryfetch.AcquisitionTarget) (resourcedeployment.ServiceArtifact, error) {
	artifact := manifest.ManagedService.Artifact
	if !strings.EqualFold(strings.TrimSpace(artifact.Verification), "host-tool") {
		var err error
		artifact, err = artifact.ForCurrentPlatform()
		if err != nil {
			return resourcedeployment.ServiceArtifact{}, err
		}
	} else if err := artifact.Validate(); err != nil {
		return resourcedeployment.ServiceArtifact{}, err
	}
	if target.ArtifactSHA256 != "" {
		artifact.SHA256 = target.ArtifactSHA256
	}
	if strings.TrimSpace(target.Executable) != "" {
		artifact.Verification = "host-tool"
	}
	if target.Layout != "" {
		artifact.Layout = target.Layout
	}
	layout := strings.ToLower(strings.TrimSpace(target.Layout))
	if layout == "" {
		layout = strings.ToLower(strings.TrimSpace(artifact.Layout))
	}
	// A file-layout archive uses bin_path only during extraction. The staged
	// file is the launch artifact, so EntryPath is meaningful only for a tree.
	if layout == managedServiceAcquisitionDir && target.BinPath != "" {
		artifact.EntryPath = strings.TrimPrefix(filepath.ToSlash(target.BinPath), "/")
	} else if layout == managedServiceAcquisitionFile {
		// File-layout targets (including OCI executable extraction) launch the
		// staged file itself; carrying the manifest's directory entry_path into
		// this target makes the artifact contract self-contradictory.
		artifact.EntryPath = ""
	}
	return artifact, nil
}

// managedServiceArtifactForLaunch returns the checksum/layout selected by the
// same host-fact predicate that acquisition uses. A manifest-level artifact
// checksum is only the platform default; a GPU or other fact-specific target
// may deliberately identify a different verified artifact. It also returns the artifact the resolver selects for
// this host right now. artifactPath is the staged artifact it will be compared
// against; an empty path skips the fact-drift check, which is correct for a
// caller that has no staged artifact to compare.
func managedServiceArtifactForLaunch(ctx context.Context, controller *Controller, manifest ResourceManifest, artifactPath string) (resourcedeployment.ServiceArtifact, error) {
	if manifest.ManagedService.Acquisition != nil {
		choice, selected, err := controller.ManagedServiceSource(ctx, manifest.Name)
		if err != nil {
			return resourcedeployment.ServiceArtifact{}, err
		}
		if selected && choice.Mode == "host" {
			artifact := manifest.ManagedService.Artifact
			artifact.Verification = "host-tool"
			artifact.SHA256 = choice.SHA256
			artifact.SHA256ByPlatform = nil
			return artifact, nil
		}
	}
	if manifest.ManagedService.Acquisition == nil {
		return managedServiceArtifactForTarget(manifest, binaryfetch.AcquisitionTarget{})
	}
	target, facts, err := controller.managedServiceAcquisitionTargetWithFacts(ctx, manifest)
	if err != nil {
		return resourcedeployment.ServiceArtifact{}, err
	}
	if target.Unsupported != "" {
		return resourcedeployment.ServiceArtifact{}, fmt.Errorf("resource %s is unsupported: %s", manifest.Name, target.Unsupported)
	}
	// Ask whether the host moved before letting a digest comparison speak for
	// it. "The bytes are corrupt" and "the host changed" have different cures,
	// and only one of them is a re-download of the same artifact.
	if strings.TrimSpace(artifactPath) != "" {
		if driftErr := checkFactDrift(ctx, artifactPath, manifest.Name, *manifest.ManagedService.Acquisition, facts, target); driftErr != nil {
			return resourcedeployment.ServiceArtifact{}, driftErr
		}
	}
	return managedServiceArtifactForTarget(manifest, target)
}

// verifiedStageDigest is minted only after verification matches the pinned
// checksum. A host-tool executable check alone produces no digest witness.
type verifiedStageDigest struct{ sha256 string }

func verifyManagedServiceTargetArtifact(ctx context.Context, path string, artifact resourcedeployment.ServiceArtifact, target binaryfetch.AcquisitionTarget) (verifiedStageDigest, error) {
	if target.ArtifactSHA256 == "" {
		if err := artifact.VerifyFileContext(ctx, path); err != nil {
			return verifiedStageDigest{}, err
		}
		if strings.EqualFold(strings.TrimSpace(artifact.Verification), "host-tool") {
			return verifiedStageDigest{}, nil
		}
		return verifiedStageDigest{sha256: strings.ToLower(strings.TrimSpace(artifact.SHA256))}, nil
	}
	layout := target.Layout
	if layout == "" {
		layout = artifact.Layout
	}
	if err := binaryfetch.VerifyArtifactContext(ctx, path, layout, target.ArtifactSHA256); err != nil {
		return verifiedStageDigest{}, err
	}
	return verifiedStageDigest{sha256: strings.ToLower(strings.TrimSpace(target.ArtifactSHA256))}, nil
}

func verifyManagedServiceProvenance(ctx context.Context, declaration *binaryfetch.Provenance) error {
	if declaration == nil || strings.EqualFold(strings.TrimSpace(declaration.Kind), "none") {
		return nil
	}
	dir, err := os.MkdirTemp("", "vrooli-acquisition-provenance-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	keyPath := filepath.Join(dir, "release-key.asc")
	manifestPath := filepath.Join(dir, "SHA256SUMS")
	signaturePath := filepath.Join(dir, "SHA256SUMS.sig")
	for _, item := range []struct{ url, path string }{
		{declaration.KeyURL, keyPath},
		{declaration.ChecksumManifest, manifestPath},
		{declaration.ChecksumSignature, signaturePath},
	} {
		if err := binaryfetch.Download(ctx, item.url, item.path, nil); err != nil {
			return err
		}
	}
	_, err = binaryfetch.VerifyProvenance(ctx, declaration, keyPath, manifestPath, signaturePath)
	return err
}

// verifyManagedServiceArtifact is the launch/status gate for both acquired
// and release-bundled artifacts.
func verifyManagedServiceArtifact(ctx context.Context, controller *Controller, manifest ResourceManifest) error {
	path, err := managedServiceArtifactPath(controller, manifest)
	if err != nil {
		return err
	}
	artifact, err := manifest.ManagedService.Artifact.ForCurrentPlatform()
	if err != nil {
		return err
	}
	return artifact.VerifyFileContext(ctx, path)
}

func managedServiceArtifactVersionsRoot(controller *Controller, manifest ResourceManifest) (string, error) {
	root, err := managedServiceArtifactStoreRoot(controller.Home)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, manifest.Name), nil
}

func acquisitionTargetRuntimeEnv(ctx context.Context, controller *Controller, manifest ResourceManifest, artifactRoot string) (map[string]string, error) {
	if manifest.ManagedService == nil || manifest.ManagedService.Acquisition == nil {
		return nil, nil
	}
	target, err := controller.managedServiceAcquisitionTarget(ctx, manifest)
	if err != nil {
		return nil, err
	}
	values := make(map[string]string, len(target.RuntimeEnv))
	for key, value := range target.RuntimeEnv {
		if strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("acquisition runtime_env contains an empty key")
		}
		value = strings.ReplaceAll(value, "${RESOURCE_ARTIFACT_DIR}", artifactRoot)
		value = strings.ReplaceAll(value, "$RESOURCE_ARTIFACT_DIR", artifactRoot)
		values[key] = value
	}
	return values, nil
}

// verifyManagedServiceRuntimeClosure checks the staged executable against the
// library paths its selected backend declares. A resource that declares no
// accelerator still gets the check: an unsatisfiable closure is a broken
// artifact whatever the reason for its selection.
func verifyManagedServiceRuntimeClosure(manifest ResourceManifest, artifact resourcedeployment.ServiceArtifact, path string) ClosureVerdict {
	entry, err := artifact.LaunchPath(path)
	if err != nil {
		return ClosureVerdict{State: ClosureUnknown, Reason: err.Error()}
	}
	var libraryPaths []string
	if declaration := manifest.EffectiveAcceleration(); declaration != nil {
		for _, backend := range declaration.Backends {
			if config, ok := declaration.Config(backend); ok {
				libraryPaths = append(libraryPaths, config.LibraryPaths...)
			}
		}
	}
	return VerifyRuntimeClosure(entry, libraryPaths)
}
