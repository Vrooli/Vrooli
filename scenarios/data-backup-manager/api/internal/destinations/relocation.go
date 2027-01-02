package destinations

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"data-backup-manager/internal/destinationreadiness"
	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/sysmounts"
)

// RelocateFilesystemDestination switches one existing catalog entry to a
// pre-copied bundle. The source stays intact and the operation never creates a
// repository. The catalog ID continues to identify all plans and history.
func (s *service) RelocateFilesystemDestination(ctx context.Context, id, location string, expected destinationreadiness.DeviceIdentity) (saved Destination, err error) {
	if strings.TrimSpace(id) == "" {
		return Destination{}, ErrInvalidDestination{Field: "id", Reason: "required"}
	}
	if s.bundle == nil || s.readiness == nil || s.volumeLease == nil {
		return Destination{}, ErrInvalidDestination{Field: "location", Reason: "filesystem bundle inspection, readiness, and the host volume lease are required"}
	}
	release, err := lockDestination(ctx, id)
	if err != nil {
		return Destination{}, err
	}
	defer release()
	releaseReads, err := acquireDestinationLock(ctx, destinationLockKey{id: id, purpose: readBinding})
	if err != nil {
		return Destination{}, err
	}
	defer releaseReads()

	current, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return Destination{}, err
	}
	if current.BackendKind != BackendFilesystem || (current.ProvisioningState != "" && current.ProvisioningState != ProvisioningReady) {
		return Destination{}, ErrInvalidDestination{Field: "location", Reason: "relocation requires a ready filesystem destination"}
	}
	location = filepath.Clean(strings.TrimSpace(location))
	mount := filepath.Clean(strings.TrimSpace(expected.Mountpoint))
	relative, relErr := destinationreadiness.RelativePathUnderMount(location, mount)
	if relErr != nil || relative == "." || mount == string(filepath.Separator) {
		return Destination{}, ErrInvalidDestination{Field: "location", Reason: "an absolute bundle path below an absolute non-root mountpoint is required"}
	}
	if !expected.StrongIdentity() {
		return Destination{}, ErrInvalidDestination{Field: "identity", Reason: "a stable UUID or serial is required"}
	}
	if pathContains(s.protectedRoot, location) {
		return Destination{}, ErrInvalidDestination{Field: "location", Reason: "filesystem destination must not point inside the protected root"}
	}
	repoPath := RepositoryPathFor(location, current.Name)
	if err := s.writeVolume.validatePaths(ctx, location, repoPath); err != nil {
		return Destination{}, err
	}
	if _, resolved, err := resolveContainedPath(mount, location); err != nil || resolved != location {
		return Destination{}, ErrInvalidDestination{Field: "location", Reason: "copied bundle must be a real directory below the mountpoint"}
	}
	if _, resolved, err := resolveContainedPath(location, repoPath); err != nil || resolved != repoPath {
		return Destination{}, ErrInvalidDestination{Field: "repository_path", Reason: "copied repository must be a real directory below the bundle"}
	}
	if key := sysmounts.DeviceKey(mount); key != "" && (sysmounts.DeviceKey(location) != key || sysmounts.DeviceKey(repoPath) != key) {
		return Destination{}, ErrInvalidDestination{Field: "location", Reason: "the copied bundle and repository must be on the requested mounted volume"}
	}
	observed, err := s.gateOnReadiness(ctx, location, false, true)
	if err != nil {
		return Destination{}, err
	}
	if !observed.Mounted || !sameStrongDeviceIdentity(expected, observed.Identity) || filepath.Clean(observed.Identity.Mountpoint) != mount {
		return Destination{}, ErrInvalidDestination{Field: "identity", Reason: "the copied bundle is not on the requested mounted volume"}
	}
	candidate := current
	candidate.Location, candidate.RepositoryLocation, candidate.RelativePath = location, repoPath, relative
	candidate.DeviceIdentity = &observed.Identity
	candidate.DeviceIdentityObservedAt = time.Now().UTC()
	if err := s.writeVolume.validateBinding(candidate); err != nil {
		return Destination{}, err
	}
	if err := s.checkFilesystemLocatorCollisions(ctx, id, location, repoPath, observed.Identity); err != nil {
		return Destination{}, err
	}

	releaseVolume, err := s.volumeLease.Acquire(ctx, observed.Identity)
	if err != nil {
		return Destination{}, fmt.Errorf("acquire volume lease for destination relocation: %w", err)
	}
	defer releaseVolume()
	if err := s.writeVolume.validatePaths(ctx, location, repoPath); err != nil {
		return Destination{}, err
	}
	readiness, err := s.readiness.Analyze(ctx, destinationreadiness.AnalyzeInput{
		DestinationID: id, Location: location, ExpectedDevice: observed.Identity, AllowWriteProbe: true,
	})
	if err != nil {
		return Destination{}, fmt.Errorf("prove copied destination is writable: %w", err)
	}
	if !readiness.Mounted || !sameStrongDeviceIdentity(observed.Identity, readiness.Identity) ||
		filepath.Clean(readiness.Identity.Mountpoint) != mount ||
		(readiness.WriteVerdict != destinationreadiness.WriteReady && readiness.WriteVerdict != destinationreadiness.WriteDegraded) {
		return Destination{}, ErrInvalidDestination{Field: "location", Reason: "copied destination is not writable on the verified mounted volume: " + readiness.WriteVerdictReason}
	}

	source := destinationBundleMetadata(current)
	if err := s.bundle.ValidateRelocation(ctx, source); err != nil {
		return Destination{}, ErrInvalidDestination{Field: "repository", Reason: "current repository identity cannot be proven: " + err.Error()}
	}
	sourceID, err := repositoryUniqueID(source.RepositoryPath)
	if err != nil {
		return Destination{}, fmt.Errorf("read current Kopia repository identity: %w", err)
	}
	meta := destinationBundleMetadata(candidate)
	meta.copiedRepositoryID = sourceID
	if err := s.bundle.ValidateRelocation(ctx, meta); err != nil {
		return Destination{}, ErrInvalidDestination{Field: "repository", Reason: "copied repository identity cannot be proven: " + err.Error()}
	}
	// An isolated read-only inventory works even when the original path is
	// outside the required volume or an interrupted attempt already rebound
	// resource-kopia to the replacement.
	previous, err := s.eng.RepoInventoryAt(ctx, current.Name, source.RepositoryPath)
	if err != nil {
		return Destination{}, fmt.Errorf("enumerate the current repository snapshots: %w", err)
	}
	copied, err := s.eng.RepoInventoryAt(ctx, current.Name, repoPath)
	if err != nil {
		return Destination{}, fmt.Errorf("enumerate the copied repository snapshots: %w", err)
	}
	if !sameSnapshotIDs(previous, copied) {
		return Destination{}, ErrInvalidDestination{Field: "repository", Reason: "copied repository snapshot history differs from the current repository"}
	}

	if err := s.eng.RepoRebind(ctx, current.Name, repoPath); err != nil {
		return Destination{}, fmt.Errorf("connect the copied Kopia repository: %w", err)
	}
	// Rebinding updates resource-kopia's configuration before catalog commit.
	// Restore a policy-compliant original binding after failure. If the source
	// is on a rejected volume, leave the new binding available for an exact
	// retry. The unchanged DBM catalog continues to enforce the volume policy.
	defer func() {
		if err == nil {
			return
		}
		rollback, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if s.writeVolume.validatePaths(rollback, source.RepositoryPath) != nil {
			return
		}
		if rollbackErr := s.eng.RepoRebind(rollback, current.Name, source.RepositoryPath); rollbackErr != nil {
			err = errors.Join(err, fmt.Errorf("restore prior resource-kopia binding for %q: %w", current.Name, rollbackErr))
		}
	}()
	status, err := s.eng.RepoStatus(ctx, current.Name)
	if err != nil {
		return Destination{}, fmt.Errorf("verify the copied Kopia repository: %w", err)
	}
	if !status.Connected || status.EncryptionAlgorithm == "" || status.EncryptionAlgorithm != current.EncryptionAlgorithm {
		return Destination{}, ErrInvalidDestination{Field: "repository", Reason: "copied repository did not prove the current encrypted repository configuration"}
	}
	if err := s.bundle.RebindMetadata(ctx, meta); err != nil {
		return Destination{}, fmt.Errorf("update the copied bundle metadata: %w", err)
	}
	return s.repo.Update(ctx, candidate)
}

func destinationBundleMetadata(d Destination) BundleMetadata {
	return BundleMetadata{
		DestinationID: d.ID, Name: d.Name, Backend: string(d.BackendKind),
		BundleRoot: d.Location, RelativePath: d.RelativePath, RepositoryPath: d.RepositoryLocation,
		EncryptionAlgorithm: d.EncryptionAlgorithm, SecretRef: d.SecretRef, CreatedAt: d.CreatedAt,
	}
}

func sameSnapshotIDs(first, second []engine.Snapshot) bool {
	if len(first) != len(second) {
		return false
	}
	ids := make(map[string]int, len(first))
	for _, snapshot := range first {
		if snapshot.ID == "" {
			return false
		}
		ids[snapshot.ID]++
	}
	for _, snapshot := range second {
		if ids[snapshot.ID] == 0 {
			return false
		}
		ids[snapshot.ID]--
	}
	return true
}
