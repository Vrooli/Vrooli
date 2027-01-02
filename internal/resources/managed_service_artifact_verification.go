package resources

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/binaryfetch"

	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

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
	artifact, _, err := managedServiceLaunchInputs(ctx, controller, manifest, artifactPath)
	return artifact, err
}

// Keep the artifact and its loader declarations bound to one observation of
// the host. A host-selected executable has no bundled loader environment.
func managedServiceLaunchInputs(ctx context.Context, controller *Controller, manifest ResourceManifest, artifactPath string) (resourcedeployment.ServiceArtifact, map[string]string, error) {
	if manifest.ManagedService.Acquisition != nil {
		choice, selected, err := controller.ManagedServiceSource(ctx, manifest.Name)
		if err != nil {
			return resourcedeployment.ServiceArtifact{}, nil, err
		}
		if selected && choice.Mode == "host" {
			artifact := manifest.ManagedService.Artifact
			artifact.Verification = "host-tool"
			artifact.SHA256 = choice.SHA256
			artifact.SHA256ByPlatform = nil
			return artifact, nil, nil
		}
	}
	if manifest.ManagedService.Acquisition == nil {
		artifact, err := managedServiceArtifactForTarget(manifest, binaryfetch.AcquisitionTarget{})
		return artifact, nil, err
	}
	target, facts, err := controller.managedServiceAcquisitionTargetWithFacts(ctx, manifest)
	if err != nil {
		return resourcedeployment.ServiceArtifact{}, nil, err
	}
	if target.Unsupported != "" {
		return resourcedeployment.ServiceArtifact{}, nil, fmt.Errorf("resource %s is unsupported: %s", manifest.Name, target.Unsupported)
	}
	// Ask whether the host moved before letting a digest comparison speak for
	// it. "The bytes are corrupt" and "the host changed" have different cures,
	// and only one of them is a re-download of the same artifact.
	if strings.TrimSpace(artifactPath) != "" {
		if driftErr := checkFactDrift(ctx, artifactPath, manifest.Name, *manifest.ManagedService.Acquisition, facts, target); driftErr != nil {
			return resourcedeployment.ServiceArtifact{}, nil, driftErr
		}
	}
	artifact, err := managedServiceArtifactForTarget(manifest, target)
	return artifact, target.RuntimeEnv, err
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
	return renderAcquisitionRuntimeEnv(target.RuntimeEnv, artifactRoot)
}

func renderAcquisitionRuntimeEnv(env map[string]string, artifactRoot string) (map[string]string, error) {
	values := make(map[string]string, len(env))
	for key, value := range env {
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
func verifyManagedServiceRuntimeClosure(manifest ResourceManifest, artifact resourcedeployment.ServiceArtifact, path string, runtimeEnv map[string]string) ClosureVerdict {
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
	root := filepath.Dir(path)
	if entry != path {
		root = path
	}
	env, err := renderAcquisitionRuntimeEnv(runtimeEnv, root)
	if err != nil {
		return ClosureVerdict{State: ClosureUnknown, Reason: err.Error()}
	}
	return verifyRuntimeClosure(entry, libraryPaths, env)
}

// Restart preflight runs after acquisition and before the serving worker drains.
// A changed host can select a different target for the same version. In that
// case the install receipt still belongs to the running tree. Only the pending
// sibling can prove readiness for the new target. Start verifies it again.
func managedServiceRestartArtifact(ctx context.Context, c *Controller, manifest ResourceManifest, path string) (resourcedeployment.ServiceArtifact, error) {
	artifact, err := managedServiceArtifactForLaunch(ctx, c, manifest, path)
	var drift *FactDriftError
	if !errors.As(err, &drift) || managedResidentDowngrade(manifest) {
		return artifact, err
	}
	candidate, resolveErr := managedServiceArtifactForLaunch(ctx, c, manifest, "")
	if resolveErr != nil {
		return artifact, resolveErr
	}
	if candidate.SHA256 != drift.ResolvedSHA || candidate.Verification == "host-tool" {
		return artifact, err
	}
	if verifyErr := candidate.VerifyFileContext(ctx, managedServiceArtifactPendingPath(path)); verifyErr != nil {
		return artifact, errors.Join(err, fmt.Errorf("verify pending %s replacement: %w", manifest.Name, verifyErr))
	}
	return candidate, nil
}
