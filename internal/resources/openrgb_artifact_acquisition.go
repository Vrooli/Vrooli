package resources

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/artifactlock"
)

func managedServiceExactDownloadBytes(manifest ResourceManifest, target binaryfetch.AcquisitionTarget) (int64, bool) {
	if target.DownloadBytes > 0 && manifest.ManagedService != nil && manifest.ManagedService.Acquisition != nil && manifest.ManagedService.Acquisition.EffectiveKind(target) == "url" && (target.Archive == "" || target.Archive == "none") && target.Layout != "dir" {
		return target.DownloadBytes, true
	}
	if manifest.Name != openRGBResourceName {
		return 0, false
	}
	profile, err := openRGBReleaseProfileForCurrentHost()
	if err != nil || profile.validate() != nil {
		return 0, false
	}
	if manifest.ManagedService == nil || manifest.ManagedService.Acquisition == nil || manifest.ManagedService.Artifact.Version != openRGBAppImageVersion || target.SHA256 != profile.EnvelopeSHA256 || target.Layout != "file" || target.Archive != "" && target.Archive != "none" || manifest.ManagedService.Acquisition.EffectiveKind(target) != "url" {
		return 0, false
	}
	return profile.DownloadBytes, true
}

// ManagedArtifactStagingPlan enumerates writes for the capacity owner. The
// executor separately revalidates the admitted manifest snapshot before writes.
type ManagedArtifactStagingPlan struct {
	Path                string
	DownloadBytes       int64
	ExpandedBytes       int64
	PeakBytes           int64
	MetadataDirectories []string
}

// PlanManagedServiceArtifactStage resolves every declared staging write path
// without acquiring bytes, creating directories or invoking a service.
func (c *Controller) PlanManagedServiceArtifactStage(ctx context.Context, name, version, manifestSHA256 string) (ManagedArtifactStagingPlan, error) {
	if len(manifestSHA256) != 64 {
		return ManagedArtifactStagingPlan{}, errors.New("admitted resource manifest SHA-256 is required")
	}
	manifest, err := c.managedServiceArtifactManifestSnapshot(name, manifestSHA256)
	if err != nil {
		return ManagedArtifactStagingPlan{}, err
	}
	if manifest.ManagedService.Artifact.Version != version {
		return ManagedArtifactStagingPlan{}, errors.New("admitted resource release changed")
	}
	target, err := manifest.ManagedService.Acquisition.Resolve(binaryfetch.Facts{"os": runtime.GOOS, "arch": runtime.GOARCH})
	if err != nil {
		return ManagedArtifactStagingPlan{}, err
	}
	sizing, err := planManagedRuntimeBytes(manifest, target)
	if err != nil {
		return ManagedArtifactStagingPlan{}, err
	}
	path, err := managedServiceArtifactStorePath(c, manifest)
	if err != nil {
		return ManagedArtifactStagingPlan{}, err
	}
	paths, err := resourceStoragePaths(name)
	if err != nil {
		return ManagedArtifactStagingPlan{}, err
	}
	sourceState, err := c.operatorStateService().Path(ctx)
	if err != nil {
		return ManagedArtifactStagingPlan{}, err
	}
	lock, err := artifactlock.LockPath("resource:" + name)
	if err != nil {
		return ManagedArtifactStagingPlan{}, err
	}
	return ManagedArtifactStagingPlan{Path: path, DownloadBytes: sizing.DownloadBytes, ExpandedBytes: sizing.ExpandedBytes, PeakBytes: sizing.PeakBytes, MetadataDirectories: []string{paths.ConfigDir, paths.DataDir, paths.CacheDir, paths.LogsDir, paths.StateDir, filepath.Dir(lock), filepath.Dir(sourceState)}}, nil
}

