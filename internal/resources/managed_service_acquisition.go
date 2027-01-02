package resources

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/binaryfetch"
	_ "github.com/vrooli/vrooli/internal/artifactcodecs" // register the caller-owned tar.zst archive decoder
	"github.com/vrooli/vrooli/internal/artifactlock"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/operatorstate"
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
	return managedServiceAcquisitionTargetWithFactSource(ctx, manifest, runtime.GOOS, runtime.GOARCH, c.collectManagedServiceAcquisitionFacts)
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

// Acquisition, its explanation and status must agree on the durable install.
// One-shot placement (including an admission fallback) only changes the
// worker's arguments and environment. Recording it as an install fact makes
// the next status call request another acquisition on an unchanged host.
func (c *Controller) AcquisitionFactsWithOperatorPreference(ctx context.Context, facts binaryfetch.Facts) binaryfetch.Facts {
	return withOperatorAccelPreference(facts, c.storedAccelPreference(ctx))
}

func (c *Controller) managedServiceAccelPreference(ctx context.Context) string {
	switch gpuOverride() {
	case "off":
		return operatorstate.AccelPreferenceForceCPU
	case "on":
		return operatorstate.AccelPreferencePreferGPU
	}
	return c.storedAccelPreference(ctx)
}

func (c *Controller) storedAccelPreference(ctx context.Context) string {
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
	if managedResidentDowngrade(manifest) {
		// A broker callback may change placement only. Verify the running
		// installation before drain and again at launch. A changed target
		// must not stage or replace bytes, discard pending work or overwrite
		// the operator's install record.
		if _, err := verifyManagedServiceTargetArtifact(ctx, path, artifact, target); err != nil {
			return fmt.Errorf("cannot change %s placement without replacing its installed artifact: %w", manifest.Name, err)
		}
		return ensureManagedServiceDataArtifacts(ctx, controller, manifest)
	}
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
		if verdict := verifyManagedServiceRuntimeClosure(manifest, artifact, pending, target.RuntimeEnv); verdict.State == ClosureUnresolved {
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
		if verdict := verifyManagedServiceRuntimeClosure(manifest, artifact, candidate, target.RuntimeEnv); verdict.State == ClosureUnresolved {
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