// ManagedRuntimeDiskPreview reports the selected runtime's additional disk need.
type ManagedRuntimeDiskPreview struct {
	Resource       string `json:"resource"`
	Version        string `json:"version"`
	Path           string `json:"path"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	Reused         bool   `json:"reused"`
	DownloadBytes  int64  `json:"download_bytes"`
	ExpandedBytes  *int64 `json:"expanded_bytes"`
	PeakBytes      *int64 `json:"peak_bytes"`
}

// PreviewManagedRuntimeDisk resolves the same target used for acquisition. It
// checks only the canonical managed path and makes no writes or reservations.
// With ociMetadata it may fetch pinned manifests, but never image layers.
func (c *Controller) PreviewManagedRuntimeDisk(ctx context.Context, name string, reuse, ociMetadata bool) (ManagedRuntimeDiskPreview, error) {
	result := ManagedRuntimeDiskPreview{Resource: name}
	manifest, err := c.ResourceManifest(name)
	if err != nil {
		return result, err
	}
	if manifest.ManagedService == nil || manifest.ManagedService.Acquisition == nil ||
		strings.EqualFold(manifest.ManagedService.Artifact.Verification, "host-tool") {
		return result, errors.New("resource has no managed runtime acquisition")
	}
	target, err := c.managedServiceAcquisitionTarget(ctx, manifest)
	if err != nil {
		return result, err
	}
	if target.Unsupported != "" || target.Executable != "" {
		return result, fmt.Errorf("resource has no supported managed runtime target: %s", target.Unsupported)
	}
	artifact, err := managedServiceArtifactForTarget(manifest, target)
	if err != nil {
		return result, err
	}
	result.Version = artifact.Version
	result.ArtifactSHA256 = artifact.SHA256
	result.Path, err = managedServiceArtifactStorePath(c, manifest)
	if err != nil {
		return result, err
	}
	if reuse {
		verified, verifyErr := verifyManagedServiceTargetArtifact(ctx, result.Path, artifact, target)
		if verifyErr == nil && verified.sha256 != "" {
			result.Reused = true
			zero := int64(0)
			result.ExpandedBytes, result.PeakBytes = &zero, &zero
			result.ArtifactSHA256 = verified.sha256
			return result, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if ociMetadata && manifest.ManagedService.Acquisition.EffectiveKind(target) == "oci-image" {
		result.DownloadBytes, err = binaryfetch.OCICompressedLayerBytes(ctx, target.Image, runtime.GOOS, runtime.GOARCH)
		return result, err
	}
	sizing, err := planManagedRuntimeBytes(manifest, target)
	if err != nil {
		return result, err
	}
	result.DownloadBytes, result.ExpandedBytes, result.PeakBytes = sizing.DownloadBytes, &sizing.ExpandedBytes, &sizing.PeakBytes
	return result, nil
}

func planManagedRuntimeBytes(manifest ResourceManifest, target binaryfetch.AcquisitionTarget) (ManagedArtifactStagingPlan, error) {
	bytes, bounded := managedServiceExactDownloadBytes(manifest, target)
	expanded, peak := int64(0), int64(0)
	kind := manifest.ManagedService.Acquisition.EffectiveKind(target)
	if kind == "composed" {
		composition, err := binaryfetch.PlanCompositionCapacity(target.Compose)
		if err != nil {
			return ManagedArtifactStagingPlan{}, fmt.Errorf("resource composed capacity is unsupported: %w", err)
		}
		bytes, expanded, peak, bounded = composition.DownloadBytes, composition.ExpandedBytes, composition.PeakBytes, true
	} else if !bounded && kind == "url" && target.Archive != "" && target.Archive != "none" && target.DownloadBytes > 0 && target.MaxExpandedBytes > 0 && target.MaxEntries > 0 {
		bytes, expanded, bounded = target.DownloadBytes, target.MaxExpandedBytes, true
	}
	if !bounded || target.Auth != nil || !binaryfetch.UsesOnlyBuildTimeFacts(target) || manifest.ManagedService.Acquisition.Provenance != nil && manifest.ManagedService.Acquisition.Provenance.Kind != "none" {
		return ManagedArtifactStagingPlan{}, errors.New("resource has no complete bounded acquisition profile")
	}
	artifact, err := managedServiceArtifactForTarget(manifest, target)
	if err != nil {
		return ManagedArtifactStagingPlan{}, err
	}
	artifactDigest := target.SHA256
	if expanded > 0 {
		if target.ArtifactSHA256 == "" {
			return ManagedArtifactStagingPlan{}, errors.New("bounded archive requires artifact_sha256 for the extracted artifact")
		}
		artifactDigest = target.ArtifactSHA256
	}
	if artifact.SHA256 != artifactDigest {
		return ManagedArtifactStagingPlan{}, errors.New("bounded resource target and artifact digest differ")
	}
	if peak == 0 {
		peak, err = binaryfetch.PlanManagedRuntimePeak(bytes, expanded)
		if err != nil {
			return ManagedArtifactStagingPlan{}, err
		}
	}
	return ManagedArtifactStagingPlan{DownloadBytes: bytes, ExpandedBytes: expanded, PeakBytes: peak}, nil
}
